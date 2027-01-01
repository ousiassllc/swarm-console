package queue

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Reconcile はサーバーを起動し直したとき、前回から starting のまま残っていた依頼を 1 度だけ片付ける。
// 二重に送らないことを最優先にして、観測できたことだけで決める（投機的に送り直さない）:
//   - 送り始めていない（sending_at が無い。予約しただけ）→ waiting に戻す。
//   - 送り始めていて、ペインが作業中（working・asking・stalled）→ 受理済みとして重複判定の記録を残す。
//   - それ以外（idle・shell・unknown・ペインが無い。送ったか分からない）→ failed（reason: interrupted）にしてペインを空きに戻す。
//
// スナップショットを取れなければエラーで、依頼は starting のまま（次の呼び出しでもう一度試す）。
func (s *Scheduler) Reconcile(ctx context.Context) error {
	s.mu.Lock()
	pending := len(s.restored) > 0
	s.mu.Unlock()
	if !pending {
		return nil
	}
	snap, err := s.panes.Refresh(ctx)
	if err != nil {
		return apperr.Wrap(apperr.Internal, err)
	}
	var failed []Event
	notes := map[string]map[string]json.RawMessage{} // ペイン ID → 受理済みと分かった依頼のメモ
	s.mu.Lock()
	for _, id := range s.restored {
		e, _ := s.entryLocked(id)
		if e == nil || e.State != StateStarting {
			continue
		}
		ref := pane.Ref{ID: e.Pane, Pos: e.PanePos, Local: e.PaneLocal}
		if e.SendingAt == nil {
			s.undoClaimLocked(&Claim{Entry: *e, Ref: ref})
			continue
		}
		if p, ok := snap.Find(e.Pane); ok && slices.Contains([]agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled}, p.State) {
			if e.NoteGiven && e.ServerStart != "" && e.ServerStart == snap.ServerStart { // 別の tmux サーバーの同じ ID は別のペイン
				notes[e.Pane] = cloneNote(e.Note)
			}
			s.acceptLocked(e, e.Pane, e.PanePos, s.clk.Now())
			continue
		}
		if ev, ok := s.failLocked(id, ref, ReasonInterrupted); ok {
			failed = append(failed, ev)
		}
	}
	s.restored = nil
	s.saveBestEffortLocked()
	s.mu.Unlock()
	for id, note := range notes { // 送ったあと、メモを保存する前に止まったかもしれない
		if s.recovered != nil {
			s.recovered(context.WithoutCancel(ctx), id, note) // 受理は保存済み。取り消されても書く
		}
	}
	for _, ev := range failed {
		s.events.Failed(ev)
	}
	s.Kick()
	return nil
}
