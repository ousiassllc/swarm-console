package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// サーバーが受理していないペイン（利用者が開いている omp など）は、条件が揃って見えても閉じない（Issue #178 J2・#180 仕様 6）。
func TestAutoCloseIgnoresPanesNotAccepted(t *testing.T) {
	r := closerig.NewRig(t, map[string]agent.State{closerig.ClosePane: agent.StateIdle})
	r.Reg.EditSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	r.Reg.Edit(closerig.ClosePane, func(p *pane.PaneState) { p.AgentPID = closerig.ClosePID })
	g := &closerig.CloseRig{Rig: r, Dir: t.TempDir(), Probe: panetest.NewProbeAdapter("omp"), Notes: &closerig.FakeNotes{}}
	g.Cl = &closerig.FakeClose{Rig: r}
	g.Arch = &closerig.FakeArchiver{Inner: archive.FileArchiver{ReportDir: g.Dir}}
	g.Closer = g.NewCloser(nil)
	g.WriteReport(t, closerig.T0)
	for _, at := range []time.Duration{time.Minute, 10 * time.Minute, time.Hour} {
		r.Clk.Advance(at)
		r.Reg.Set(r.Clk.Now(), nil)
		g.Pass(t)
	}
	if g.Cl.Count() != 0 || g.Arch.CallCount() != 0 || len(g.Sink.IdleReports()) != 0 {
		t.Fatalf("受理していないペインを閉じた: %v", g.Cl.Closed)
	}
}

// 同じペインに次の依頼が受理されたら、前の依頼の自動クローズの対象は外れ、新しい依頼の完了まで閉じない（idle の経過も新しい依頼のものだけ）。
func TestAutoCloseTargetIsReplacedByNextAcceptance(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Pass(t) // 前の依頼が対象になる
	g.Entry = closerig.Entry("issue-sweep", 173)
	g.Clk.Advance(time.Second)
	g.Accept(t)
	g.SetState(closerig.FinishedAt+time.Hour, agent.StateIdle) // 新しい依頼の最終報告は書かれていない（前の依頼のものは受理より前）
	g.Pass(t)
	g.SetState(closerig.FinishedAt+2*time.Hour, agent.StateIdle)
	g.Pass(t)
	if g.Cl.Count() != 0 || len(g.Sink.IdleReports()) != 0 {
		t.Fatal("新しい依頼の最終報告が書かれていないのに閉じた・通知した")
	}
}

// Issue #180 仕様 5: dispatch_task の autoclose: false で受理した依頼は、終わっても対象にならず閉じない。
func TestAutoCloseOffKeepsPaneOpen(t *testing.T) {
	r := closerig.NewRig(t, map[string]agent.State{closerig.ClosePane: agent.StateShell})
	r.Reg.EditSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	g := &closerig.CloseRig{Rig: r, Dir: t.TempDir(), Probe: panetest.NewProbeAdapter("omp"), Notes: &closerig.FakeNotes{}}
	g.Cl = &closerig.FakeClose{Rig: r}
	g.Arch = &closerig.FakeArchiver{Inner: archive.FileArchiver{ReportDir: g.Dir}}
	g.Closer = g.NewCloser(nil)
	g.Entry = closerig.Entry("issue-sweep", 172)
	g.Entry.NoAutoClose = true
	g.Accept(t)
	g.Finish(t)
	g.IdleFor(t, queue.IdleConfirm)
	if g.Cl.Count() != 0 || len(g.Targets(g.Reg.Get())) != 0 || len(g.Sink.IdleReports()) != 0 {
		t.Fatalf("autoclose: false なのに閉じた・対象にした: %v", g.Cl.Closed)
	}
}

