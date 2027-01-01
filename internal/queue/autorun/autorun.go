// Package autorun は順番待ち（internal/queue）の自動消化を持つ。
package autorun

import (
	"context"
	"log/slog"
	"sync"

	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// Runner は順番待ちの自動消化（Issue #177 決定事項 9）。ペインが空いたら ClaimNext → Run で待ちを流す。
//
// きっかけは 2 つ。(1) Registry のスナップショットを作るたび（pane.SnapshotObserver。サンプラーの観測に乗る。専用のポーリングは持たない）、
// (2) Scheduler.Wake（待ちが入った・取り消された・予約が解けたなど）。きっかけごとに、まず Current のスナップショットで
// 「流せる待ちがあるか」だけを調べ（Claimable）、あるときだけ強制再取得つきの ClaimNext を呼ぶ。
// ClaimNext が強制再取得してもう一度スナップショットが作られても、流せる待ちが無ければ何もしないので、ループにならない。
//
// 同じペインに 2 つの依頼が走ることはない: 予約（ClaimNext）はロックの中で 1 つずつ確定し、ランナー・Submit・Guard で共通。
// GitHub には問い合わせない。
type Runner struct {
	s     *queue.Scheduler
	panes pane.Registry
	send  queue.SendFunc
	close queue.CloseFunc
	log   *slog.Logger

	trigger chan struct{} // スナップショットを観測した印（容量 1）
	wg      sync.WaitGroup
}

var _ pane.SnapshotObserver = (*Runner)(nil)

// New は s の待ちを send で流すランナーを作る。closePane は accepted: false の再送の前にペインを閉じる（queue.ClosePane）。
// Start で動かし、Observe を pane.Deps.Observer の 1 つにする（Registry を作る側で束ねる）。
func New(s *queue.Scheduler, panes pane.Registry, send queue.SendFunc, closePane queue.CloseFunc, logger *slog.Logger) *Runner {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Runner{s: s, panes: panes, send: send, close: closePane, log: logger, trigger: make(chan struct{}, 1)}
}

// Observe はスナップショットを作るたびに呼ばれる。通信も待ちもせず、印を付けるだけ（Observe の中で Registry を呼ばない）。
func (r *Runner) Observe(*pane.Snapshot) {
	select {
	case r.trigger <- struct{}{}:
	default:
	}
}

// Start はランナーを動かし、終了を待つ関数を返す。最初に 1 回、前回から残った starting の整理（Reconcile）と、
// 永続化された待ちの消化を行う。ctx が終わると新しく流すのをやめ、送信中の依頼の終了を待ってから wait が戻る
// （送信は ctx で中断しない。半端に貼った指示を残さないため。ペインの操作は 1 つずつ lock_timeout などの上限で終わる）。
func (r *Runner) Start(ctx context.Context) (wait func()) {
	r.wg.Go(func() { r.loop(ctx) })
	return r.wg.Wait
}

func (r *Runner) loop(ctx context.Context) {
	for first := true; ; first = false {
		if !first {
			select {
			case <-ctx.Done():
				return
			case <-r.trigger:
			case <-r.s.Wake():
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err := r.pass(ctx); err != nil && ctx.Err() == nil {
			r.log.Warn("順番待ちを流せませんでした", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-r.s.Clock().After(queue.ErrorBackoff):
			}
		}
	}
}

// pass は流せる待ちをすべて予約して、1 件ずつ別の goroutine で送る。
func (r *Runner) pass(ctx context.Context) error {
	if err := r.s.Reconcile(ctx); err != nil {
		return err
	}
	for ctx.Err() == nil {
		snap, err := r.panes.Current(ctx)
		if err != nil {
			return err
		}
		for _, c := range r.s.Reconfirm(snap) { // 受理を確かめきれなかった依頼を、画面が読めたので確かめ直す
			r.wg.Go(func() { r.runOne(c) })
		}
		if !r.s.Claimable(snap) {
			return nil
		}
		claim, err := r.s.ClaimNext(ctx)
		if err != nil {
			return err
		}
		if claim == nil { // 強制再取得で、空きではなくなっていた
			return nil
		}
		r.wg.Go(func() { r.runOne(*claim) })
	}
	return nil
}

// runOne は予約した 1 件を送る。終了（ctx の取り消し）では中断しない。終わったら、次の待ちを流せるよう Wake を出す。
func (r *Runner) runOne(c queue.Claim) {
	ctx := context.Background()
	if _, err := r.s.Run(ctx, c, r.send, r.close); err != nil {
		r.log.Warn("順番待ちの依頼を送れませんでした", "queue_id", c.Entry.ID, "pane", c.Ref.Pos, "err", err)
	}
	r.s.Kick()
}
