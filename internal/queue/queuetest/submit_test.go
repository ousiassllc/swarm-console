package queuetest

import (
	"context"
	"errors"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

func codeOf(err error) apperr.Code {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// 空きは shell と idle を区別せず、T1→T2→T3→T4→B1→B2→B3→B4 の順でいちばん若いものを選ぶ。予約中は飛ばす。
func TestSubmitPicksYoungestFreePaneInOrder(t *testing.T) {
	r := newRig(t, map[string]agent.State{
		"T1": agent.StateWorking, "T2": agent.StateWorking, "T3": agent.StateIdle, "T4": agent.StateShell,
		"B1": agent.StateWorking, "B2": agent.StateShell, "B3": agent.StateIdle, "B4": agent.StateIdle,
	})
	var got []string
	for i := 1; i <= 5; i++ {
		sub := mustSubmit(t, r, entry("issue-sweep", i), true)
		if sub.Claim == nil {
			t.Fatalf("%d 件目に空きペインが選ばれませんでした", i)
		}
		got = append(got, sub.Claim.Ref.Pos)
	}
	want := []string{"T3", "T4", "B2", "B3", "B4"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("選ばれた順 = %v, want %v", got, want)
		}
	}
	// 6 件目は空きが無いので順番待ち。
	sub := mustSubmit(t, r, entry("issue-sweep", 6), true)
	if sub.Claim != nil || sub.Entry.State != queue.StateWaiting || sub.Position != 6 {
		t.Errorf("6 件目 = %+v position=%d", sub.Entry.State, sub.Position)
	}
}

func TestSubmitSkipsIdlePaneOfOtherAgentAndOtherSession(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	r.Reg.snap.Panes[0].Agent = "claude"
	r.Reg.snap.Panes[1].Session = "1"
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if sub.Claim != nil {
		t.Errorf("omp 以外の idle・別セッションのペインを選びました: %s", sub.Claim.Ref.Pos)
	}
}

// idle のペインは、いまの作業フォルダが依頼の cwd と同じときだけ空き。違うペインは選ばず、次の空きへ。shell は cwd へ移って起動するので cwd を問わない。
func TestSubmitIdlePaneNeedsSameCwd(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateShell})
	r.Reg.snap.Panes[0].Cwd = "/other"
	r.Reg.snap.Panes[2].Cwd = "/elsewhere"
	// 依頼の cwd は /w。T1（/other の idle）は飛ばして、同じ /w の T2 を選ぶ。末尾のスラッシュは Clean して比べる。
	e := entry("issue-sweep", 1)
	e.Cwd = "/w/"
	if sub := mustSubmit(t, r, e, true); sub.Claim == nil || sub.Claim.Ref.Pos != "T2" {
		t.Fatalf("選ばれたペイン = %+v", sub.Claim)
	}
	// 残りは T1（cwd が違う idle）と T3（cwd が違っても空きの shell）。T1 は飛ばされ、T3 が選ばれる。
	if sub := mustSubmit(t, r, entry("issue-sweep", 2), true); sub.Claim == nil || sub.Claim.Ref.Pos != "T3" || sub.Claim.PaneState != agent.StateShell {
		t.Fatalf("shell が選ばれません: %+v", sub.Claim)
	}
	// 空きは cwd の違う idle の T1 だけ → 流さず順番待ち。
	sub := mustSubmit(t, r, entry("issue-sweep", 3), true)
	if sub.Claim != nil || sub.Entry.State != queue.StateWaiting {
		t.Fatalf("cwd の違う idle に流れました: %+v", sub.Claim)
	}
	if r.Claimable(r.Reg.get()) {
		t.Error("cwd の違う idle だけなのに Claimable")
	}
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 4), false); codeOf(err) != apperr.NoFreePane {
		t.Errorf("wait: false: %v", err)
	}
	// T1 の作業フォルダが /w になれば、待ちが流れる。
	r.Reg.edit("T1", func(p *pane.PaneState) { p.Cwd = "/w" })
	c, err := r.ClaimNext(context.Background())
	if err != nil || c == nil || c.Ref.Pos != "T1" || c.Entry.ID != sub.Entry.ID {
		t.Fatalf("ClaimNext = %+v %v", c, err)
	}
}

func TestSubmitStartingIsReservedAndEventEmitted(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if sub.Claim == nil || sub.Entry.State != queue.StateStarting || sub.Claim.PaneState != agent.StateShell {
		t.Fatalf("claim = %+v", sub)
	}
	if n, _ := r.Sink.counts(); n != 1 {
		t.Errorf("queue.started = %d", n)
	}
	l := r.List(all)
	if len(l) != 1 || l[0].State != queue.StateStarting || l[0].Position != 1 || l[0].PanePos != "T1" {
		t.Errorf("一覧 = %+v", l)
	}
	// 予約中のペインには次の依頼を流さない（スナップショットはまだ shell のまま）。
	if next := mustSubmit(t, r, entry("issue-sweep", 2), true); next.Claim != nil {
		t.Error("予約中のペインへ 2 件目を流しました")
	}
}

func TestSubmitWaitFalseWithoutFreePaneFailsFastAndLeavesNothing(t *testing.T) {
	r := newRig(t, nil)
	_, err := r.Submit(context.Background(), entry("issue-sweep", 1), false)
	if codeOf(err) != apperr.NoFreePane {
		t.Fatalf("err = %v", err)
	}
	if l := r.List(all); len(l) != 0 {
		t.Errorf("キューに残っています: %+v", l)
	}
	// wait: false でも空きがあれば流れる。
	r.Reg.set(t0, map[string]agent.State{"B4": agent.StateIdle})
	if sub := mustSubmit(t, r, entry("issue-sweep", 1), false); sub.Claim == nil || sub.Claim.Ref.Pos != "B4" {
		t.Errorf("claim = %+v", sub.Claim)
	}
}

func TestSubmitWaitingHasNoLimit(t *testing.T) {
	r := newRig(t, nil)
	for i := 1; i <= 200; i++ {
		if sub := mustSubmit(t, r, entry("issue-sweep", i), true); sub.Position != i {
			t.Fatalf("%d 件目の順番 = %d", i, sub.Position)
		}
	}
}

func TestQueueIDFormat(t *testing.T) {
	id, err := queue.NewID()
	if err != nil || !queue.ValidID(id) || len(id) != 34 {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	other, _ := queue.NewID()
	if other == id {
		t.Error("同じ queue_id が 2 回出ました")
	}
	for _, bad := range []string{"", "q_", "q_" + "A" + id[3:], id[:33], id + "0", "x_" + id[2:]} {
		if queue.ValidID(bad) {
			t.Errorf("ValidID(%q) = true", bad)
		}
	}
	r := newRig(t, nil)
	if sub := mustSubmit(t, r, entry("issue-sweep", 1), true); !queue.ValidID(sub.Entry.ID) {
		t.Errorf("Submit の queue_id = %q", sub.Entry.ID)
	}
}
