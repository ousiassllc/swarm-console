package queue

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Claim は予約済みの 1 件（starting）と、その送り先のペイン。呼び出し側が Run で送る。
type Claim struct {
	Entry     Entry
	Ref       pane.Ref
	PaneState agent.State // 予約したときのペインの状態（shell なら起動してから送る）
	Confirm   bool        // 送り直さず、前に送った指示が受理されたかだけを確かめる（Reconfirm が返したもの）

	sentAt time.Time // 受理を確かめきれなかった送信が終わった時刻（あとで受理と分かったときの AcceptedAt）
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
// e.Front なら waiting の先頭（先頭へ入れた依頼の後ろ）に入れる（Issue #201。starting は追い越さない）。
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
	at := s.insertWaitingLocked(&ne)
	claim := s.claimLocked(snap, id)
	if claim == nil && !wait {
		s.removeLocked(at)
		s.mu.Unlock()
		return Submission{}, apperr.New(apperr.NoFreePane)
	}
	if err := s.saveLocked(); err != nil {
		s.removeLocked(at)
		if claim != nil {
			delete(s.reserved, claim.Ref.ID)
		}
		s.mu.Unlock()
		return Submission{}, err
	}
	sub := Submission{Entry: ne.clone(), Position: s.positionLocked(id), Claim: claim}
	s.mu.Unlock()
	if claim != nil {
		s.FlushHeldReports() // 前の作業の置いた通知は、次の作業の queue.started より前に出す（Issue #261）
		s.events.Started(eventOf(&claim.Entry, claim.Ref, claim.Entry.QueuedAt))
	} else {
		s.Kick() // 先に流せる別の待ちがあれば、それを流してもらう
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
		s.FlushHeldReports() // Submit と同じ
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

// insertWaitingLocked は新しい待ち e を entries に入れ、入れた位置を返す。e.Front なら先頭へ入れた待ちの後ろ・ほかの待ちの前、そうでなければ末尾。
func (s *Scheduler) insertWaitingLocked(e *Entry) int {
	at := len(s.entries)
	if i := slices.IndexFunc(s.entries, func(o *Entry) bool { return o.State == StateWaiting && !o.Front }); e.Front && i >= 0 {
		at = i
	}
	s.entries = slices.Insert(s.entries, at, e)
	return at
}

// nextLocked は waiting の並び順で最初の「流せる」1 件と、その空きペインを返す（無ければ nil）。空きの無い待ちと、先のスイープに止められた待ちは飛ばす。
func (s *Scheduler) nextLocked(snap *pane.Snapshot) (*Entry, *pane.PaneState) {
	for _, e := range s.entries {
		if e.State != StateWaiting || s.sweepHolderLocked(e) != "" {
			continue
		}
		if p := s.freePaneLocked(snap, e); p != nil {
			return e, p
		}
	}
	return nil, nil
}

// claimLocked は nextLocked の 1 件を starting にして予約する。only が空でなければ、その件を流すときだけ予約する（先に流せる別の待ちがあれば何もしない）。
func (s *Scheduler) claimLocked(snap *pane.Snapshot, only string) *Claim {
	e, p := s.nextLocked(snap)
	if e == nil || (only != "" && e.ID != only) {
		return nil
	}
	e.State, e.Pane, e.PanePos, e.PaneLocal, e.ServerStart = StateStarting, p.ID, p.ReportPos(), p.LocalPos(), snap.ServerStart
	s.reserved[p.ID] = e.ID
	s.supersedeHeldLocked(p.ID)
	return &Claim{Entry: e.clone(), Ref: pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}, PaneState: p.State}
}

func (s *Scheduler) undoClaimLocked(c *Claim) {
	if e, _ := s.entryLocked(c.Entry.ID); e != nil {
		e.State, e.Pane, e.PanePos, e.PaneLocal, e.SendingAt = StateWaiting, "", "", "", nil
	}
	delete(s.reserved, c.Ref.ID)
}

// freePaneLocked は e.Session のペインを位置順（T1→T2→…→B4）に見て、最初の空きを返す。無ければ nil。
// 空きは shell と idle（shell と idle は区別しない）で、予約中・受理済みで作業中のものは除く。
// idle は e.Agent が起動していて、作業フォルダが e.Cwd と同じで、plugin_dir が e.PluginDir と同じ（どちらも無いか同じ plugin_dir で起動した）ものだけ
// （違うペインは選ばず次の空きへ。plugin は起動してから読ませられない。Issue #203）。
// 専用のペイン（SetDedicated。Issue #234）は選ばない。
func (s *Scheduler) freePaneLocked(snap *pane.Snapshot, e *Entry) *pane.PaneState {
	for i := range snap.Panes {
		p := &snap.Panes[i]
		if p.Session != e.Session || s.busyLocked(p.ID) || s.dedicated.Has(p.Session, p.LocalPos()) {
			continue
		}
		if p.State == agent.StateShell || (p.State == agent.StateIdle && p.Agent == e.Agent && sameDir(p.Cwd, e.Cwd) && s.plugins.Of(snap, p) == e.PluginDir) {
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

// positionsLocked は queue_id ごとの順番（1 始まり。starting を先に、waiting を並び順に。failed は無い）。
func (s *Scheduler) positionsLocked() map[string]int {
	out := make(map[string]int, len(s.entries))
	for _, state := range []State{StateStarting, StateWaiting} {
		for _, e := range s.entries {
			if e.State == state {
				out[e.ID] = len(out) + 1
			}
		}
	}
	return out
}
func (s *Scheduler) positionLocked(id string) int { return s.positionsLocked()[id] } // failed は 0

// Guard は、queue_id を持たない通常の dispatch（ペイン指定）が使うペインを予約する。そのペインがすでに予約中（starting）・dispatch_task が受理して作業中なら invalid_state（何も予約しない）。
// ペインの実際の状態（working など shell・idle 以外）は、このあとの Ops.Dispatch が取り直して invalid_state にする。
// 前の依頼の自動クローズの対象と置いた通知は、ここでは外さない（何も送らずに断ることがある。貼る直前に BeforeDispatch で外す）。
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
		s.Kick() // 通常の dispatch が終わってペインの予約が解けた。待ちを流せるかもしれない
	}), nil
}

// BeforeDispatch は、Guard で予約したペインに指示文を貼る直前に呼ぶ。前の作業の置いた通知を、次の作業が入る前に出す（Issue #261）。
func (s *Scheduler) BeforeDispatch(ref pane.Ref) {
	s.mu.Lock()
	if s.supersedeHeldLocked(ref.ID) {
		s.saveBestEffortLocked()
	}
	s.mu.Unlock()
	s.FlushHeldReports()
}
