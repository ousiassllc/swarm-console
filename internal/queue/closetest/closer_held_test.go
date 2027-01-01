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
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// 指摘 1: webhook が通知を置いたあと、自動クローズが決める前に対象から外れても（順番待ちの次の依頼・作業中になった・手の dispatch）、置いていた通知を closed: false・superseded で 1 回だけ出す（出ないまま消えない）。ペインが動き出しただけ（再開）では外れない（別のテスト）。
func TestHeldIdleReportIsSentWhenSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(t *testing.T, g *closerig.CloseRig, held queue.Target)
	}{
		{"順番待ちの次の依頼が同じペインに流れた", func(t *testing.T, g *closerig.CloseRig, held queue.Target) {
			sub := closerig.MustSubmit(t, g.Rig, closerig.Entry("issue-sweep", 173), true)
			if sub.Claim == nil || sub.Claim.Ref.Pos != closerig.ClosePane {
				t.Fatalf("次の依頼が idle の T1 に流れない: %+v", sub.Claim)
			}
			snd := closerig.NewSender(g.Rig)
			send := func(ctx context.Context, c queue.Claim) (bool, error) {
				g.WantHeldReport(t, held, queue.CloseSuperseded) // Issue #261: 指示文を送る時点で、もう出ている
				return snd.Send(ctx, c)
			}
			if ok, err := g.Run(context.Background(), *sub.Claim, send, nil); err != nil || !ok {
				t.Fatalf("Run = %v, %v", ok, err)
			}
		}},
		{"ペインが閉じられた", func(_ *testing.T, g *closerig.CloseRig, _ queue.Target) {
			g.SetState(closerig.FinishedAt+time.Second, agent.StateShell)
		}},
		{"別のエージェントになった", func(_ *testing.T, g *closerig.CloseRig, _ queue.Target) {
			g.Reg.Edit(closerig.ClosePane, func(p *pane.PaneState) { p.AgentPID = closerig.ClosePID + 1 })
			g.SetState(closerig.FinishedAt+time.Second, agent.StateWorking)
		}},
		{"手で dispatch した", func(t *testing.T, g *closerig.CloseRig, held queue.Target) {
			p, _ := g.Reg.Get().Find(closerig.ClosePane)
			ref := pane.Ref{ID: p.ID, Pos: p.Pos, Local: p.Pos}
			release, err := g.Guard(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			g.BeforeDispatch(ref)
			g.WantHeldReport(t, held, queue.CloseSuperseded) // 貼る直前（送る前）に出ている
			g.AcceptDispatch(ref)
			release()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := closerig.NewCloseRig(t)
			g.Finish(t)
			g.SetState(closerig.FinishedAt, agent.StateIdle)
			held := g.Hold(t)
			g.Pass(t)
			tc.drop(t, g, held)
			g.Pass(t)
			g.WantHeldReport(t, held, queue.CloseSuperseded)
			g.Clk.Advance(time.Hour)
			g.Reg.Set(g.Clk.Now(), nil)
			g.Pass(t)
			if n := len(g.Sink.IdleReports()); n != 1 {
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
			g := closerig.NewCloseRig(t)
			g.Finish(t)
			g.Probe.SetJobs(tc.jobs)
			g.SetState(closerig.FinishedAt, agent.StateIdle)
			held := g.Hold(t)
			g.Pass(t)
			for _, at := range []time.Duration{queue.IdleConfirm, time.Minute, queue.DefaultHoldLimit - time.Second} {
				g.SetState(closerig.FinishedAt+at, tc.state)
				g.Pass(t)
			}
			if len(g.Sink.IdleReports()) != 0 || len(g.Targets(g.Reg.Get())) != 1 {
				t.Fatalf("HoldLimit の前に通知した・対象から外した: %+v", g.Sink.IdleReports())
			}
			g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit, tc.state)
			g.Pass(t)
			g.WantHeldReport(t, held, queue.CloseWaitTimeout)
			if len(g.Targets(g.Reg.Get())) != 1 {
				t.Fatal("wait_timeout で対象から外れた（閉じてよくなっても閉じられない）")
			}
			g.Pass(t) // 出した待ちは消え、もう一度出さない
			if len(g.Sink.IdleReports()) != 1 {
				t.Fatalf("wait_timeout の通知が重なった: %d", len(g.Sink.IdleReports()))
			}
			g.Probe.SetJobs(false)
			g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit+time.Hour, agent.StateIdle)
			g.Pass(t)
			g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit+time.Hour+queue.IdleConfirm, agent.StateIdle)
			g.Pass(t)
			rs := g.Sink.IdleReports()
			if g.Cl.Count() != 1 || len(rs) != 2 || !rs[1].Closed || rs[1].CloseReason != queue.CloseDone || !rs[1].AfterTimeout || rs[0].AfterTimeout {
				t.Fatalf("wait_timeout のあとに閉じなかった・通知が続かない: %v / %+v", g.Cl.Closed, rs)
			}
			if len(g.Targets(g.Reg.Get())) != 0 {
				t.Fatal("閉じたあとも対象に残っている")
			}
		})
	}
}

