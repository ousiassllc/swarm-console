package app

import (
	"context"
	"log/slog"
	"sync"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/webhook"
	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

// newWebhook は通知を作る。送り先は [webhook] の url・[webhook.sessions."<名前>"] の url と、通知先のマスター（dests。Issue #195）。
// マスターには起動後に登録されるので、config に送り先が無くても作る（[webhook] が無ければ、通知先 ID つきの依頼だけが送る）。
// 送り先が 1 つも無い間は、観測を渡さない（webhookGate。何も作らず、何も送らず、台帳も作らない。FR-STATE-1〜8）。
func newWebhook(cfg *config.Config, version string, logger *slog.Logger, un *pane.Unaccepted, dests destination.Resolver, hold func(*pane.Snapshot, *pane.PaneState, webhook.HeldRound) bool) (*webhook.Notifier, error) {
	n, err := webhook.New(webhook.Options{
		Config: cfg.Webhook, Destinations: dests, ReportDir: cfg.ReportDir, StatePath: cfg.WebhookStatePath, Version: version, Logger: logger, Unaccepted: un, Hold: hold,
	})
	if err != nil {
		return nil, err
	}
	if !cfg.Webhook.Enabled() {
		return n, nil
	}
	// 送り先は、どのセッションが [webhook] を使い、どのセッションが自分の表を使うか・送らないか（値は出さない）。
	var own, off []string
	for _, s := range cfg.Sessions {
		if t, ok := cfg.Webhook.Sessions[s]; ok {
			if t.Enabled() {
				own = append(own, s)
			} else {
				off = append(off, s)
			}
		}
	}
	attrs := []any{"default_url", cfg.Webhook.URL != "", "session_urls", own, "session_off", off}
	if cfg.Webhook.URL != "" { // 再送の設定は [webhook] の送り先のものだけを出す（セッションの表の値は、表ごとに違うので出さない）
		attrs = append(attrs, "max_attempts", cfg.Webhook.MaxAttempts, "retry_interval", cfg.Webhook.RetryInterval.String())
	}
	logger.Info("webhook の通知を有効にしました", attrs...)
	return n, nil
}

// startWebhook は通知を始め、終了を待つ関数を返す。
func (a *App) startWebhook(ctx context.Context) (wait func()) {
	return a.webhook.Start(ctx)
}

// queueSinks は順番待ちの流れ始め（queue.started）・failed（queue.failed）・自動クローズの判定（pane.idle_report）の出口。
// ログに出し、pane.idle_report・pane.asking と同じ送信の道（台帳・署名・再送）にも載せる（P-128）。
func queueSinks(logger *slog.Logger, wh *webhook.Notifier) queue.EventSink {
	return queue.Sinks(queue.LogSink{Logger: logger}, queuehook.New(wh, logger))
}

// snapshotFan は Registry の Observer を束ねる。順番待ちのランナー・自動クローズは Registry より後に作る（Registry を使う）ので、あとから足せる。
// 足すのは Registry の最初のスナップショットより前だけ。Observe は束ねた順に呼ぶ（どれも通信を待たずに戻る）。
type snapshotFan struct {
	mu   sync.RWMutex
	list []pane.SnapshotObserver
}

var _ pane.SnapshotObserver = (*snapshotFan)(nil)

func (f *snapshotFan) add(o pane.SnapshotObserver) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = append(f.list, o)
}

func (f *snapshotFan) Observe(snap *pane.Snapshot) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, o := range f.list {
		o.Observe(snap)
	}
}

// webhookGate は、通知の送り先が 1 つでもあるとき（[webhook]・セッションの表の url か、通知先のマスターの登録）だけ、観測を通知に渡す。
// 送り先が無い（既定）間は、台帳も作らず何もしない。マスターは CLI・MCP のツールが動いている間に変わるので、観測のたびに引く。
type webhookGate struct {
	wh    *webhook.Notifier
	cfg   config.Webhook
	dests *destination.Store
}

var _ pane.SnapshotObserver = webhookGate{}

func (g webhookGate) Observe(snap *pane.Snapshot) {
	if g.cfg.Enabled() {
		g.wh.Observe(snap)
		return
	}
	if has, err := g.dests.Any(context.Background()); err == nil && has {
		g.wh.Observe(snap)
	}
}
