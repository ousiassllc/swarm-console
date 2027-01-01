package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// N1: 通知を置いたあと、ペインがまた動き出した（omp の再開など）だけでは、置いていた通知を出さない。動いている間は wait_timeout の数にも入れない。
// 入力待ちに戻って自動クローズが決めたとき、その依頼の通知が 1 件だけ出る（superseded を出してから、もう 1 件出すことにならない）。
func TestHeldIdleReportIsKeptWhilePaneResumes(t *testing.T) {
	for _, st := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(st), func(t *testing.T) {
			g := closerig.NewCloseRig(t)
			g.Finish(t)
			g.SetState(closerig.FinishedAt, agent.StateIdle)
			held := g.Hold(t)
			g.Pass(t)
			g.SetState(closerig.FinishedAt+time.Second, st)
			g.Pass(t)
			g.SetState(closerig.FinishedAt+time.Hour, st) // 上限（5 分）を過ぎても、動いている間は出さない
			g.Pass(t)
			if n := len(g.Sink.IdleReports()); n != 0 || len(g.Targets(g.Reg.Get())) != 1 {
				t.Fatalf("動き出しただけで通知した・対象から外した: %+v", g.Sink.IdleReports())
			}
			g.SetState(closerig.FinishedAt+time.Hour+time.Minute, agent.StateIdle) // 入力待ちに戻った（上限は、ここから数え直す）
			g.Hold(t)
			g.Pass(t)
			g.SetState(closerig.FinishedAt+time.Hour+time.Minute+queue.IdleConfirm, agent.StateIdle)
			g.Pass(t)
			rs := g.Sink.IdleReports()
			if g.Cl.Count() != 1 || len(rs) != 1 || !rs[0].Closed || rs[0].CloseReason != queue.CloseDone || rs[0].QueueID != held.QueueID || rs[0].HeldSummary != nil {
				t.Fatalf("再開のあとの通知 = %+v, 閉じた = %v", rs, g.Cl.Closed)
			}
		})
	}
}

// N1: 動き出して入力待ちに戻ったとき、待つ上限（wait_timeout）は戻った時刻から数え直す。動く前に置いた時刻から数えて、戻った途端に出さない。
// 動き出したあと、そのペインが閉じられたら（置いた通知を出さずに消えないよう）superseded で 1 回だけ出す。
func TestHeldIdleReportResumeRestartsWaitAndStillFlushesWhenClosed(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.Probe.SetJobs(true)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	held := g.Hold(t)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+time.Minute, agent.StateWorking)
	g.Pass(t)
	back := closerig.FinishedAt + time.Hour
	g.SetState(back, agent.StateIdle)
	g.Pass(t)
	if len(g.Sink.IdleReports()) != 0 {
		t.Fatalf("入力待ちに戻った途端に wait_timeout を出した: %+v", g.Sink.IdleReports())
	}
	g.SetState(back+queue.DefaultHoldLimit-time.Second, agent.StateIdle)
	g.Pass(t)
	if len(g.Sink.IdleReports()) != 0 {
		t.Fatalf("戻ってから上限の前に出した: %+v", g.Sink.IdleReports())
	}
	g.SetState(back+queue.DefaultHoldLimit, agent.StateIdle)
	g.Pass(t)
	g.WantHeldReport(t, held, queue.CloseWaitTimeout)

	// 別の依頼で、動き出したあとに閉じられた場合。
	h := closerig.NewCloseRig(t)
	h.Finish(t)
	h.SetState(closerig.FinishedAt, agent.StateIdle)
	held = h.Hold(t)
	h.Pass(t)
	h.SetState(closerig.FinishedAt+time.Second, agent.StateWorking)
	h.Pass(t)
	h.SetState(closerig.FinishedAt+time.Minute, agent.StateShell)
	h.Pass(t)
	h.WantHeldReport(t, held, queue.CloseSuperseded)
}

// N1: 動き出した印・置いた通知は再起動をまたいで残る。出し直さず（二重に出さず）、消えもしない。
func TestHeldIdleReportResumeSurvivesRestart(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	held := g.Hold(t)
	g.SetState(closerig.FinishedAt+time.Second, agent.StateWorking)
	g.Targets(g.Reg.Get())
	g.Reopen(t)
	g.Closer = g.NewCloser(nil)
	g.SetState(closerig.FinishedAt+time.Hour, agent.StateWorking)
	g.Pass(t)
	if len(g.Sink.IdleReports()) != 0 || len(g.Targets(g.Reg.Get())) != 1 {
		t.Fatalf("再起動のあと、動いている間に通知した・対象から外した: %+v", g.Sink.IdleReports())
	}
	g.SetState(closerig.FinishedAt+time.Hour+time.Second, agent.StateShell)
	g.Reopen(t)
	g.Closer = g.NewCloser(nil)
	g.Pass(t)
	g.WantHeldReport(t, held, queue.CloseSuperseded)
}

// N2: wait_timeout の通知を出したあと、再起動しても対象に残り、閉じてよくなれば閉じて、続きの通知（closed: true）を出す。
func TestWaitTimeoutTargetSurvivesRestartAndCloses(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.Probe.SetJobs(true)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	held := g.Hold(t)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit, agent.StateIdle)
	g.Pass(t)
	g.WantHeldReport(t, held, queue.CloseWaitTimeout)
	g.Reopen(t)
	g.Closer = g.NewCloser(nil)
	g.Probe.SetJobs(false)
	g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit+time.Hour, agent.StateIdle)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit+time.Hour+queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	rs := g.Sink.IdleReports()
	if g.Cl.Count() != 1 || len(rs) != 2 || !rs[1].Closed || rs[1].CloseReason != queue.CloseDone || !rs[1].AfterTimeout || rs[1].QueueID != held.QueueID {
		t.Fatalf("再起動のあと閉じなかった・続きの通知が違う: %v / %+v", g.Cl.Closed, rs)
	}
}
