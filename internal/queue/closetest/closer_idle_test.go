package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// idle の経過は 5 分ちょうどで満たす（4 分 59 秒では満たさない）。起点は idle を最初に見たスナップショット。
func TestAutoCloseIdleBoundary(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	for _, d := range []time.Duration{time.Second, time.Minute, queue.IdleWindow - time.Second, queue.IdleWindow - time.Nanosecond} {
		g.setState(finishedAt+d, agent.StateIdle)
		g.pass(t)
		if g.cl.count() != 0 {
			t.Fatalf("idle %s で閉じた", d)
		}
	}
	g.setState(finishedAt+queue.IdleWindow, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatalf("idle 5 分ちょうどで閉じない")
	}
}

// idle に戻ったあとで作業中（working・asking・stalled）になったペインは、対象から外す（新しく始めた作業を、前の依頼の完了とみなして閉じない）。
// 作業が終わって idle に戻っても、前の依頼の対象には戻らず、閉じない。次に dispatch_task が受理した依頼が新しい対象になる。
func TestAutoCloseTargetDroppedWhenPaneBusyAgain(t *testing.T) {
	for _, busy := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(busy), func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.setState(finishedAt, agent.StateIdle)
			g.pass(t)
			g.setState(finishedAt+4*time.Minute, agent.StateIdle)
			g.pass(t)
			if len(g.Targets(g.Reg.get())) != 1 {
				t.Fatal("idle に戻ったのに対象になっていない")
			}
			g.setState(finishedAt+4*time.Minute+time.Second, busy) // 続きの作業を始めた
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("%s になったのに対象に残っている: %+v", busy, got)
			}
			g.pass(t)
			g.reopen(t) // 外れたことは queue.json にも書かれている
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("再起動のあとに対象が戻った: %+v", got)
			}
			// 作業が終わって idle に戻り、4 条件が揃って見えても、前の依頼は閉じない。
			g.setState(finishedAt+10*time.Minute, agent.StateIdle)
			g.pass(t)
			g.setState(finishedAt+10*time.Minute+queue.IdleWindow, agent.StateIdle)
			g.pass(t)
			if g.cl.count() != 0 || len(g.Targets(g.Reg.get())) != 0 {
				t.Fatal("作業中になって外れた対象を閉じた・対象に戻した")
			}
		})
	}
}

// 作業中になって外れたあと、dispatch_task が受理した依頼は新しい対象になり、その完了で閉じる。
func TestAutoCloseNewAcceptanceAfterBusyBecomesTarget(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+time.Minute, agent.StateWorking)
	if len(g.Targets(g.Reg.get())) != 0 {
		t.Fatal("working で外れていない")
	}
	g.setState(finishedAt+2*time.Minute, agent.StateIdle)
	g.entry = entry("issue-sweep", 173)
	g.accept(t) // idle の T1 に次の依頼が流れて受理される
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	got := g.Targets(g.Reg.get())
	if len(got) != 1 || !got[0].AcceptedAt.Equal(g.accepted) {
		t.Fatalf("新しい受理が対象になっていない: %+v", got)
	}
	g.setState(finishedAt+queue.IdleWindow, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatal("新しい依頼の完了で閉じない")
	}
}

// unknown（判定できない）では対象を外さない。idle の数え直しだけになる。
func TestAutoCloseUnknownKeepsTarget(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+time.Minute, agent.StateUnknown)
	if len(g.Targets(g.Reg.get())) != 1 {
		t.Fatal("unknown で対象を外した")
	}
}

// サーバーを起動し直したら、idle の経過は最初に見たところから数え直す（実際には何分も idle でも、足りない側に倒す）。
// 自動クローズの対象は queue.json に残るので、起動し直しても閉じ忘れない。
func TestAutoCloseRestartCountsIdleAgain(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t) // 対象に移り、queue.json に書かれる
	g.setState(finishedAt+10*time.Minute, agent.StateIdle)

	g.reopen(t)
	g.closer = queue.NewCloser(queue.CloserOptions{
		Scheduler: g.Scheduler, Panes: g.Reg, Adapters: map[string]agent.Adapter{"omp": g.probe}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
	})
	g.pass(t) // 起動後の最初の idle
	if g.cl.count() != 0 {
		t.Fatal("起動し直した直後に、起動前の idle を数えて閉じた")
	}
	g.setState(finishedAt+10*time.Minute+queue.IdleWindow-time.Second, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("起動後 5 分に足りないのに閉じた")
	}
	g.setState(finishedAt+10*time.Minute+queue.IdleWindow, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatal("起動後 5 分たったのに閉じない")
	}
}

