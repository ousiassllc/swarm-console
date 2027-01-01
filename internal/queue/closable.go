package queue

import (
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// fate は受理済みの記録のペインが、いまどうなっているか。
type fate int

const (
	fateBusy fate = iota // まだ作業中（記録を残す）
	fateIdle             // idle に戻った（自動クローズの対象にして、記録は外す）
	fateGone             // shell に戻った・消えた（記録を外す）
)

// fateOf は受理済みの記録のペインの状態を見る。idle・shell に戻ったか、ペインが消えたときだけ外す
// （unknown など判定できない状態は外さない）。受理より前に取ったスナップショットは古いので、その時点の状態は信じない（残す）。
// ペインの一覧が空のスナップショットは、tmux に繋がらなかった・一覧を取れなかっただけかもしれないので、消えたとは見ない（残す）。
func fateOf(snap *pane.Snapshot, a active) (fate, *pane.PaneState) {
	if !snap.At.After(a.AcceptedAt) || len(snap.Panes) == 0 {
		return fateBusy, nil
	}
	p, ok := snap.Find(a.Pane)
	if !ok {
		return fateGone, nil
	}
	switch p.State {
	case agent.StateIdle:
		return fateIdle, p
	case agent.StateShell:
		return fateGone, nil
	}
	return fateBusy, nil
}

// addClosableLocked は idle に戻った a を自動クローズの対象にする（同じペインの古い記録は置き換える）。
// エージェントの pid・tmux サーバーの起動時刻が分からないペインは、別のペインと取り違えないと確かめられないので対象にしない。
// autoclose: false で受理した依頼と、設定（[autoclose]）で外したセッション・ペインも対象にしない（Issue #180 仕様 5・6）。
// 受理済みの記録は dispatch_task の受理だけ（手で流した dispatch は記録しない。追加の決定 A）。
func (s *Scheduler) addClosableLocked(snap *pane.Snapshot, a active, p *pane.PaneState) {
	s.dropClosableLocked(a.Pane)
	if a.NoAutoClose || p == nil || p.Agent == "" || p.AgentPID == 0 || snap.ServerStart == "" {
		return
	}
	if s.exclude != nil && s.exclude(p.Session, p.LocalPos()) {
		return
	}
	a.Noted = nil // 作業は終わった。note は queue_get・queue_list に出さないので、持ち越さない
	s.closable = append(s.closable, closable{active: a, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}

// HoldsIdleReport は p のペインの pane.idle_report を、自動クローズが閉じるかどうかを決めるまで出さずにおくか（Issue #180 仕様 4）。snap のうえで自動クローズの対象（idle に戻った受理済みの依頼で、同じエージェント）なら true。そのペインの通知は、自動クローズが
// 決めたあとに 1 回だけ（closed・理由つきで）出す（決める前に外れたら、対象に残した h で FlushHeldReports が出す）。webhook が呼ぶ。
func (s *Scheduler) HoldsIdleReport(snap *pane.Snapshot, p *pane.PaneState, h HeldReport) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	for i := range s.closable {
		if c := &s.closable[i]; c.Pane == p.ID && c.AgentPID == p.AgentPID && c.ServerStart == snap.ServerStart && !c.TimedOut {
			h.HeldAt, h.PaneLocal, h.Note = snap.At, p.LocalPos(), p.Note
			c.Held, c.Resumed = &h, false
			s.saveBestEffortLocked()
			return true
		}
	}
	return false
}

// FlushHeldReports は決める前に外れた対象の置いた pane.idle_report を出してから、待ちを消す（間で落ちても次の起動で出す。event_id は同じ）。
func (s *Scheduler) FlushHeldReports() {
	s.flushMu.Lock() // 2 つの呼び出し（自動クローズと送る側）が同じ待ちを出して、後ろの待ちまで消さないように直列にする
	defer s.flushMu.Unlock()
	s.mu.Lock()
	list := slices.Clone(s.pending)
	s.mu.Unlock()
	for i := range list {
		s.events.IdleReport(list[i].report())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(list) > 0 {
		s.pending = slices.Delete(s.pending, 0, len(list)) // 足すのは後ろだけで、消すのはここだけ
		s.saveBestEffortLocked()
	}
}

// supersedeHeldLocked は paneID に次の作業を入れる前に、通知を置いている対象を外して、通知を出す待ちに移す（Issue #261）。wait_timeout を出したあとの対象も外す（送っている間に自動クローズが決めて、前の作業の通知を重ねないように）。ほかの対象は、受理されるまで残す（送れなかったら自動クローズの対象のまま）。順番待ちは予約したとき、手の dispatch は貼る直前（BeforeDispatch）に呼ぶ。変わったら true。
func (s *Scheduler) supersedeHeldLocked(paneID string) bool {
	return s.releaseClosableLocked(CloseSuperseded, func(c closable) bool { return c.Pane == paneID && (c.Held != nil || c.TimedOut) })
}

// dropClosableLocked は paneID の対象を外す（そのペインで新しい作業が始まった）。変わったら true。
func (s *Scheduler) dropClosableLocked(paneID string) bool {
	return s.releaseClosableLocked(CloseSuperseded, func(c closable) bool { return c.Pane == paneID })
}

// releaseClosableLocked は drop が true の対象を外し、通知を置いていた対象は reason で出す待ちに移す（Settle は使わない）。変わったら true。
func (s *Scheduler) releaseClosableLocked(reason string, drop func(closable) bool) bool {
	n := len(s.closable)
	s.closable = slices.DeleteFunc(s.closable, func(c closable) bool {
		if !drop(c) {
			return false
		}
		if c.Held != nil {
			s.pending = append(s.pending, pendingReport{closable: c, Reason: reason, DroppedAt: s.clk.Now()})
		}
		return true
	})
	return len(s.closable) != n
}

// pruneClosableLocked は staleTarget を外し（置いた通知は superseded で出す待ちに移す）、置いた通知の動き出し・戻りを印し、置いてから holdLimit たっても決まらない通知を wait_timeout で出す待ちに移す（対象には残す）。閉じている最中は触らない。変わったら true。
func (s *Scheduler) pruneClosableLocked(snap *pane.Snapshot) bool {
	now := s.clk.Now()
	open := func(c closable) bool { return s.reserved[c.Pane] != closeOwner }
	// 専用のペイン（Issue #234）は対象から外す（すでに対象だったものも。専用を外しても対象には戻らない）。
	dedicated := func(c closable) bool {
		p, ok := snap.Find(c.Pane)
		return ok && s.dedicated.Has(p.Session, p.LocalPos())
	}
	changed := s.releaseClosableLocked(CloseSuperseded, func(c closable) bool { return open(c) && (staleTarget(snap, c) || dedicated(c)) })
	for i := range s.closable {
		c := &s.closable[i]
		if !open(*c) || c.Held == nil {
			continue
		}
		if p, ok := snap.Find(c.Pane); ok && snap.At.After(c.AcceptedAt) {
			switch {
			case busyState(p.State) && !c.Resumed:
				c.Resumed, changed = true, true // 動き出した。通知は次の入力待ちで出す（superseded では出さない）
			case p.State == agent.StateIdle && c.Resumed:
				c.Resumed, c.Held.HeldAt, changed = false, snap.At, true // 入力待ちに戻った。待つ上限を数え直す
			}
		}
		if !c.Resumed && !now.Before(c.Held.HeldAt.Add(s.holdLimit)) {
			s.pending = append(s.pending, pendingReport{closable: *c, Reason: CloseWaitTimeout, DroppedAt: now})
			c.Held, c.TimedOut, changed = nil, true, true
		}
	}
	return changed
}

func busyState(st agent.State) bool {
	return st == agent.StateWorking || st == agent.StateAsking || st == agent.StateStalled
}

// staleTarget は c のペインが shell に戻った・消えた（一覧が空のときは見ない）、別のペイン（tmux サーバー・エージェントの起動し直し）になった、
// または作業中（working・asking・stalled）になったか（次に dispatch_task が受理するまで対象に戻らない）。通知を置いた対象は、作業中でも外さない（再開）。
func staleTarget(snap *pane.Snapshot, c closable) bool {
	if !snap.At.After(c.AcceptedAt) {
		return false
	}
	p, ok := snap.Find(c.Pane)
	if !ok {
		return len(snap.Panes) > 0
	}
	if p.State == agent.StateShell || p.Agent == "" ||
		(snap.ServerStart != "" && snap.ServerStart != c.ServerStart) || (p.AgentPID != 0 && p.AgentPID != c.AgentPID) {
		return true
	}
	return busyState(p.State) && c.Held == nil
}
