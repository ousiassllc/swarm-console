package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// 入力待ちの 2 回目は 15 秒ちょうどで満たす（14 秒台では満たさない）。起点は idle を最初に見たスナップショット。
func TestAutoCloseIdleBoundary(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t)
	for _, d := range []time.Duration{time.Second, 10 * time.Second, queue.IdleConfirm - time.Second, queue.IdleConfirm - time.Nanosecond} {
		g.SetState(closerig.FinishedAt+d, agent.StateIdle)
		g.Pass(t)
		if g.Cl.Count() != 0 {
			t.Fatalf("idle %s で閉じた", d)
		}
	}
	g.SetState(closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	if g.Cl.Count() != 1 {
		t.Fatalf("idle 15 秒ちょうどで閉じない")
	}
}

// 1 回目と 2 回目のあいだに idle 以外（unknown など）を見たら、続けて見たことにならず、数え直す。
func TestAutoCloseIdleMustBeConsecutive(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+5*time.Second, agent.StateUnknown)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle) // 数え直しの 1 回目
	g.Pass(t)
	if g.Cl.Count() != 0 {
		t.Fatal("間に unknown を挟んだのに閉じた")
	}
	g.SetState(closerig.FinishedAt+2*queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	if g.Cl.Count() != 1 {
		t.Fatal("数え直して 15 秒たったのに閉じない")
	}
}

// idle に戻ったあとで作業中（working・asking・stalled）になったペインは、対象から外す（新しく始めた作業を、前の依頼の完了とみなして閉じない）。
// 作業が終わって idle に戻っても、前の依頼の対象には戻らず、閉じない。次に受理した依頼が新しい対象になる。
func TestAutoCloseTargetDroppedWhenPaneBusyAgain(t *testing.T) {
	for _, busy := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(busy), func(t *testing.T) {
			g := closerig.NewCloseRig(t)
			g.Finish(t)
			g.SetState(closerig.FinishedAt, agent.StateIdle)
			g.Pass(t)
			if len(g.Targets(g.Reg.Get())) != 1 {
				t.Fatal("idle に戻ったのに対象になっていない")
			}
			g.SetState(closerig.FinishedAt+10*time.Second, busy) // 続きの作業を始めた
			if got := g.Targets(g.Reg.Get()); len(got) != 0 {
				t.Fatalf("%s になったのに対象に残っている: %+v", busy, got)
			}
			g.Pass(t)
			g.Reopen(t) // 外れたことは queue.json にも書かれている
			if got := g.Targets(g.Reg.Get()); len(got) != 0 {
				t.Fatalf("再起動のあとに対象が戻った: %+v", got)
			}
			g.SetState(closerig.FinishedAt+10*time.Minute, agent.StateIdle)
			g.Pass(t)
			g.SetState(closerig.FinishedAt+10*time.Minute+queue.IdleConfirm, agent.StateIdle)
			g.Pass(t)
			if g.Cl.Count() != 0 || len(g.Targets(g.Reg.Get())) != 0 || len(g.Sink.IdleReports()) != 0 {
				t.Fatal("作業中になって外れた対象を閉じた・対象に戻した・通知した")
			}
		})
	}
}

// 作業中になって外れたあと、受理した依頼は新しい対象になり、その完了で閉じる。
func TestAutoCloseNewAcceptanceAfterBusyBecomesTarget(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+time.Second, agent.StateWorking)
	if len(g.Targets(g.Reg.Get())) != 0 {
		t.Fatal("working で外れていない")
	}
	g.SetState(closerig.FinishedAt+2*time.Minute, agent.StateIdle)
	g.Entry = closerig.Entry("issue-sweep", 173)
	g.Accept(t) // idle の T1 に次の依頼が流れて受理される
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t)
	got := g.Targets(g.Reg.Get())
	if len(got) != 1 || !got[0].AcceptedAt.Equal(g.Accepted) {
		t.Fatalf("新しい受理が対象になっていない: %+v", got)
	}
	g.SetState(closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	if g.Cl.Count() != 1 {
		t.Fatal("新しい依頼の完了で閉じない")
	}
}

// unknown（判定できない）では対象を外さない。idle の数え直しだけになる。
func TestAutoCloseUnknownKeepsTarget(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+time.Second, agent.StateUnknown)
	if len(g.Targets(g.Reg.Get())) != 1 {
		t.Fatal("unknown で対象を外した")
	}
}

// サーバーを起動し直したら、idle は最初に見たところから数え直す（足りない側に倒す）。
// 自動クローズの対象は queue.json に残るので、起動し直しても閉じ忘れない。
func TestAutoCloseRestartCountsIdleAgain(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t) // 対象に移り、queue.json に書かれる
	g.SetState(closerig.FinishedAt+10*time.Minute, agent.StateIdle)

	g.Reopen(t)
	g.Closer = g.NewCloser(nil)
	g.Pass(t) // 起動後の最初の idle
	if g.Cl.Count() != 0 {
		t.Fatal("起動し直した直後に、起動前の idle を数えて閉じた")
	}
	g.SetState(closerig.FinishedAt+10*time.Minute+queue.IdleConfirm-time.Second, agent.StateIdle)
	g.Pass(t)
	if g.Cl.Count() != 0 {
		t.Fatal("起動後 15 秒に足りないのに閉じた")
	}
	g.SetState(closerig.FinishedAt+10*time.Minute+queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	if g.Cl.Count() != 1 {
		t.Fatal("起動後 15 秒たったのに閉じない")
	}
}

// idle に戻った受理済みのペインは、対象に移って queue.json に残り（再起動しても閉じ忘れない）、重複キーは外れる。
func TestAutoCloseTargetIsPersisted(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	got := g.Targets(g.Reg.Get())
	if len(got) != 1 || got[0].Pane != "%1" || got[0].QueueID == "" || got[0].ServerStart != "srv-1" || got[0].AgentPID != closerig.ClosePID || !got[0].AcceptedAt.Equal(g.Accepted) {
		t.Fatalf("targets = %+v", got)
	}
	g.Reopen(t)
	if again := g.Targets(g.Reg.Get()); len(again) != 1 || again[0].QueueID != got[0].QueueID {
		t.Fatalf("再起動のあと: %+v", again)
	}
}

// 受理したペインが shell に戻った（エージェントが終わった）・ペインが消えたときは、閉じるものが無いので対象にならない。
func TestAutoCloseTargetsOnlyIdlePanes(t *testing.T) {
	for name, set := range map[string]func(g *closerig.CloseRig){
		"shell": func(g *closerig.CloseRig) { g.SetState(closerig.FinishedAt, agent.StateShell) },
		"消えた": func(g *closerig.CloseRig) {
			g.Clk.Advance(closerig.FinishedAt - g.Elapsed)
			g.Reg.EditSnap(func(s *pane.Snapshot) {
				s.At = g.Clk.Now()
				s.Panes = s.Panes[1:] // T1 を除く
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := closerig.NewCloseRig(t)
			g.Finish(t)
			set(g)
			if got := g.Targets(g.Reg.Get()); len(got) != 0 {
				t.Fatalf("targets = %+v", got)
			}
			g.SetState(closerig.FinishedAt+time.Hour, agent.StateIdle) // あとで idle のエージェントが現れても、前の依頼のものではない
			if got := g.Targets(g.Reg.Get()); len(got) != 0 {
				t.Fatalf("targets = %+v", got)
			}
		})
	}
}
