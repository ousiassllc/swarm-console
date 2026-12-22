package queuetest

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

func (r *rig) setDedicated(t *testing.T, pos string, on bool) {
	t.Helper()
	p, _ := r.Reg.get().Find(pos)
	if err := r.SetDedicated(p, on); err != nil {
		t.Fatalf("SetDedicated(%s, %v): %v", pos, on, err)
	}
}

// 専用のペインには、shell でも idle でも、どのスキルの依頼も流れない（次の空きへ進む）。
func TestDedicatedPaneIsNeverChosen(t *testing.T) {
	for _, skill := range []string{"issue-sweep", "bug-fix-wt", "merge-closeout", "pr-batch"} {
		for _, wait := range []bool{true, false} {
			r := newRig(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateIdle, "T3": agent.StateShell})
			r.setDedicated(t, "T1", true)
			r.setDedicated(t, "T2", true)
			sub, err := r.Submit(context.Background(), entry(skill, 1), wait)
			if err != nil || sub.Claim == nil || sub.Claim.Ref.Pos != "T3" {
				t.Fatalf("%s wait=%v: Claim = %+v, err = %v; want T3", skill, wait, sub.Claim, err)
			}
		}
	}
}

// 空きが専用のペインだけのとき、wait: true は順番待ちに入り、wait: false は空きが無いときと同じ no_free_pane を返して何も入れない。
func TestDedicatedOnlyFreePaneWaitsOrFailsLikeNoFreePane(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	r.setDedicated(t, "T1", true)
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), false); codeOf(err) != apperr.NoFreePane {
		t.Fatalf("wait: false の err = %v, want no_free_pane", err)
	}
	if l := r.List(all); len(l) != 0 {
		t.Fatalf("no_free_pane なのに入っています: %+v", l)
	}
	sub, err := r.Submit(context.Background(), entry("issue-sweep", 1), true)
	if err != nil || sub.Claim != nil || sub.Position != 1 {
		t.Fatalf("wait: true: %+v, %v; want 順番待ち 1 番", sub, err)
	}
	if c, err := r.ClaimNext(context.Background()); err != nil || c != nil {
		t.Fatalf("ClaimNext = %+v, %v; 専用のペインへ流しました", c, err)
	}
}

// 依頼が動いている途中で専用にしても、その依頼は止めない（予約も受理済みの記録も残る）。次の依頼から入らない。
func TestDedicateWhileRunningKeepsRunningRequest(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if sub.Claim == nil || sub.Claim.Ref.Pos != "T1" {
		t.Fatalf("Claim = %+v", sub.Claim)
	}
	r.setDedicated(t, "T1", true) // starting の途中
	if acc, err := r.Run(context.Background(), *sub.Claim, sendOK, nil); err != nil || !acc {
		t.Fatalf("専用にしたあとの Run = %v, %v; 動いている依頼を止めました", acc, err)
	}
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateWorking})
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("作業中の依頼の重複判定が外れました: %v", err)
	}
	// 作業が終わって idle に戻っても、次の依頼は入らない。
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateIdle})
	next, err := r.Submit(context.Background(), entry("bug-fix-wt", 2), true)
	if err != nil || next.Claim != nil {
		t.Fatalf("専用のペインへ次の依頼が入りました: %+v, %v", next.Claim, err)
	}
}

// 専用を外すと、待っていた依頼が流れる（Wake も出る）。
func TestUndedicateReleasesWaitingRequest(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	r.setDedicated(t, "T1", true)
	waiting := mustSubmit(t, r, entry("issue-sweep", 1), true)
	select {
	case <-r.Wake():
	default:
	}
	r.setDedicated(t, "T1", false)
	select {
	case <-r.Wake():
	default:
		t.Error("専用を外しても Wake が出ません")
	}
	c, err := r.ClaimNext(context.Background())
	if err != nil || c == nil || c.Entry.ID != waiting.Entry.ID || c.Ref.Pos != "T1" {
		t.Fatalf("ClaimNext = %+v, %v; 待っていた依頼が流れません", c, err)
	}
}

// 専用の指定は再起動しても残る。同じ状態への変更は何もしない。位置は大文字小文字を区別しない。
func TestDedicatedPersistsAcrossRestart(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateShell})
	r.setDedicated(t, "T1", true)
	r.setDedicated(t, "T1", true)
	r.reopen(t)
	if got := r.Dedicated().Of(r.Reg.get()); len(got) != 1 || !got["%1"] {
		t.Fatalf("再起動後の専用 = %v, want %%1 だけ", got)
	}
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if sub.Claim == nil || sub.Claim.Ref.Pos != "T2" {
		t.Fatalf("再起動後に専用のペインへ流れました: %+v", sub.Claim)
	}
	r.setDedicated(t, "T1", false)
	r.reopen(t)
	if got := r.Dedicated().Of(r.Reg.get()); len(got) != 0 {
		t.Fatalf("外したのに再起動後も専用: %v", got)
	}
}