// Targets の写しを取ったあと、決める前に別の観測（webhook の snapshotFan など）が保留の上限を過ぎて TimedOut にしても、決めた通知は今の TimedOut で出す（写しの false のままだと、wait_timeout と同じ event_id で AfterTimeout=false の通知が出る）。
func TestSettleReportUsesCurrentTimedOut(t *testing.T) {
	g := closerig.NewCloseRig(t)
	armed := false
	g.Closer = g.NewCloser(func(o *autoclose.CloserOptions) {
		o.ReadReport = func(path string, limit int) ([]byte, time.Time, bool, error) {
			if armed {
				armed = false
				// Pass が Targets の写し（TimedOut=false）を取ったあと、判定の最中に別の観測が上限を過ぎさせる。
				g.SetState(closerig.FinishedAt+queue.DefaultHoldLimit, agent.StateIdle)
				g.Targets(g.Reg.Get())
			}
			return pane.ReadReportHead(path, limit)
		}
	})
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Hold(t)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	armed = true
	g.Pass(t)
	var closed []queue.Report
	for _, r := range g.Sink.IdleReports() {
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
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	held := g.Hold(t)
	g.Reopen(t) // 置いたことが残っている
	g.SetState(closerig.FinishedAt+time.Second, agent.StateShell)
	if len(g.Targets(g.Reg.Get())) != 0 {
		t.Fatal("ペインが閉じられたのに対象に残っている")
	}
	g.Reopen(t) // 出す待ちが残っている
	g.Closer = g.NewCloser(nil)
	g.Pass(t)
	g.WantHeldReport(t, held, queue.CloseSuperseded)
}

// 置いたあとに自動クローズが決めたら、その通知（closed: true）だけを出し、閉じたあと（shell）に superseded を重ねて出さない。
// 閉じている最中に別の経路（順番待ちのランナーなど）がスナップショットを取り込んでも、対象は外れない（決めて通知するのは自動クローズ）。
func TestHeldIdleReportSettledOnce(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	g.Hold(t)
	g.Pass(t)
	g.Cl.Hook = func(pane.Ref) {
		g.Reg.Set(g.Clk.Now(), map[string]agent.State{closerig.ClosePane: agent.StateShell})
		g.Targets(g.Reg.Get())
	}
	g.SetState(closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	g.Pass(t)
	g.SetState(closerig.FinishedAt+time.Hour, agent.StateShell)
	g.Pass(t)
	rs := g.Sink.IdleReports()
	if g.Cl.Count() != 1 || len(rs) != 1 || !rs[0].Closed || rs[0].CloseReason != queue.CloseDone {
		t.Fatalf("閉じた = %v / 通知 = %+v", g.Cl.Closed, rs)
	}
}

// 指摘 2: tmux の一覧が空（取得に失敗した・繋がらない）のスナップショットでは、受理済みの記録を外さない。
// 重複判定に残り、一覧が戻って idle になれば、自動クローズの対象に移って閉じる。
func TestEmptyPaneListKeepsAcceptedRecord(t *testing.T) {
	g := closerig.NewCloseRig(t)
	full := g.Reg.Get().Panes
	g.SetState(time.Minute, agent.StateWorking)
	g.Reg.EditSnap(func(s *pane.Snapshot) { s.Panes = nil })
	if _, err := g.Submit(context.Background(), g.Entry, true); apperr.As(err).Code != apperr.DuplicateRequest {
		t.Fatalf("一覧が空のスナップショットで受理済みの記録が外れた: %v", err)
	}
	g.Reg.EditSnap(func(s *pane.Snapshot) { s.Panes = full })
	g.Finish(t)
	g.IdleFor(t, queue.IdleConfirm)
	if g.Cl.Count() != 1 || g.ClosedCount() != 1 {
		t.Fatalf("一覧が戻って完了したのに閉じない: %v / %+v", g.Cl.Closed, g.Sink.IdleReports())
	}
}

// 置いた通知を待つ上限は [ops] autoclose_hold_limit（queue.Options.HoldLimit）で決まる。上限の 1 秒前までは対象に残し、上限で外して wait_timeout で出す
// （既定の 5 分より短くも長くもできる）。
func TestHeldIdleReportFollowsConfiguredHoldLimit(t *testing.T) {
	for _, limit := range []time.Duration{2 * time.Minute, 20 * time.Minute} {
		t.Run(limit.String(), func(t *testing.T) {
			g := closerig.NewCloseRigHold(t, limit)
			g.Finish(t)
			g.Probe.SetJobs(true)
			g.SetState(closerig.FinishedAt, agent.StateIdle)
			held := g.Hold(t)
			g.Pass(t)
			for _, at := range []time.Duration{queue.IdleConfirm, limit / 2, limit - time.Second} {
				g.SetState(closerig.FinishedAt+at, agent.StateIdle)
				g.Pass(t)
			}
			if len(g.Sink.IdleReports()) != 0 || len(g.Targets(g.Reg.Get())) != 1 {
				t.Fatalf("設定の上限 %s の前に通知した・対象から外した: %+v", limit, g.Sink.IdleReports())
			}
			g.SetState(closerig.FinishedAt+limit, agent.StateIdle)
			g.Pass(t)
			g.WantHeldReport(t, held, queue.CloseWaitTimeout)
			if len(g.Targets(g.Reg.Get())) != 1 {
				t.Fatal("wait_timeout で対象から外れた")
			}
		})
	}
}
