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
func fateOf(snap *pane.Snapshot, a active) (fate, *pane.PaneState) {
	if !snap.At.After(a.AcceptedAt) {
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
func (s *Scheduler) addClosableLocked(snap *pane.Snapshot, a active, p *pane.PaneState) {
	s.dropClosableLocked(a.Pane)
	if p == nil || p.Agent == "" || p.AgentPID == 0 || snap.ServerStart == "" {
		return
	}
	s.closable = append(s.closable, closable{active: a, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}

func (s *Scheduler) dropClosableLocked(paneID string) {
	s.closable = slices.DeleteFunc(s.closable, func(c closable) bool { return c.Pane == paneID })
}

// pruneClosableLocked は自動クローズの対象のうち、閉じるものが無くなった（shell に戻った・ペインが消えた・エージェントが無くなった）、
// ペインが idle 以外の作業（working・asking・stalled）になった（新しい作業を始めたペインは閉じない。次に dispatch_task が受理するまで対象に戻らない）、
// または別のペイン（tmux サーバーの再起動・エージェントの起動し直し）になったものを外す。変わったら true。
// ペインの一覧が空のスナップショットは、tmux に繋がらなかっただけかもしれないので、消えたとは見ない。
func (s *Scheduler) pruneClosableLocked(snap *pane.Snapshot) bool {
	n := len(s.closable)
	s.closable = slices.DeleteFunc(s.closable, func(c closable) bool {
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
	})
	return len(s.closable) != n
}
