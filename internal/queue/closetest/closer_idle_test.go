package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
)

// 入力待ちの 2 回目は 15 秒ちょうどで満たす（14 秒台では満たさない）。起点は idle を最初に見たスナップショット。
func TestAutoCloseIdleBoundary(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	for _, d := range []time.Duration{time.Second, 10 * time.Second, queue.IdleConfirm - time.Second, queue.IdleConfirm - time.Nanosecond} {
		g.setState(finishedAt+d, agent.StateIdle)
		g.pass(t)
		if g.cl.count() != 0 {
			t.Fatalf("idle %s で閉じた", d)
		}
	}
	g.setState(finishedAt+queue.IdleConfirm, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatalf("idle 15 秒ちょうどで閉じない")
	}
}

// 1 回目と 2 回目のあいだに idle 以外（unknown など）を見たら、続けて見たことにならず、数え直す。
func TestAutoCloseIdleMustBeConsecutive(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+5*time.Second, agent.StateUnknown)
	g.pass(t)
	g.setState(finishedAt+queue.IdleConfirm, agent.StateIdle) // 数え直しの 1 回目
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("間に unknown を挟んだのに閉じた")
	}
	g.setState(finishedAt+2*queue.IdleConfirm, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatal("数え直して 15 秒たったのに閉じない")
	}
}

// idle に戻ったあとで作業中（working・asking・stalled）になったペインは、対象から外す（新しく始めた作業を、前の依頼の完了とみなして閉じない）。
// 作業が終わって idle に戻っても、前の依頼の対象には戻らず、閉じない。次に受理した依頼が新しい対象になる。
func TestAutoCloseTargetDroppedWhenPaneBusyAgain(t *testing.T) {
	for _, busy := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(busy), func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.setState(finishedAt, agent.StateIdle)
			g.pass(t)
			if len(g.Targets(g.Reg.get())) != 1 {
				t.Fatal("idle に戻ったのに対象になっていない")
			}
			g.setState(finishedAt+10*time.Second, busy) // 続きの作業を始めた
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("%s になったのに対象に残っている: %+v", busy, got)
			}
			g.pass(t)
			g.reopen(t) // 外れたことは queue.json にも書かれている
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("再起動のあとに対象が戻った: %+v", got)
			}
			g.setState(finishedAt+10*time.Minute, agent.StateIdle)
			g.pass(t)
			g.setState(finishedAt+10*time.Minute+queue.IdleConfirm, agent.StateIdle)
			g.pass(t)
			if g.cl.count() != 0 || len(g.Targets(g.Reg.get())) != 0 || len(g.Sink.idleReports()) != 0 {
				t.Fatal("作業中になって外れた対象を閉じた・対象に戻した・通知した")
			}
		})
	}
}

// 作業中になって外れたあと、受理した依頼は新しい対象になり、その完了で閉じる。
func TestAutoCloseNewAcceptanceAfterBusyBecomesTarget(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+time.Second, agent.StateWorking)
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
	g.setState(finishedAt+queue.IdleConfirm, agent.StateIdle)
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
	g.setState(finishedAt+time.Second, agent.StateUnknown)
	if len(g.Targets(g.Reg.get())) != 1 {
		t.Fatal("unknown で対象を外した")
	}
}

