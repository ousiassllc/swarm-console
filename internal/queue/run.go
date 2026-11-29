package queue

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// SendFunc は予約済みの 1 件を実際に送る処理（tmux の操作）。ロックの外で呼ばれる。
// accepted は omp が指示を受け取ったか（Ops.Dispatch の accepted）。送れなかったときは err を返す。
// Q2 の再送（1 回だけ）は、この関数を差し替える・包む形で足す。
type SendFunc func(ctx context.Context, c Claim) (accepted bool, err error)

// ReasonNotAccepted は accepted: false のときの failed の理由。
const ReasonNotAccepted = "not_accepted"

// Run は c を send で送り、結果をロックの中で反映する。
// 受理された → 一覧から外し、重複判定用の記録（作業中）を持つ。受理されない・送れない → failed（予約を解除）。
// 返す err は send のエラーそのもの（受理されなかっただけなら nil、accepted は false）。
func (s *Scheduler) Run(ctx context.Context, c Claim, send SendFunc) (accepted bool, err error) {
	accepted, err = send(ctx, c)
	if err == nil && accepted {
		s.markAccepted(c)
		return true, nil
	}
	reason := ReasonNotAccepted
	if err != nil {
		reason = string(apperr.As(err).Code)
	}
	s.Fail(c, reason)
	return false, err
}

// markAccepted は c を一覧から外し、作業中として重複判定用に残す（accepted 後）。
func (s *Scheduler) markAccepted(c Claim) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, i := s.entryLocked(c.Entry.ID); i >= 0 {
		s.removeLocked(i)
	}
	delete(s.reserved, c.Ref.ID)
	s.active = append(s.active, active{
		Key: c.Entry.Key(), QueueID: c.Entry.ID, Session: c.Entry.Session,
		Pane: c.Ref.ID, PanePos: c.Ref.Pos, AcceptedAt: s.clk.Now(),
	})
	s.saveBestEffortLocked()
}

// Fail は予約中（starting）の c を failed にしてペインの予約を解除する。failed は 7 日、一覧と重複判定に残る。
// Q2 の「再送は 1 回だけ。それも失敗したら failed」は、2 回目の失敗でこれを呼ぶ。
func (s *Scheduler) Fail(c Claim, reason string) {
	s.mu.Lock()
	delete(s.reserved, c.Ref.ID)
	e, _ := s.entryLocked(c.Entry.ID)
	if e != nil {
		now := s.clk.Now()
		e.State, e.FailedAt, e.Reason = StateFailed, &now, reason
		s.saveBestEffortLocked()
	}
	s.mu.Unlock()
	s.events.Failed(Event{QueueID: c.Entry.ID, Pane: c.Ref.Pos, Reason: reason})
}

// Listed は一覧・取得で返す 1 件。Position は順番（waiting・starting を作った順に 1 から。failed は 0）。
type Listed struct {
	Entry
	Position int
}

// List は visible（session を見てよいか）な依頼を作った順に返す。期限切れの failed は載せない。
// 読むだけ（/report からも呼ばれる）なので、queue.json は書かない。
func (s *Scheduler) List(visible func(session string) bool) []Listed {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	out := []Listed{}
	n := 0
	for _, e := range s.entries {
		pos := 0
		if e.State != StateFailed {
			n++
			pos = n
		}
		if visible(e.Session) {
			out = append(out, Listed{Entry: e.clone(), Position: pos})
		}
	}
	return out
}

// Get は queue_id の 1 件。見えない（無い・session が許可外・受理済み）ときは not_found。
func (s *Scheduler) Get(id string, visible func(session string) bool) (Listed, error) {
	for _, l := range s.List(visible) {
		if l.ID == id {
			return l, nil
		}
	}
	return Listed{}, apperr.New(apperr.NotFound, "field", "queue_id")
}

// CancelResult は Cancel の結果。Canceled が false のとき、State は消せなかった理由の状態
// （starting・failed・作業中は working）、Pane は starting・作業中のペインの位置。
type CancelResult struct {
	Canceled bool
	State    string
	Pane     string
}

// Cancel は waiting の依頼だけを消す。starting・作業中（ペインが working など）・failed は消さず、
// Canceled: false と Pane を返す（動いている omp には何も送らない。Esc も送らない）。
// 無い・session が許可外は not_found。
func (s *Scheduler) Cancel(ctx context.Context, id string, visible func(session string) bool) (CancelResult, error) {
	snap, err := s.panes.Current(ctx)
	if err != nil {
		return CancelResult{}, apperr.Wrap(apperr.Internal, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	if e, i := s.entryLocked(id); e != nil && visible(e.Session) {
		if e.State != StateWaiting {
			return CancelResult{State: string(e.State), Pane: e.PanePos}, nil
		}
		s.removeLocked(i)
		if err := s.saveLocked(); err != nil {
			s.entries = slices.Insert(s.entries, i, e)
			return CancelResult{}, err
		}
		return CancelResult{Canceled: true}, nil
	}
	for _, a := range s.active {
		if a.QueueID == id && visible(a.Session) {
			return CancelResult{State: "working", Pane: a.PanePos}, nil
		}
	}
	return CancelResult{}, apperr.New(apperr.NotFound, "field", "queue_id")
}
