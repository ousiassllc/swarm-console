package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/webhook/httpfail"
	"github.com/ousiassllc/swarm-console/internal/webhook/transport"
)

// 失敗の理由（通信の失敗の語は httpfail。固定の短い語だけをログに出す。エラーの文面には URL・ホスト名が入りうるので、そのまま出さない）。
const (
	// reasonExhausted は、読み込んだ項目がすでに上限まで送っていたので、送らずに諦めたこと。
	reasonExhausted = "attempts_exhausted"
)

// errGaveUp は再送の上限まで（または再送しても無駄な応答で）送れなかったこと。理由はログに残してある。
var errGaveUp = errors.New("webhook を送れませんでした")

// send は項目の本文を、送れる（2xx）か諦めるまで POST する。送った回数の上限は MaxAttempts（最初の 1 回を含み、
// 再起動をまたいで数える）で、間隔は RetryInterval から倍々（上限 config.MaxWebhookRetryInterval）。
// 送れたら nil、諦めたら errGaveUp（理由はログに残す）、ctx が終わったらそのエラー。
func (n *Notifier) send(ctx context.Context, it *item) error {
	var pl Payload
	if err := json.Unmarshal(it.Payload, &pl); err != nil {
		n.o.Logger.Error("webhook の本文を読めませんでした", "event_id", it.EventID)
		return errGaveUp
	}
	cfg, reason := destination.Route(ctx, n.o.Destinations, n.o.Config, it.Dest, pl.Session)
	if reason != "" { // 再起動で設定が変わり、台帳の件のセッションに送り先が無くなった。通知先のマスターから消えた
		n.o.Logger.Error("webhook を送れませんでした", "event_id", it.EventID, "session", pl.Session, "pane", pl.Pane, "dest", it.Dest, "reason", reason)
		return errGaveUp
	}
	// 再起動で引き継いだ件は、送った回数に応じた間隔をあけてから続ける（再送の待ちの途中で止まったときの続き）。
	if it.Attempts > 0 && it.Attempts < cfg.MaxAttempts {
		if err := n.o.Sleep(ctx, transport.RetryDelay(cfg.RetryInterval, it.Attempts)); err != nil {
			return err
		}
	}
	for {
		attempt, err := n.beginAttempt(ctx, it, cfg.MaxAttempts)
		if errors.Is(err, errGaveUp) {
			n.o.Logger.Error("webhook を送れませんでした", "event_id", it.EventID, "session", pl.Session, "pane", pl.Pane,
				"attempts", attempt, "reason", reasonExhausted)
			return errGaveUp
		}
		if err != nil {
			return err
		}
		status, reason := transport.Post(ctx, n.o.Client, n.o.Version, cfg, it.EventID, it.Payload)
		if reason == "" {
			n.o.Logger.Info("webhook を送りました", "event", pl.Event, "event_id", it.EventID, "session", pl.Session, "pane", pl.Pane, "attempt", attempt, "status", status)
			return nil
		}
		if err := ctx.Err(); err != nil {
			n.refundAttempt(it) // 終了で中断した通信は、送った回数に数えない（再起動後に、その分をやり直す）
			return err
		}
		if attempt >= cfg.MaxAttempts || !httpfail.Retryable(status, reason) {
			n.o.Logger.Error("webhook を送れませんでした", "event_id", it.EventID, "session", pl.Session, "pane", pl.Pane,
				"attempts", attempt, "reason", reason, "status", status)
			return errGaveUp
		}
		delay := transport.RetryDelay(cfg.RetryInterval, attempt)
		n.o.Logger.Warn("webhook の送信に失敗しました。あとで再送します", "event_id", it.EventID, "session", pl.Session, "pane", pl.Pane,
			"attempt", attempt, "max_attempts", cfg.MaxAttempts, "retry_in", delay.String(), "reason", reason, "status", status)
		if err := n.o.Sleep(ctx, delay); err != nil {
			return err
		}
	}
}

// sleepCtx は d 待つ。ctx が終わったらそのエラーで戻る。
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