// サーバーを起動し直したら、idle は最初に見たところから数え直す（足りない側に倒す）。
// 自動クローズの対象は queue.json に残るので、起動し直しても閉じ忘れない。
func TestAutoCloseRestartCountsIdleAgain(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t) // 対象に移り、queue.json に書かれる
	g.setState(finishedAt+10*time.Minute, agent.StateIdle)

	g.reopen(t)
	g.closer = g.newCloser(nil)
	g.pass(t) // 起動後の最初の idle
	if g.cl.count() != 0 {
		t.Fatal("起動し直した直後に、起動前の idle を数えて閉じた")
	}
	g.setState(finishedAt+10*time.Minute+queue.IdleConfirm-time.Second, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("起動後 15 秒に足りないのに閉じた")
	}
	g.setState(finishedAt+10*time.Minute+queue.IdleConfirm, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatal("起動後 15 秒たったのに閉じない")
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

// サーバーが受理していないペイン（利用者が開いている omp など）は、条件が揃って見えても閉じない（Issue #178 J2・#180 仕様 6）。
func TestAutoCloseIgnoresPanesNotAccepted(t *testing.T) {
	r := newRig(t, map[string]agent.State{closePane: agent.StateIdle})
	r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	r.Reg.edit(closePane, func(p *pane.PaneState) { p.AgentPID = closePID })
	g := &closeRig{rig: r, dir: t.TempDir(), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{}}
	g.cl = &fakeClose{rig: r}
	g.arch = &fakeArchiver{inner: archive.FileArchiver{ReportDir: g.dir}}
	g.closer = g.newCloser(nil)
	g.writeReport(t, t0)
	for _, at := range []time.Duration{time.Minute, 10 * time.Minute, time.Hour} {
		r.Clk.Advance(at)
		r.Reg.set(r.Clk.Now(), nil)
		g.pass(t)
	}
	if g.cl.count() != 0 || g.arch.callCount() != 0 || len(g.Sink.idleReports()) != 0 {
		t.Fatalf("受理していないペインを閉じた: %v", g.cl.closed)
	}
}

// 同じペインに次の依頼が受理されたら、前の依頼の自動クローズの対象は外れ、新しい依頼の完了まで閉じない（idle の経過も新しい依頼のものだけ）。
func TestAutoCloseTargetIsReplacedByNextAcceptance(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t) // 前の依頼が対象になる
	g.entry = entry("issue-sweep", 173)
	g.Clk.Advance(time.Second)
	g.accept(t)
	g.setState(finishedAt+time.Hour, agent.StateIdle) // 新しい依頼の最終報告は書かれていない（前の依頼のものは受理より前）
	g.pass(t)
	g.setState(finishedAt+2*time.Hour, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 0 || len(g.Sink.idleReports()) != 0 {
		t.Fatal("新しい依頼の最終報告が書かれていないのに閉じた・通知した")
	}
}

// Issue #180 仕様 5: dispatch_task の autoclose: false で受理した依頼は、終わっても対象にならず閉じない。
func TestAutoCloseOffKeepsPaneOpen(t *testing.T) {
	r := newRig(t, map[string]agent.State{closePane: agent.StateShell})
	r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	g := &closeRig{rig: r, dir: t.TempDir(), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{}}
	g.cl = &fakeClose{rig: r}
	g.arch = &fakeArchiver{inner: archive.FileArchiver{ReportDir: g.dir}}
	g.closer = g.newCloser(nil)
	g.entry = entry("issue-sweep", 172)
	g.entry.NoAutoClose = true
	g.accept(t)
	g.finish(t)
	g.idleFor(t, queue.IdleConfirm)
	if g.cl.count() != 0 || len(g.Targets(g.Reg.get())) != 0 || len(g.Sink.idleReports()) != 0 {
		t.Fatalf("autoclose: false なのに閉じた・対象にした: %v", g.cl.closed)
	}
}

// Issue #180 仕様 6: 設定（[autoclose]）で外したセッション・ペインは、受理しても対象にならない（ペイン名はコードに書かない）。
func TestAutoCloseExcludedPaneIsNotTarget(t *testing.T) {
	r := newRig(t, map[string]agent.State{closePane: agent.StateShell})
	r.Exclude = func(session, local string) bool { return session == "0" && local == closePane }
	r.reopen(t)
	r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	g := &closeRig{rig: r, dir: t.TempDir(), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{}}
	g.cl = &fakeClose{rig: r}
	g.arch = &fakeArchiver{inner: archive.FileArchiver{ReportDir: g.dir}}
	g.closer = g.newCloser(nil)
	g.entry = entry("issue-sweep", 172)
	g.accept(t)
	g.finish(t)
	g.idleFor(t, queue.IdleConfirm)
	if g.cl.count() != 0 || len(g.Targets(g.Reg.get())) != 0 || len(g.Sink.idleReports()) != 0 {
		t.Fatalf("外したペインを閉じた・対象にした: %v", g.cl.closed)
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
			r := newRig(t, map[string]agent.State{closePane: agent.StateShell})
			r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
			g := &closeRig{rig: r, dir: t.TempDir(), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{}}
			g.cl = &fakeClose{rig: r}
			g.arch = &fakeArchiver{inner: archive.FileArchiver{ReportDir: g.dir}}
			g.closer = g.newCloser(nil)
			if tc.taskFirst {
				g.entry = entry("issue-sweep", 172)
				g.accept(t)
				g.setState(finishedAt, agent.StateIdle)
				if len(g.Targets(g.Reg.get())) != 1 {
					t.Fatal("dispatch_task の受理が対象になっていない")
				}
			}
			// dispatch の送信（ペインは working になる）と受理の記録。
			r.Clk.Advance(time.Minute)
			r.Reg.set(r.Clk.Now(), map[string]agent.State{closePane: agent.StateWorking})
			r.Reg.edit(closePane, func(p *pane.PaneState) { p.Agent, p.AgentPID = "omp", closePID })
			p, _ := r.Reg.get().Find(closePane)
			g.AcceptDispatch(pane.Ref{ID: p.ID, Pos: p.Pos, Local: p.Pos})
			g.accepted, g.elapsed = r.Clk.Now(), 0
			g.finish(t)
			g.idleFor(t, queue.IdleConfirm)
			if g.cl.count() != 0 || len(g.Targets(g.Reg.get())) != 0 || len(g.Sink.idleReports()) != 0 {
				t.Fatalf("手で dispatch したペインを閉じた・対象にした: closed=%v reports=%+v", g.cl.closed, g.Sink.idleReports())
			}
		})
	}
}

// pane.idle_report は、自動クローズの対象のペインだけ置いておく（webhook はそのペインの件を作らない）。対象でないペインは置かない。
func TestHoldsIdleReportOnlyForTargets(t *testing.T) {
	g := newCloseRig(t)
	g.setState(finishedAt, agent.StateIdle)
	snap := g.Reg.get()
	t1, _ := snap.Find(closePane)
	t2, _ := snap.Find("T2")
	if !g.HoldsIdleReport(snap, t1, queue.HeldReport{}) {
		t.Fatal("対象の T1 を置いておかない")
	}
	if g.HoldsIdleReport(snap, t2, queue.HeldReport{}) {
		t.Fatal("対象でない T2 を置いておいた")
	}
	other := *t1
	other.AgentPID = closePID + 1 // エージェントを起動し直した（別のペイン）
	if g.HoldsIdleReport(snap, &other, queue.HeldReport{}) {
		t.Fatal("別のエージェントになったペインを置いておいた")
	}
}
