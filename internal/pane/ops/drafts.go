package ops

import (
	"context"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// draft は貼ったが受理を確かめていない指示。入力欄に残っているかもしれない。
type draft struct {
	text  string
	since time.Time // 貼る前の時刻（会話の記録は、これ以降を見る）
}

// drafts は draft をペインごとに覚える（サーバーのメモリだけ。Issue #258）。受理を確かめるか、入力欄を片付けたら消す。
// 覚えているペインに次の指示を貼るときは、先に入力欄を片付ける（残った指示と混ざって送られないように）。
type drafts struct {
	mu sync.Mutex
	m  map[string]draft
}

func newDrafts() *drafts { return &drafts{m: map[string]draft{}} }

func (d *drafts) put(id string, v draft) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.m[id] = v
}

func (d *drafts) get(id string) (draft, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	v, ok := d.m[id]
	return v, ok
}

func (d *drafts) forget(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.m, id)
}

// clearDraft は、idle のペイン p に前の指示が残っているかもしれなければ、入力欄を片付ける。片付けて idle と読めなければエラー（貼らない）。
func (o *Operator) clearDraft(ctx context.Context, p pane.PaneState, ad agent.Adapter) error {
	if _, ok := o.drafts.get(p.ID); !ok {
		return nil
	}
	if err := o.discardDraft(ctx, p.ID, ad); err != nil {
		return err
	}
	if st := o.stateOf(ctx, p.ID); st != agent.StateIdle {
		return apperr.New(apperr.InvalidState, "pane", p.Pos, "state", string(st))
	}
	o.drafts.forget(p.ID)
	return nil
}

// confirmDelivery は、前の Dispatch が受理を確かめきれなかった text を、貼り直さずに確かめ直す（DispatchArgs.Confirm）。
// 会話の記録にあれば受理。idle で記録にも無ければ、入力欄を片付けて NotDelivered を返す。作業中なら invalid_state（受理されていた）。
func (o *Operator) confirmDelivery(ctx context.Context, p pane.PaneState, ad agent.Adapter, text string) (pane.DispatchResult, error) {
	if err := allow(p, agent.StateIdle); err != nil {
		return pane.DispatchResult{}, err
	}
	if v, ok := o.drafts.get(p.ID); ok && v.text == text && o.recorded(ctx, p.ID, ad, p.AgentPID, text, v.since) {
		o.drafts.forget(p.ID)
		return pane.DispatchResult{OK: true, Accepted: true, State: p.State}, nil
	}
	if err := o.clearDraft(ctx, p, ad); err != nil {
		return pane.DispatchResult{}, err
	}
	return pane.DispatchResult{State: p.State, Unknown: true, NotDelivered: true}, nil
}

// discardUndelivered は、送れなかった指示を入力欄に残さない（pane_close と同じ C-c）。idle と読めなければ何も送らない。
// 失敗は結果を変えずログに残す。片付けられなければ drafts に残り、次に貼る前に片付ける。
func (o *Operator) discardUndelivered(ctx context.Context, id string, ad agent.Adapter) {
	if st := o.stateOf(ctx, id); st != agent.StateIdle {
		o.deps.Logger.Warn("送れなかった指示を入力欄から捨てませんでした（idle ではありません）", "pane", id, "state", st)
		return
	}
	if err := o.discardDraft(ctx, id, ad); err != nil {
		o.deps.Logger.Warn("送れなかった指示を入力欄から捨てられませんでした", "pane", id, "err", err)
		return
	}
	o.drafts.forget(id)
}
