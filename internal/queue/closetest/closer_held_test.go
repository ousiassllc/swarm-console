package closetest

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autoclose"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
)

// hold は webhook が T1 の pane.idle_report を置く（いまのスナップショットで HoldsIdleReport を呼ぶ）。置けなければ失敗。返すのは置いたときの対象（queue_id を比べるため）。
func (g *closeRig) hold(t *testing.T) queue.Target {
	t.Helper()
	snap := g.Reg.get()
	p, _ := snap.Find(closePane)
	h := queue.HeldReport{IdleSince: snap.At, ReportPath: g.reportPath(), Summary: reportsummary.FromBytes([]byte(doneReport))}
	if !g.HoldsIdleReport(snap, p, h) {
		t.Fatal("対象の T1 の通知を置けません")
	}
	ts := g.Targets(snap)
	if len(ts) != 1 {
		t.Fatalf("対象 = %+v", ts)
	}
	return ts[0]
}

// wantHeldReport は置いていた通知が、閉じずに reason で 1 回だけ出たことを確かめる。wait_timeout は中身が置いたときのまま。superseded は状態を superseded にして完了と読めないようにし、置いたときの要点は HeldSummary に分ける。
func (g *closeRig) wantHeldReport(t *testing.T, held queue.Target, reason string) {
	t.Helper()
	rs := g.Sink.idleReports()
	if len(rs) != 1 {
		t.Fatalf("通知 = %d 件, want 1: %+v", len(rs), rs)
	}
	r := rs[0]
	if r.Closed || r.CloseReason != reason || r.QueueID != held.QueueID || !r.AcceptedAt.Equal(held.AcceptedAt) {
		t.Errorf("closed = %v, reason = %q, queue_id = %q (want %q)", r.Closed, r.CloseReason, r.QueueID, held.QueueID)
	}
	held0 := reportsummary.FromBytes([]byte(doneReport))
	wantSummary, wantHeld := held0, (*reportsummary.Summary)(nil)
	if reason == queue.CloseSuperseded {
		wantSummary, wantHeld = reportsummary.Summary{OK: true, Status: "superseded"}, &held0
	}
	if r.Summary != wantSummary || r.ReportPath != g.reportPath() || !r.IdleSince.Equal(g.accepted.Add(finishedAt)) {
		t.Errorf("summary = %+v, report_path = %q, idle = %v", r.Summary, r.ReportPath, r.IdleSince)
	}
	if (r.HeldSummary == nil) != (wantHeld == nil) || (wantHeld != nil && *r.HeldSummary != *wantHeld) {
		t.Errorf("held_summary = %+v, want %+v", r.HeldSummary, wantHeld)
	}
	if r.Session != "0" || r.Pane != closePane || r.PaneLocal != closePane || r.PaneID != "%1" || r.Repo != "o/r" || r.Skill != "issue-sweep" || r.Title != "t" {
		t.Errorf("report = %+v", r)
	}
	if g.cl.count() != 0 || g.arch.callCount() != 0 {
		t.Errorf("閉じた = %v / 控え = %d", g.cl.closed, g.arch.callCount())
	}
}

// 指摘 1: webhook が通知を置いたあと、自動クローズが決める前に対象から外れても（順番待ちの次の依頼・作業中になった・手の dispatch）、置いていた通知を closed: false・superseded で 1 回だけ出す（出ないまま消えない）。ペインが動き出しただけ（再開）では外れない（別のテスト）。
func TestHeldIdleReportIsSentWhenSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(t *testing.T, g *closeRig, held queue.Target)
	}{
		{"順番待ちの次の依頼が同じペインに流れた", func(t *testing.T, g *closeRig, held queue.Target) {
			sub := mustSubmit(t, g.rig, entry("issue-sweep", 173), true)
			if sub.Claim == nil || sub.Claim.Ref.Pos != closePane {
				t.Fatalf("次の依頼が idle の T1 に流れない: %+v", sub.Claim)
			}
			snd := newSender(g.rig)
			send := func(ctx context.Context, c queue.Claim) (bool, error) {
				g.wantHeldReport(t, held, queue.CloseSuperseded) // Issue #261: 指示文を送る時点で、もう出ている
				return snd.send(ctx, c)
			}
			if ok, err := g.Run(context.Background(), *sub.Claim, send, nil); err != nil || !ok {
				t.Fatalf("Run = %v, %v", ok, err)
			}
		}},
		{"ペインが閉じられた", func(_ *testing.T, g *closeRig, _ queue.Target) { g.setState(finishedAt+time.Second, agent.StateShell) }},
		{"別のエージェントになった", func(_ *testing.T, g *closeRig, _ queue.Target) {
			g.Reg.edit(closePane, func(p *pane.PaneState) { p.AgentPID = closePID + 1 })
			g.setState(finishedAt+time.Second, agent.StateWorking)
		}},
		{"手で dispatch した", func(t *testing.T, g *closeRig, held queue.Target) {
			p, _ := g.Reg.get().Find(closePane)
			ref := pane.Ref{ID: p.ID, Pos: p.Pos, Local: p.Pos}
			release, err := g.Guard(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			g.wantHeldReport(t, held, queue.CloseSuperseded) // 予約した時点（送る前）に出ている
			g.AcceptDispatch(ref)
			release()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.setState(finishedAt, agent.StateIdle)
			held := g.hold(t)
			g.pass(t)
			tc.drop(t, g, held)
			g.pass(t)
			g.wantHeldReport(t, held, queue.CloseSuperseded)
			g.Clk.Advance(time.Hour)
			g.Reg.set(g.Clk.Now(), nil)
			g.pass(t)
			if n := len(g.Sink.idleReports()); n != 1 {
				t.Fatalf("通知が増えた: %d", n)
			}
		})
	}
}

