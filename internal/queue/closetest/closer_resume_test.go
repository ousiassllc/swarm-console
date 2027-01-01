package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// N1: 通知を置いたあと、ペインがまた動き出した（omp の再開など）だけでは、置いていた通知を出さない。動いている間は wait_timeout の数にも入れない。
// 入力待ちに戻って自動クローズが決めたとき、その依頼の通知が 1 件だけ出る（superseded を出してから、もう 1 件出すことにならない）。
func TestHeldIdleReportIsKeptWhilePaneResumes(t *testing.T) {
	for _, st := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(st), func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.setState(finishedAt, agent.StateIdle)
			held := g.hold(t)
			g.pass(t)
			g.setState(finishedAt+time.Second, st)
			g.pass(t)
			g.setState(finishedAt+time.Hour, st) // 上限（5 分）を過ぎても、動いている間は出さない
			g.pass(t)
			if n := len(g.Sink.idleReports()); n != 0 || len(g.Targets(g.Reg.get())) != 1 {
				t.Fatalf("動き出しただけで通知した・対象から外した: %+v", g.Sink.idleReports())
			}
			g.setState(finishedAt+time.Hour+time.Minute, agent.StateIdle) // 入力待ちに戻った（上限は、ここから数え直す）
			g.hold(t)
			g.pass(t)
			g.setState(finishedAt+time.Hour+time.Minute+queue.IdleConfirm, agent.StateIdle)
			g.pass(t)
			rs := g.Sink.idleReports()
			if g.cl.count() != 1 || len(rs) != 1 || !rs[0].Closed || rs[0].CloseReason != queue.CloseDone || rs[0].QueueID != held.QueueID || rs[0].HeldSummary != nil {
				t.Fatalf("再開のあとの通知 = %+v, 閉じた = %v", rs, g.cl.closed)
			}
		})
	}
}

// N1: 動き出して入力待ちに戻ったとき、待つ上限（wait_timeout）は戻った時刻から数え直す。動く前に置いた時刻から数えて、戻った途端に出さない。
// 動き出したあと、そのペインが閉じられたら（置いた通知を出さずに消えないよう）superseded で 1 回だけ出す。
func TestHeldIdleReportResumeRestartsWaitAndStillFlushesWhenClosed(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.probe.SetJobs(true)
	g.setState(finishedAt, agent.StateIdle)
	held := g.hold(t)
	g.pass(t)
	g.setState(finishedAt+time.Minute, agent.StateWorking)
	g.pass(t)
	back := finishedAt + time.Hour
	g.setState(back, agent.StateIdle)
	g.pass(t)
	if len(g.Sink.idleReports()) != 0 {
		t.Fatalf("入力待ちに戻った途端に wait_timeout を出した: %+v", g.Sink.idleReports())
	}
	g.setState(back+queue.DefaultHoldLimit-time.Second, agent.StateIdle)
	g.pass(t)
	if len(g.Sink.idleReports()) != 0 {
		t.Fatalf("戻ってから上限の前に出した: %+v", g.Sink.idleReports())
	}
	g.setState(back+queue.DefaultHoldLimit, agent.StateIdle)
	g.pass(t)
	g.wantHeldReport(t, held, queue.CloseWaitTimeout)

	// 別の依頼で、動き出したあとに閉じられた場合。
	h := newCloseRig(t)
	h.finish(t)
	h.setState(finishedAt, agent.StateIdle)
	held = h.hold(t)
	h.pass(t)
	h.setState(finishedAt+time.Second, agent.StateWorking)
	h.pass(t)
	h.setState(finishedAt+time.Minute, agent.StateShell)
	h.pass(t)
	h.wantHeldReport(t, held, queue.CloseSuperseded)
}

// N1: 動き出した印・置いた通知は再起動をまたいで残る。出し直さず（二重に出さず）、消えもしない。
func TestHeldIdleReportResumeSurvivesRestart(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	held := g.hold(t)
	g.setState(finishedAt+time.Second, agent.StateWorking)
	g.Targets(g.Reg.get())
	g.reopen(t)
	g.closer = g.newCloser(nil)
	g.setState(finishedAt+time.Hour, agent.StateWorking)
	g.pass(t)
	if len(g.Sink.idleReports()) != 0 || len(g.Targets(g.Reg.get())) != 1 {
		t.Fatalf("再起動のあと、動いている間に通知した・対象から外した: %+v", g.Sink.idleReports())
	}
	g.setState(finishedAt+time.Hour+time.Second, agent.StateShell)
	g.reopen(t)
	g.closer = g.newCloser(nil)
	g.pass(t)
	g.wantHeldReport(t, held, queue.CloseSuperseded)
}

// N2: wait_timeout の通知を出したあと、再起動しても対象に残り、閉じてよくなれば閉じて、続きの通知（closed: true）を出す。
func TestWaitTimeoutTargetSurvivesRestartAndCloses(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.probe.SetJobs(true)
	g.setState(finishedAt, agent.StateIdle)
	held := g.hold(t)
	g.pass(t)
	g.setState(finishedAt+queue.DefaultHoldLimit, agent.StateIdle)
	g.pass(t)
	g.wantHeldReport(t, held, queue.CloseWaitTimeout)
	g.reopen(t)
	g.closer = g.newCloser(nil)
	g.probe.SetJobs(false)
	g.setState(finishedAt+queue.DefaultHoldLimit+time.Hour, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+queue.DefaultHoldLimit+time.Hour+queue.IdleConfirm, agent.StateIdle)
	g.pass(t)
	rs := g.Sink.idleReports()
	if g.cl.count() != 1 || len(rs) != 2 || !rs[1].Closed || rs[1].CloseReason != queue.CloseDone || !rs[1].AfterTimeout || rs[1].QueueID != held.QueueID {
		t.Fatalf("再起動のあと閉じなかった・続きの通知が違う: %v / %+v", g.cl.closed, rs)
	}
}
