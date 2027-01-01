package closetest

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// 手の dispatch が何も送らずに断られたら（予約して解いただけ）、終わった作業の通知は done のまま 1 回届き、ペインも閉じる（Issue #261）。
func TestRejectedManualDispatchKeepsDoneReport(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Hold(t)
	g.Pass(t)
	p, _ := g.Reg.Get().Find(closerig.ClosePane)
	release, err := g.Guard(context.Background(), pane.Ref{ID: p.ID, Pos: p.Pos, Local: p.Pos})
	if err != nil {
		t.Fatal(err)
	}
	g.Pass(t)
	release()
	g.SetState(closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	rs := g.Sink.IdleReports()
	if g.Cl.Count() != 1 || len(rs) != 1 || !rs[0].Closed || rs[0].CloseReason != queue.CloseDone {
		t.Fatalf("閉じた = %v / 通知 = %+v", g.Cl.Closed, rs)
	}
}

// 前の作業の置いた通知は、次の依頼の queue.started より前に出る（すぐ流れたときも、順番待ちから流れたときも）。
func TestHeldReportPrecedesNextStarted(t *testing.T) {
	for _, queued := range []bool{false, true} {
		g := closerig.NewCloseRig(t)
		next := closerig.Entry("issue-sweep", 173)
		if queued {
			g.SetState(closerig.FinishedAt/2, agent.StateWorking)
			if sub := closerig.MustSubmit(t, g.Rig, next, true); sub.Claim != nil {
				t.Fatalf("空きが無いのに流れた: %+v", sub.Claim)
			}
		}
		g.Finish(t)
		g.SetState(closerig.FinishedAt, agent.StateIdle)
		g.Hold(t)
		before := len(g.Sink.Order())
		if queued {
			if c, err := g.ClaimNext(context.Background()); err != nil || c == nil {
				t.Fatalf("ClaimNext = %v, %v", c, err)
			}
		} else if sub := closerig.MustSubmit(t, g.Rig, next, true); sub.Claim == nil {
			t.Fatal("idle の T1 に流れない")
		}
		got := g.Sink.Order()[before:]
		if len(got) != 2 || got[0] != "idle_report" || got[1] != "started" {
			t.Fatalf("queued=%v: 通知の順 = %v", queued, got)
		}
	}
}