// 指摘 1: 通知を置いてから HoldLimit たっても決まらない（ジョブ行が残る・idle が続かない）ときは、閉じずに対象から外し、置いていた通知を wait_timeout で出す（HoldLimit に届かない間は出さない）。対象からは外さず、閉じてよくなったら閉じて、その通知（closed: true）を続けて出す。
func TestHeldIdleReportIsSentAfterHoldLimit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state agent.State
		jobs  bool
	}{
		{"ジョブ行が残る", agent.StateIdle, true},
		{"状態が分からないまま", agent.StateUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.probe.SetJobs(tc.jobs)
			g.setState(finishedAt, agent.StateIdle)
			held := g.hold(t)
			g.pass(t)
			for _, at := range []time.Duration{queue.IdleConfirm, time.Minute, queue.DefaultHoldLimit - time.Second} {
				g.setState(finishedAt+at, tc.state)
				g.pass(t)
			}
			if len(g.Sink.idleReports()) != 0 || len(g.Targets(g.Reg.get())) != 1 {
				t.Fatalf("HoldLimit の前に通知した・対象から外した: %+v", g.Sink.idleReports())
			}
			g.setState(finishedAt+queue.DefaultHoldLimit, tc.state)
			g.pass(t)
			g.wantHeldReport(t, held, queue.CloseWaitTimeout)
			if len(g.Targets(g.Reg.get())) != 1 {
				t.Fatal("wait_timeout で対象から外れた（閉じてよくなっても閉じられない）")
			}
			g.pass(t) // 出した待ちは消え、もう一度出さない
			if len(g.Sink.idleReports()) != 1 {
				t.Fatalf("wait_timeout の通知が重なった: %d", len(g.Sink.idleReports()))
			}
			g.probe.SetJobs(false)
			g.setState(finishedAt+queue.DefaultHoldLimit+time.Hour, agent.StateIdle)
			g.pass(t)
			g.setState(finishedAt+queue.DefaultHoldLimit+time.Hour+queue.IdleConfirm, agent.StateIdle)
			g.pass(t)
			rs := g.Sink.idleReports()
			if g.cl.count() != 1 || len(rs) != 2 || !rs[1].Closed || rs[1].CloseReason != queue.CloseDone || !rs[1].AfterTimeout || rs[0].AfterTimeout {
				t.Fatalf("wait_timeout のあとに閉じなかった・通知が続かない: %v / %+v", g.cl.closed, rs)
			}
			if len(g.Targets(g.Reg.get())) != 0 {
				t.Fatal("閉じたあとも対象に残っている")
			}
		})
	}
}

// Targets の写しを取ったあと、決める前に別の観測（webhook の snapshotFan など）が保留の上限を過ぎて TimedOut にしても、決めた通知は今の TimedOut で出す（写しの false のままだと、wait_timeout と同じ event_id で AfterTimeout=false の通知が出る）。
func TestSettleReportUsesCurrentTimedOut(t *testing.T) {
	g := newCloseRig(t)
	armed := false
	g.closer = g.newCloser(func(o *autoclose.CloserOptions) {
		o.ReadReport = func(path string, limit int) ([]byte, time.Time, bool, error) {
			if armed {
				armed = false
				// Pass が Targets の写し（TimedOut=false）を取ったあと、判定の最中に別の観測が上限を過ぎさせる。
				g.setState(finishedAt+queue.DefaultHoldLimit, agent.StateIdle)
				g.Targets(g.Reg.get())
			}
			return pane.ReadReportHead(path, limit)
		}
	})
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.hold(t)
	g.pass(t)
	g.setState(finishedAt+queue.IdleConfirm, agent.StateIdle)
	armed = true
	g.pass(t)
	var closed []queue.Report
	for _, r := range g.Sink.idleReports() {
		if r.Closed {
			closed = append(closed, r)
		}
	}
	if len(closed) != 1 || closed[0].CloseReason != queue.CloseDone || !closed[0].AfterTimeout {
		t.Fatalf("閉じた通知 = %+v（wait_timeout のあとなので AfterTimeout: true のはず）", closed)
	}
}

