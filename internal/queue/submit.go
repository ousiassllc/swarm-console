package queue

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Claim は予約済みの 1 件（starting）と、その送り先のペイン。呼び出し側が Run で送る。
type Claim struct {
	Entry     Entry
	Ref       pane.Ref
	PaneState agent.State // 予約したときのペインの状態（shell なら起動してから送る）
}

// Submission は Submit の結果。
type Submission struct {
	Entry    Entry  // 受け付けた依頼（state は waiting、空きがあれば starting）
	Position int    // 順番（1 始まり。順番待ちと starting を数える）
	Claim    *Claim // 空きがあって予約したときだけ。呼び出し側が Run で送る
}

// Submit は検証済みの依頼 e を受け付ける。重複なら何も入れず duplicate_request（既存の queue_id つき）。
// 空きペインがあり、先に流すべき待ちが無ければ、そのペインを予約して starting にし Claim を返す（空き→予約中を 1 回のロックで）。
// 無ければ wait のとき waiting で入れ、wait: false ならすぐ no_free_pane（何も入れない）。
// e の ID・QueuedAt・State・Pane は上書きする。
func (s *Scheduler) Submit(ctx context.Context, e Entry, wait bool) (Submission, error) {
	id, err := s.newID()
	if err != nil {
		return Submission{}, apperr.Wrap(apperr.Internal, err)
	}
	snap, err := s.lockFresh(ctx)
	if err != nil {
		return Submission{}, err
	}
	s.refreshLocked(snap)
	if err := s.duplicateLocked(e.Key()); err != nil {
		s.mu.Unlock()
		return Submission{}, err
	}
	ne := e.clone()
	ne.ID, ne.QueuedAt, ne.State, ne.Pane, ne.PanePos = id, s.clk.Now(), StateWaiting, "", ""
	s.entries = append(s.entries, &ne)
	claim := s.claimLocked(snap, id)
	if claim == nil && !wait {
		s.removeLocked(len(s.entries) - 1)
		s.mu.Unlock()
		return Submission{}, apperr.New(apperr.NoFreePane)
	}
	if err := s.saveLocked(); err != nil {
		s.removeLocked(len(s.entries) - 1)
		if claim != nil {
			delete(s.reserved, claim.Ref.ID)
		}
		s.mu.Unlock()
		return Submission{}, err
	}
	sub := Submission{Entry: ne.clone(), Position: s.positionLocked(id), Claim: claim}
	s.mu.Unlock()
	if claim != nil {
		s.events.Started(eventOf(&claim.Entry, claim.Ref, claim.Entry.QueuedAt))
	} else {
		s.kick() // 先に流せる別の待ちがあれば、それを流してもらう
	}
	return sub, nil
}

// ClaimNext は順番待ちのうち、空きペインがある最初の 1 件を予約して返す（空きが無ければ nil）。
// ペインが空いたことを知った側（順番待ちの自動消化）が呼ぶ入口。送るのは呼び出し側が Run で行う。
func (s *Scheduler) ClaimNext(ctx context.Context) (*Claim, error) {
	snap, err := s.lockFresh(ctx)
	if err != nil {
		return nil, err
	}
	s.refreshLocked(snap)
	claim := s.claimLocked(snap, "")
	if claim != nil {
		if err := s.saveLocked(); err != nil {
			s.undoClaimLocked(claim)
			s.mu.Unlock()
			return nil, err
		}
	}
	s.mu.Unlock()
	if claim != nil {
		s.events.Started(eventOf(&claim.Entry, claim.Ref, s.clk.Now()))
	}
	return claim, nil
}

// lockFresh はスナップショットを取り直し、s.mu を取って返す（呼び出し側が離す）。取っている間に通常の dispatch の予約が解けたら取り直す
// （手の dispatch は受理済みの記録に残らないので、送る前の古いスナップショットでは空きに見え、同じペインへ二重に送ってしまう）。
func (s *Scheduler) lockFresh(ctx context.Context) (*pane.Snapshot, error) {
	s.mu.Lock()
	for {
		gen := s.dispatched
		s.mu.Unlock()
		snap, err := s.panes.Refresh(ctx)
		if err != nil {
			return nil, apperr.Wrap(apperr.Internal, err)
		}
		if s.mu.Lock(); s.dispatched == gen {
			return snap, nil
		}
	}
}

