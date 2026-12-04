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
	s.closable = append(s.closable, closable{active: a, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}

// HoldsIdleReport は p のペインの pane.idle_report を、自動クローズが閉じるかどうかを決めるまで出さずにおくか（Issue #180 仕様 4）。
// snap のうえで自動クローズの対象（idle に戻った受理済みの依頼で、同じエージェント）なら true。そのペインの通知は、自動クローズが
// 決めたあとに 1 回だけ（closed・理由つきで）出す（決める前に外れたら、対象に残した h で FlushHeldReports が出す）。webhook が呼ぶ。
func (s *Scheduler) HoldsIdleReport(snap *pane.Snapshot, p *pane.PaneState, h HeldReport) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	for i := range s.closable {
		if c := &s.closable[i]; c.Pane == p.ID && c.AgentPID == p.AgentPID && c.ServerStart == snap.ServerStart {
			h.HeldAt, h.PaneLocal, h.Note = snap.At, p.LocalPos(), p.Note
			c.Held = &h
			s.saveBestEffortLocked()
			return true
		}
	}
	return false
}

// FlushHeldReports は決める前に外れた対象の置いた pane.idle_report を出してから、待ちを消す（間で落ちても次の起動で出す。event_id は同じ）。
func (s *Scheduler) FlushHeldReports() {
	s.mu.Lock()
	list := slices.Clone(s.pending)
	s.mu.Unlock()
	for i := range list {
		s.events.IdleReport(list[i].report())
	}
	if len(list) > 0 {
		s.mu.Lock()
		s.pending = slices.Delete(s.pending, 0, len(list)) // 足すのは後ろだけで、消すのはここだけ
		s.saveBestEffortLocked()
		s.mu.Unlock()
	}
}

// dropClosableLocked は paneID の対象を外す（そのペインで新しい作業が始まった）。変わったら true。
func (s *Scheduler) dropClosableLocked(paneID string) bool {
	return s.releaseClosableLocked(CloseSuperseded, func(c closable) bool { return c.Pane == paneID })
}

// releaseClosableLocked は drop が true の対象を外す。webhook が通知を置いていた対象は、reason（Close…）で出す待ちに移す
// （決めたときだけ通知する Settle は使わない）。変わったら true。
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

// pruneClosableLocked は自動クローズの対象のうち、決める前に外すもの（staleTarget）と、通知を置いてから HoldLimit たっても
// 決まらないものを外す。閉じている最中（BeginClose の予約中）のものは外さない（決めて通知するのは Closer）。変わったら true。
func (s *Scheduler) pruneClosableLocked(snap *pane.Snapshot) bool {
	now := s.clk.Now()
	open := func(c closable) bool { return s.reserved[c.Pane] != closeOwner }
	stale := s.releaseClosableLocked(CloseSuperseded, func(c closable) bool { return open(c) && staleTarget(snap, c) })
	late := s.releaseClosableLocked(CloseWaitTimeout, func(c closable) bool {
		return open(c) && c.Held != nil && !now.Before(c.Held.HeldAt.Add(HoldLimit))
	})
	return stale || late
}

// staleTarget は c のペインで、閉じるものが無くなった（shell に戻った・ペインが消えた・エージェントが無くなった）、
// idle 以外の作業（working・asking・stalled）になった（新しい作業を始めたペインは閉じない。次に dispatch_task が受理するまで対象に戻らない）、
// または別のペイン（tmux サーバーの再起動・エージェントの起動し直し）になったか。
// ペインの一覧が空のスナップショットは、tmux に繋がらなかっただけかもしれないので、消えたとは見ない。
func staleTarget(snap *pane.Snapshot, c closable) bool {
	if !snap.At.After(c.AcceptedAt) {
		return false
	}
	p, ok := snap.Find(c.Pane)
	switch {
	case !ok:
		return len(snap.Panes) > 0
	case p.State == agent.StateShell || p.Agent == "":
		return true
	case p.State == agent.StateWorking || p.State == agent.StateAsking || p.State == agent.StateStalled:
		return true
	case snap.ServerStart != "" && snap.ServerStart != c.ServerStart:
		return true
	case p.AgentPID != 0 && p.AgentPID != c.AgentPID:
		return true
	}
	return false
}
