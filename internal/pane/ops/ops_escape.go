package ops

import (
	"context"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Escape は Esc を送って状態の遷移を待つ。許可は working・stalled・asking・idle。confirm の検査は tools 層。
func (o *Operator) Escape(ctx context.Context, ref pane.Ref) (pane.EscapeResult, error) {
	unlock, p, err := o.begin(ctx, ref, true)
	if err != nil {
		return pane.EscapeResult{}, err
	}
	defer unlock()
	if err := allow(p, agent.StateWorking, agent.StateStalled, agent.StateAsking, agent.StateIdle); err != nil {
		return pane.EscapeResult{}, err
	}
	ad, err := o.adapterFor(p)
	if err != nil {
		return pane.EscapeResult{}, err
	}
	before, _ := o.look(ctx, p.ID, ad)
	if err := o.sendKeys(ctx, p.ID, "Escape"); err != nil {
		return pane.EscapeResult{}, err
	}
	changed := func(ctx context.Context) bool {
		st, _ := o.look(ctx, p.ID, ad)
		return st != agent.StateUnknown && st != before
	}
	// 質問中は、質問の枠にフォーカスがある限り（質問が出た直後の既定の状態）、1 回目の Esc は質問を取り消さず、入力欄へフォーカスを移すだけ
	// （omp v19。tern の画面・普通の画面、1 問・複数問のどれでも同じ。testdata/screens/omp/ask-v19-unfocused.txt）。
	// 短く待って、まだ質問のままなら Esc をもう 1 回だけ送る（取り消しになる）。すでに入力欄にフォーカスがあれば 1 回目で取り消され、2 回目は送らない。
	// 作業中・idle は 1 回だけ（作業中のエージェントを 2 回目の Esc で続けて中断しない）。
	wait := o.deps.Cfg.AcceptTimeout
	if before == agent.StateAsking {
		wait = escapeFocusSettle
	}
	moved, werr := o.waitFor(ctx, wait, pollStep, changed)
	if werr == nil && !moved && before == agent.StateAsking {
		if st, _ := o.look(ctx, p.ID, ad); st == agent.StateAsking {
			if err := o.sendKeys(ctx, p.ID, "Escape"); err != nil {
				o.logEscape(ctx, p.ID)
				return pane.EscapeResult{}, err
			}
		}
		moved, werr = o.waitFor(ctx, o.deps.Cfg.AcceptTimeout, pollStep, changed)
	}
	// Esc は送ったので、待ちが途中で打ち切られても記録は残す。
	o.logEscape(ctx, p.ID)
	if werr != nil {
		return pane.EscapeResult{}, werr
	}
	active := before == agent.StateWorking || before == agent.StateAsking
	return pane.EscapeResult{OK: moved, State: o.stateOf(ctx, p.ID), Interrupted: moved && active}, nil
}

// escapeFocusSettle は質問中に Esc を送ったあと、状態が変わるのを待つ時間。変わらなければ Esc をもう 1 回送る。
const escapeFocusSettle = 2 * time.Second

// logEscape は Esc を送ったことをメモのログに残す。残せなくても結果は変えない。
func (o *Operator) logEscape(ctx context.Context, id string) {
	if _, err := o.deps.Notes.Log(context.WithoutCancel(ctx), id, escapeLog); err != nil {
		o.deps.Logger.Warn("Esc のログを残せませんでした", "pane", id, "err", err)
	}
}