// claimLocked は順番待ち（作った順）の最初の「空きペインがある」1 件を starting にして予約する。
// only が空でなければ、その件を流すときだけ予約する（先に流せる別の待ちがあれば何もしない。その待ちが先）。
func (s *Scheduler) claimLocked(snap *pane.Snapshot, only string) *Claim {
	for _, e := range s.entries {
		if e.State != StateWaiting {
			continue
		}
		p := s.freePaneLocked(snap, e.Session, e.Agent, e.Cwd)
		if p == nil {
			continue
		}
		if only != "" && e.ID != only {
			return nil
		}
		e.State, e.Pane, e.PanePos, e.PaneLocal = StateStarting, p.ID, p.ReportPos(), p.LocalPos()
		s.reserved[p.ID] = e.ID
		return &Claim{Entry: e.clone(), Ref: pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}, PaneState: p.State}
	}
	return nil
}

func (s *Scheduler) undoClaimLocked(c *Claim) {
	if e, _ := s.entryLocked(c.Entry.ID); e != nil {
		e.State, e.Pane, e.PanePos, e.PaneLocal, e.SendingAt = StateWaiting, "", "", "", nil
	}
	delete(s.reserved, c.Ref.ID)
}

// freePaneLocked は session のペインを位置順（T1→T2→…→B4）に見て、最初の空きを返す。無ければ nil。
// 空きは shell と idle（shell と idle は区別しない）で、予約中・受理済みで作業中のものは除く。
// idle は agentName のエージェントが起動していて、いまの作業フォルダが cwd と同じものだけ（違うペインは選ばず、次の空きへ）。
func (s *Scheduler) freePaneLocked(snap *pane.Snapshot, session, agentName, cwd string) *pane.PaneState {
	for i := range snap.Panes {
		p := &snap.Panes[i]
		if p.Session != session || s.busyLocked(p.ID) {
			continue
		}
		if p.State == agent.StateShell || (p.State == agent.StateIdle && p.Agent == agentName && sameDir(p.Cwd, cwd)) {
			return p
		}
	}
	return nil
}

// sameDir は 2 つの絶対パスが同じ場所か（字面を Clean して比べる。空は一致しない。リンクの解決はしない：cwd は検証のときに解決済みで、tmux は実パスを返す）。
func sameDir(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// busyLocked は id のペインが予約中、または受理済みで作業中として記録されているか。
func (s *Scheduler) busyLocked(id string) bool {
	if _, ok := s.reserved[id]; ok {
		return true
	}
	for _, a := range s.active {
		if a.Pane == id {
			return true
		}
	}
	return false
}

// duplicateLocked は key の依頼がすでに（待ち中・starting・作業中・7 日以内の failed で）あれば duplicate_request を返す。
func (s *Scheduler) duplicateLocked(key string) error {
	for _, e := range s.entries {
		if e.Key() == key {
			kv := []any{"queue_id", e.ID, "state", string(e.State)}
			if e.PanePos != "" {
				kv = append(kv, "pane", e.PanePos)
			}
			return apperr.New(apperr.DuplicateRequest, kv...)
		}
	}
	for _, a := range s.active {
		if a.Key == key {
			return apperr.New(apperr.DuplicateRequest, "queue_id", a.QueueID, "state", string(agent.StateWorking), "pane", a.PanePos)
		}
	}
	return nil
}

// positionLocked は id の順番（1 始まり。順番待ちと starting を作った順に数える）。failed は 0。
func (s *Scheduler) positionLocked(id string) int {
	n := 0
	for _, e := range s.entries {
		if e.State == StateFailed {
			continue
		}
		n++
		if e.ID == id {
			return n
		}
	}
	return 0
}

// Guard は、queue_id を持たない通常の dispatch（ペイン指定）が使うペインを予約する。
// そのペインがすでに予約中（starting）・dispatch_task が受理して作業中なら invalid_state（何も予約しない）。
// ペインの実際の状態（working など shell・idle 以外）は、このあとの Ops.Dispatch が取り直して invalid_state にする。
// 返す release は送信のあとに必ず呼ぶ（何度呼んでもよい）。受理されたペインは次のスナップショットで working になるので、記録は残さない。
func (s *Scheduler) Guard(ctx context.Context, ref pane.Ref) (release func(), err error) {
	snap, err := s.panes.Current(ctx)
	if err != nil {
		return nil, apperr.Wrap(apperr.Internal, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	if owner, ok := s.reserved[ref.ID]; ok {
		state := string(StateStarting)
		if owner == closeOwner {
			state = stateClosing
		}
		return nil, apperr.New(apperr.InvalidState, "pane", ref.Pos, "state", state)
	}
	for _, a := range s.active {
		if a.Pane == ref.ID {
			return nil, apperr.New(apperr.InvalidState, "pane", ref.Pos, "state", string(agent.StateWorking))
		}
	}
	s.reserved[ref.ID] = dispatchOwner
	return sync.OnceFunc(func() {
		s.mu.Lock()
		delete(s.reserved, ref.ID)
		s.dispatched++
		s.mu.Unlock()
		s.kick() // 通常の dispatch が終わってペインの予約が解けた。待ちを流せるかもしれない
	}), nil
}