// Issue #180 仕様 6: 設定（[autoclose]）で外したセッション・ペインは、受理しても対象にならない（ペイン名はコードに書かない）。
func TestAutoCloseExcludedPaneIsNotTarget(t *testing.T) {
	r := closerig.NewRig(t, map[string]agent.State{closerig.ClosePane: agent.StateShell})
	r.Exclude = func(session, local string) bool { return session == "0" && local == closerig.ClosePane }
	r.Reopen(t)
	r.Reg.EditSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	g := &closerig.CloseRig{Rig: r, Dir: t.TempDir(), Probe: panetest.NewProbeAdapter("omp"), Notes: &closerig.FakeNotes{}}
	g.Cl = &closerig.FakeClose{Rig: r}
	g.Arch = &closerig.FakeArchiver{Inner: archive.FileArchiver{ReportDir: g.Dir}}
	g.Closer = g.NewCloser(nil)
	g.Entry = closerig.Entry("issue-sweep", 172)
	g.Accept(t)
	g.Finish(t)
	g.IdleFor(t, queue.IdleConfirm)
	if g.Cl.Count() != 0 || len(g.Targets(g.Reg.Get())) != 0 || len(g.Sink.IdleReports()) != 0 {
		t.Fatalf("外したペインを閉じた・対象にした: %v", g.Cl.Closed)
	}
}

// Issue #180 追加の決定 A: 手で dispatch したペインは、完了しても自動クローズしない（対象は dispatch_task の受理だけ）。
// dispatch_task の受理で対象になっていたペインに手で dispatch したら、その対象も外れる（前の依頼の作業ではなくなった）。
func TestAutoCloseIgnoresManualDispatch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		taskFirst bool
	}{
		{"dispatch だけ", false},
		{"dispatch_task の対象のあとに dispatch", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := closerig.NewRig(t, map[string]agent.State{closerig.ClosePane: agent.StateShell})
			r.Reg.EditSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
			g := &closerig.CloseRig{Rig: r, Dir: t.TempDir(), Probe: panetest.NewProbeAdapter("omp"), Notes: &closerig.FakeNotes{}}
			g.Cl = &closerig.FakeClose{Rig: r}
			g.Arch = &closerig.FakeArchiver{Inner: archive.FileArchiver{ReportDir: g.Dir}}
			g.Closer = g.NewCloser(nil)
			if tc.taskFirst {
				g.Entry = closerig.Entry("issue-sweep", 172)
				g.Accept(t)
				g.SetState(closerig.FinishedAt, agent.StateIdle)
				if len(g.Targets(g.Reg.Get())) != 1 {
					t.Fatal("dispatch_task の受理が対象になっていない")
				}
			}
			// dispatch の送信（ペインは working になる）と受理の記録。
			r.Clk.Advance(time.Minute)
			r.Reg.Set(r.Clk.Now(), map[string]agent.State{closerig.ClosePane: agent.StateWorking})
			r.Reg.Edit(closerig.ClosePane, func(p *pane.PaneState) { p.Agent, p.AgentPID = "omp", closerig.ClosePID })
			p, _ := r.Reg.Get().Find(closerig.ClosePane)
			g.AcceptDispatch(pane.Ref{ID: p.ID, Pos: p.Pos, Local: p.Pos})
			g.Accepted, g.Elapsed = r.Clk.Now(), 0
			g.Finish(t)
			g.IdleFor(t, queue.IdleConfirm)
			if g.Cl.Count() != 0 || len(g.Targets(g.Reg.Get())) != 0 || len(g.Sink.IdleReports()) != 0 {
				t.Fatalf("手で dispatch したペインを閉じた・対象にした: closed=%v reports=%+v", g.Cl.Closed, g.Sink.IdleReports())
			}
		})
	}
}

// pane.idle_report は、自動クローズの対象のペインだけ置いておく（webhook はそのペインの件を作らない）。対象でないペインは置かない。
func TestHoldsIdleReportOnlyForTargets(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	snap := g.Reg.Get()
	t1, _ := snap.Find(closerig.ClosePane)
	t2, _ := snap.Find("T2")
	if !g.HoldsIdleReport(snap, t1, queue.HeldReport{}) {
		t.Fatal("対象の T1 を置いておかない")
	}
	if g.HoldsIdleReport(snap, t2, queue.HeldReport{}) {
		t.Fatal("対象でない T2 を置いておいた")
	}
	other := *t1
	other.AgentPID = closerig.ClosePID + 1 // エージェントを起動し直した（別のペイン）
	if g.HoldsIdleReport(snap, &other, queue.HeldReport{}) {
		t.Fatal("別のエージェントになったペインを置いておいた")
	}
}
