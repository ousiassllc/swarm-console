package ops

import (
	"context"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/screencheck"
)

// clearDraft は、idle のペイン p に前の指示が残っているかもしれなければ、残っていると読めるときに入力欄を片付ける（discardLeft）。片付けて idle と読めなければエラー（貼らない）。
func (o *Operator) clearDraft(ctx context.Context, p pane.PaneState, ad agent.Adapter) error {
	if _, ok := o.drafts.Get(p.ID); !ok {
		return nil
	}
	if err := o.discardLeft(ctx, p.ID, ad); err != nil {
		return err
	}
	if st := o.stateOf(ctx, p.ID); st != agent.StateIdle {
		return apperr.New(apperr.InvalidState, "pane", p.Pos, "state", string(st))
	}
	o.drafts.Forget(p.ID)
	return nil
}

// confirmDelivery は、前の Dispatch が受理を確かめきれなかった text を、貼り直さずに確かめ直す（DispatchArgs.Confirm）。作業中なら invalid_state（受理されていた）。
// 会話の記録にあれば受理。記録を読めて無いか、記録では決められなくても入力欄に残っていると読めれば、入力欄を片付けて NotDelivered を返す。
// どちらでもなければ不明のまま（Unknown）返す。読めない間に受理して終えたのかもしれないので、idle だけでは送れていないと決めない。
func (o *Operator) confirmDelivery(ctx context.Context, p pane.PaneState, ad agent.Adapter, text string) (pane.DispatchResult, error) {
	if err := allow(p, agent.StateIdle); err != nil {
		return pane.DispatchResult{}, err
	}
	found, readable := false, false
	if v, ok := o.drafts.Get(p.ID); ok && v.Text == text {
		found, readable = o.recorded(ctx, p.ID, ad, p.AgentPID, text, v.Since)
	}
	if found {
		o.drafts.Forget(p.ID)
		return pane.DispatchResult{OK: true, Accepted: true, State: p.State}, nil
	}
	if !readable && !o.leftInInput(ctx, p.ID, ad, text) {
		return pane.DispatchResult{State: p.State, Unknown: true}, nil
	}
	if err := o.clearDraft(ctx, p, ad); err != nil {
		return pane.DispatchResult{}, err
	}
	return pane.DispatchResult{State: p.State, Unknown: true, NotDelivered: true}, nil
}

// leftInInput は、画面の入力欄に text か貼り付けの印が残っていると読めるか（agent.InputReader）。画面や入力欄が読めなければ偽。
func (o *Operator) leftInInput(ctx context.Context, id string, ad agent.Adapter, text string) bool {
	ir, ok := ad.(agent.InputReader)
	if !ok {
		return false
	}
	st, rd := o.look(ctx, id, ad)
	if st != agent.StateIdle || rd.Native {
		return false
	}
	return holds(ir, rd, text)
}

// discardLeft は、id の入力欄に残った指示を送らずに捨てる。入力欄を読める画面では、指示か貼り付けの印が残っていると読めるときだけ
// C-c を打つ（空の入力欄への C-c で終了するエージェントがあると指示文がシェルに渡る。人の打ちかけの下書きも消さない）。
// 画面が読めなければエラー。入力欄を読めない画面（tern）は、pane_close と同じく C-c を打つ。
func (o *Operator) discardLeft(ctx context.Context, id string, ad agent.Adapter) error {
	if ir, ok := ad.(agent.InputReader); ok {
		if err := o.menuGone(ctx, id, ad); err != nil {
			return err
		}
		st, rd := o.look(ctx, id, ad)
		if st == agent.StateUnknown {
			return apperr.New(apperr.InvalidState, "pane", id, "state", string(st))
		}
		if v, _ := o.drafts.Get(id); !rd.Native && !holds(ir, rd, v.Text) {
			return nil
		}
	}
	return o.discardDraft(ctx, id, ad)
}

// holds は入力欄に text か貼り付けの印が残っていると読めるか。/スキル名 の 1 行目だけを打って残りの貼り付けに失敗すると
// （agent.SlashTyper）、入力欄には 1 行目だけが残るので、それも残りとみなす。
func holds(ir agent.InputReader, rd pane.Reading, text string) bool {
	input, pasted := ir.InputText(agent.NewScreen(rd.Lines))
	first, _, slash := screencheck.SplitSlashCommand(text)
	return pasted || screencheck.InInput(input, text) || slash && strings.Join(strings.Fields(input), " ") == strings.Join(strings.Fields(first), " ")
}

// discardUndelivered は、送れなかった指示を入力欄に残さない（discardLeft）。idle と読めなければ何も送らない。
// 失敗は結果を変えずログに残す。片付けられなければ drafts に残り、次に貼る前に片付ける。
func (o *Operator) discardUndelivered(ctx context.Context, id string, ad agent.Adapter) {
	if st := o.stateOf(ctx, id); st != agent.StateIdle {
		o.deps.Logger.Warn("送れなかった指示を入力欄から捨てませんでした（idle ではありません）", "pane", id, "state", st)
		return
	}
	if err := o.discardLeft(ctx, id, ad); err != nil {
		o.deps.Logger.Warn("送れなかった指示を入力欄から捨てられませんでした", "pane", id, "err", err)
		return
	}
	o.drafts.Forget(id)
}
