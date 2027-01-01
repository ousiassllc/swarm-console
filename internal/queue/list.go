package queue

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// Listed は一覧・取得で返す 1 件。Position は順番（starting を先に、そのあとに waiting を流れる順に 1 から。failed は 0）。
// HeldBy は waiting のスイープ系の依頼を止めている、同じ repo の先のスイープ系の依頼の queue_id（Issue #199。止められていなければ ""）。
type Listed struct {
	Entry
	Position int
	HeldBy   string
}

// List は visible（session を見てよいか）な依頼を作った順に返す。期限切れの failed は載せない。
// 読むだけ（/report からも呼ばれる）なので、queue.json は書かない。
func (s *Scheduler) List(visible func(session string) bool) []Listed {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked(visible)
}

func (s *Scheduler) listLocked(visible func(session string) bool) []Listed {
	s.expireLocked()
	out := []Listed{}
	pos := s.positionsLocked()
	for _, e := range s.entries {
		if !visible(e.Session) {
			continue
		}
		l := Listed{Entry: e.clone(), Position: pos[e.ID]}
		if e.State == StateWaiting {
			l.HeldBy = s.sweepHolderLocked(e)
		}
		out = append(out, l)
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
// （starting・作業中は working）、Pane は予約中・作業中のペインの位置。
type CancelResult struct {
	Canceled bool
	State    string
	Pane     string
}

// Cancel は waiting と failed の依頼を消す（failed を消すと、その重複の鍵はすぐ外れる。消していない failed は 7 日残る）。
// starting・作業中（ペインが working・asking・stalled の受理済み）は消さず、Canceled: false と Pane を返す
// （動いている omp には何も送らない。Esc も送らない）。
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
		if e.State == StateStarting {
			return CancelResult{State: string(e.State), Pane: e.PanePos}, nil
		}
		s.removeLocked(i)
		if err := s.saveLocked(); err != nil {
			s.entries = slices.Insert(s.entries, i, e)
			return CancelResult{}, err
		}
		s.Kick() // 取り消しで、ほかの待ちが先に流れるかもしれない
		return CancelResult{Canceled: true}, nil
	}
	for _, a := range s.active {
		if a.QueueID == id && visible(a.Session) {
			return CancelResult{State: "working", Pane: a.PanePos}, nil
		}
	}
	return CancelResult{}, apperr.New(apperr.NotFound, "field", "queue_id")
}

// MoveFront は waiting の依頼 id を、waiting の先頭（先頭へ入れた依頼の前）へ移し、移したあとの順番を返す（Issue #201。starting は追い越さない）。
// starting・failed・受理済みは invalid_state（state と、あれば pane）。無い・session が許可外は not_found。
func (s *Scheduler) MoveFront(ctx context.Context, id string, visible func(session string) bool) (int, error) {
	snap, err := s.panes.Current(ctx)
	if err != nil {
		return 0, apperr.Wrap(apperr.Internal, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	if e, i := s.entryLocked(id); e != nil && visible(e.Session) {
		if e.State != StateWaiting {
			return 0, apperr.New(apperr.InvalidState, "state", string(e.State), "pane", e.PanePos)
		}
		prev, wasFront := slices.Clone(s.entries), e.Front
		first := slices.IndexFunc(s.entries, func(o *Entry) bool { return o.State == StateWaiting })
		s.entries, e.Front = slices.Insert(slices.Delete(s.entries, i, i+1), first, e), true
		if err := s.saveLocked(); err != nil {
			s.entries, e.Front = prev, wasFront
			return 0, err
		}
		s.Kick() // 順番が変わった。先頭の待ちを先に流せるかもしれない
		return s.positionLocked(id), nil
	}
	for _, a := range s.active {
		if a.QueueID == id && visible(a.Session) {
			return 0, apperr.New(apperr.InvalidState, "state", string(agent.StateWorking), "pane", a.PanePos)
		}
	}
	return 0, apperr.New(apperr.NotFound, "field", "queue_id")
}

func (s *Scheduler) entryLocked(id string) (*Entry, int) {
	for i, e := range s.entries {
		if e.ID == id {
			return e, i
		}
	}
	return nil, -1
}

func (s *Scheduler) removeLocked(i int) {
	s.entries = append(s.entries[:i], s.entries[i+1:]...)
}