// 保存できなかったときは、専用にしなかったことにする。
func TestSetDedicatedRollsBackWhenSaveFails(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	r.Path = "/proc/nonexistent/queue.json"
	r.reopen(t)
	if err := r.SetDedicated(&pane.PaneState{ID: "%1", Session: "0", Pos: "T1"}, true); err == nil {
		t.Fatal("保存に失敗したのにエラーになりません")
	}
	if got := r.Dedicated().Of(r.Reg.get()); len(got) != 0 {
		t.Fatalf("保存できなかったのに専用になっています: %v", got)
	}
}

// 指定が無いときは、これまでどおり T1 から順に空きを選ぶ。
func TestNoDedicatedKeepsOrder(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateShell})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if sub.Claim == nil || sub.Claim.Ref.Pos != "T1" {
		t.Fatalf("Claim = %+v, want T1", sub.Claim)
	}
}

// agentsUp は全ペインに tmux サーバーの起動時刻とエージェントの pid を入れる（自動クローズの対象になるのに要る）。
func (r *rig) agentsUp() {
	r.Reg.mu.Lock()
	defer r.Reg.mu.Unlock()
	next := *r.Reg.snap
	next.ServerStart = "srv-1"
	next.Panes = append([]pane.PaneState(nil), r.Reg.snap.Panes...)
	for i := range next.Panes {
		next.Panes[i].AgentPID = 100 + i
	}
	r.Reg.snap = &next
}

// acceptedThenIdle は T1 へ依頼を流して受理させ、作業中を経て idle に戻した時点の Targets（自動クローズの対象）を返す。mid は受理のあと・idle に戻る前に呼ぶ。
func acceptedThenIdle(t *testing.T, r *rig, mid func()) []queue.Target {
	t.Helper()
	r.agentsUp()
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if acc, err := r.Run(context.Background(), *sub.Claim, sendOK, nil); err != nil || !acc {
		t.Fatal(acc, err)
	}
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateWorking})
	mid()
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateIdle})
	return r.Targets(r.Reg.get())
}

// 専用のペインは、依頼の途中で専用にしても、idle に戻ったあと自動クローズの対象にならない（専用でなければ対象になる）。
func TestDedicatedPaneIsNotAutoCloseTarget(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dedicated bool
		want      int
	}{{"専用でない", false, 1}, {"専用", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
			got := acceptedThenIdle(t, r, func() {
				if tc.dedicated {
					r.setDedicated(t, "T1", true)
				}
			})
			if len(got) != tc.want {
				t.Errorf("Targets = %d 件, want %d", len(got), tc.want)
			}
		})
	}
}

// すでに自動クローズの対象になっているペインを専用にしたら、対象から外れる。専用を外しても対象には戻らない（次に dispatch_task が受理するまで）。
func TestDedicateDropsAutoCloseTarget(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	if got := acceptedThenIdle(t, r, func() {}); len(got) != 1 {
		t.Fatalf("専用にする前の Targets = %d 件, want 1", len(got))
	}
	r.setDedicated(t, "T1", true)
	if got := r.Targets(r.Reg.get()); len(got) != 0 {
		t.Fatalf("専用にしたのに対象に残っています: %+v", got)
	}
	r.setDedicated(t, "T1", false)
	if got := r.Targets(r.Reg.get()); len(got) != 0 {
		t.Fatalf("専用を外しただけで対象に戻りました: %+v", got)
	}
}

// Closer が対象（Targets）を取ったあとに専用にされたペインは、閉じない（BeginClose が断る）。
func TestDedicateAfterTargetsBlocksBeginClose(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	got := acceptedThenIdle(t, r, func() {})
	if len(got) != 1 {
		t.Fatalf("Targets = %d 件, want 1", len(got))
	}
	r.setDedicated(t, "T1", true)
	if release, ok := r.BeginClose(got[0]); ok {
		release()
		t.Fatal("専用にしたあとの BeginClose が通りました（閉じてしまう）")
	}
}

// 置いた pane.idle_report がある対象を専用にしたら、閉じず、置いた通知を superseded で 1 回出す。
func TestDedicateHeldTargetEmitsSuperseded(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	if got := acceptedThenIdle(t, r, func() {}); len(got) != 1 {
		t.Fatalf("Targets = %d 件, want 1", len(got))
	}
	snap := r.Reg.get()
	p, _ := snap.Find("T1")
	if !r.HoldsIdleReport(snap, p, queue.HeldReport{}) {
		t.Fatal("対象のペインの通知を置けません")
	}
	r.setDedicated(t, "T1", true)
	r.FlushHeldReports()
	if len(r.Sink.idle) != 1 || r.Sink.idle[0].Closed || r.Sink.idle[0].CloseReason != queue.CloseSuperseded {
		t.Fatalf("通知 = %+v, want closed: false・superseded が 1 件", r.Sink.idle)
	}
	r.FlushHeldReports()
	if len(r.Sink.idle) != 1 {
		t.Errorf("2 回目の Flush で通知が増えました: %d 件", len(r.Sink.idle))
	}
}