// 置いた通知と、外れて出す待ちは queue.json に残る。再起動をまたいでも出ないまま消えない。
func TestHeldIdleReportSurvivesRestart(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	held := g.hold(t)
	g.reopen(t) // 置いたことが残っている
	g.setState(finishedAt+time.Second, agent.StateShell)
	if len(g.Targets(g.Reg.get())) != 0 {
		t.Fatal("ペインが閉じられたのに対象に残っている")
	}
	g.reopen(t) // 出す待ちが残っている
	g.closer = g.newCloser(nil)
	g.pass(t)
	g.wantHeldReport(t, held, queue.CloseSuperseded)
}

// 置いたあとに自動クローズが決めたら、その通知（closed: true）だけを出し、閉じたあと（shell）に superseded を重ねて出さない。
// 閉じている最中に別の経路（順番待ちのランナーなど）がスナップショットを取り込んでも、対象は外れない（決めて通知するのは自動クローズ）。
func TestHeldIdleReportSettledOnce(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.hold(t)
	g.pass(t)
	g.cl.hook = func(pane.Ref) {
		g.Reg.set(g.Clk.Now(), map[string]agent.State{closePane: agent.StateShell})
		g.Targets(g.Reg.get())
	}
	g.setState(finishedAt+queue.IdleConfirm, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+time.Hour, agent.StateShell)
	g.pass(t)
	rs := g.Sink.idleReports()
	if g.cl.count() != 1 || len(rs) != 1 || !rs[0].Closed || rs[0].CloseReason != queue.CloseDone {
		t.Fatalf("閉じた = %v / 通知 = %+v", g.cl.closed, rs)
	}
}

// 指摘 2: tmux の一覧が空（取得に失敗した・繋がらない）のスナップショットでは、受理済みの記録を外さない。
// 重複判定に残り、一覧が戻って idle になれば、自動クローズの対象に移って閉じる。
func TestEmptyPaneListKeepsAcceptedRecord(t *testing.T) {
	g := newCloseRig(t)
	full := g.Reg.get().Panes
	g.setState(time.Minute, agent.StateWorking)
	g.Reg.editSnap(func(s *pane.Snapshot) { s.Panes = nil })
	if _, err := g.Submit(context.Background(), g.entry, true); apperr.As(err).Code != apperr.DuplicateRequest {
		t.Fatalf("一覧が空のスナップショットで受理済みの記録が外れた: %v", err)
	}
	g.Reg.editSnap(func(s *pane.Snapshot) { s.Panes = full })
	g.finish(t)
	g.idleFor(t, queue.IdleConfirm)
	if g.cl.count() != 1 || g.closedCount() != 1 {
		t.Fatalf("一覧が戻って完了したのに閉じない: %v / %+v", g.cl.closed, g.Sink.idleReports())
	}
}

// 置いた通知を待つ上限は [ops] autoclose_hold_limit（queue.Options.HoldLimit）で決まる。上限の 1 秒前までは対象に残し、上限で外して wait_timeout で出す
// （既定の 5 分より短くも長くもできる）。
func TestHeldIdleReportFollowsConfiguredHoldLimit(t *testing.T) {
	for _, limit := range []time.Duration{2 * time.Minute, 20 * time.Minute} {
		t.Run(limit.String(), func(t *testing.T) {
			g := newCloseRigHold(t, limit)
			g.finish(t)
			g.probe.SetJobs(true)
			g.setState(finishedAt, agent.StateIdle)
			held := g.hold(t)
			g.pass(t)
			for _, at := range []time.Duration{queue.IdleConfirm, limit / 2, limit - time.Second} {
				g.setState(finishedAt+at, agent.StateIdle)
				g.pass(t)
			}
			if len(g.Sink.idleReports()) != 0 || len(g.Targets(g.Reg.get())) != 1 {
				t.Fatalf("設定の上限 %s の前に通知した・対象から外した: %+v", limit, g.Sink.idleReports())
			}
			g.setState(finishedAt+limit, agent.StateIdle)
			g.pass(t)
			g.wantHeldReport(t, held, queue.CloseWaitTimeout)
			if len(g.Targets(g.Reg.get())) != 1 {
				t.Fatal("wait_timeout で対象から外れた")
			}
		})
	}
}