// idle に戻った受理済みのペインは、対象に移って queue.json に残り（再起動しても閉じ忘れない）、重複キーは外れる。
func TestAutoCloseTargetIsPersisted(t *testing.T) {
	g := newCloseRig(t)
	g.setState(finishedAt, agent.StateIdle)
	got := g.Targets(g.Reg.get())
	if len(got) != 1 || got[0].Pane != "%1" || got[0].QueueID == "" || got[0].ServerStart != "srv-1" || got[0].AgentPID != closePID || !got[0].AcceptedAt.Equal(g.accepted) {
		t.Fatalf("targets = %+v", got)
	}
	g.reopen(t)
	if again := g.Targets(g.Reg.get()); len(again) != 1 || again[0].QueueID != got[0].QueueID {
		t.Fatalf("再起動のあと: %+v", again)
	}
}

// 受理したペインが shell に戻った（エージェントが終わった）・ペインが消えたときは、閉じるものが無いので対象にならない。
func TestAutoCloseTargetsOnlyIdlePanes(t *testing.T) {
	for name, set := range map[string]func(g *closeRig){
		"shell": func(g *closeRig) { g.setState(finishedAt, agent.StateShell) },
		"消えた": func(g *closeRig) {
			g.Clk.Advance(finishedAt - g.elapsed)
			g.Reg.editSnap(func(s *pane.Snapshot) {
				s.At = g.Clk.Now()
				s.Panes = s.Panes[1:] // T1 を除く
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			set(g)
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("targets = %+v", got)
			}
			g.setState(finishedAt+time.Hour, agent.StateIdle) // あとで idle のエージェントが現れても、前の依頼のものではない
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("targets = %+v", got)
			}
		})
	}
}

// dispatch_task が受理していないペイン（手で dispatch した・ユーザーが開いている）は、4 条件が揃って見えても閉じない。
func TestAutoCloseIgnoresPanesNotAcceptedByQueue(t *testing.T) {
	r := newRig(t, map[string]agent.State{closePane: agent.StateIdle})
	r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	r.Reg.edit(closePane, func(p *pane.PaneState) { p.AgentPID = closePID })
	g := &closeRig{rig: r, dir: t.TempDir(), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{}}
	g.cl = &fakeClose{rig: r}
	g.probe.AddWork(closePID, t0.Add(-time.Hour))
	g.probe.SetOutcome(closePID, t0.Add(-time.Hour), agent.OutcomeDone)
	g.arch = &fakeArchiver{inner: queue.FileArchiver{ReportDir: g.dir}}
	g.closer = queue.NewCloser(queue.CloserOptions{
		Scheduler: r.Scheduler, Panes: r.Reg, Adapters: map[string]agent.Adapter{"omp": g.probe}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
	})
	g.writeReport(t, t0)
	for _, at := range []time.Duration{time.Minute, 10 * time.Minute, time.Hour} {
		r.Clk.Advance(at)
		r.Reg.set(r.Clk.Now(), nil)
		g.pass(t)
	}
	if g.cl.count() != 0 || g.arch.callCount() != 0 {
		t.Fatalf("dispatch_task を通っていないペインを閉じた: %v", g.cl.closed)
	}
}

// 同じペインに次の依頼が受理されたら、前の依頼の自動クローズの対象は外れ、新しい依頼の完了まで閉じない（idle の経過も新しい依頼のものだけ）。
func TestAutoCloseTargetIsReplacedByNextAcceptance(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t) // 前の依頼が対象になる
	// idle の T1 に、次の依頼が流れて受理される（idle のペインは空きとして再利用される）。
	g.entry = entry("issue-sweep", 173)
	g.Clk.Advance(time.Minute)
	g.accept(t)
	g.setState(finishedAt+time.Hour, agent.StateIdle) // 新しい依頼の最終報告は更新されていない（前の依頼のものは受理より前）
	g.pass(t)
	g.setState(finishedAt+2*time.Hour, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("新しい依頼の最終報告が更新されていないのに閉じた")
	}
}
