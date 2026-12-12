package sweeptests_test

import (
	"context"
	"slices"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

func front(e queue.Entry) queue.Entry {
	e.Front = true
	return e
}

// claimOrder は T1.. の位置順で skip 個を除いた n 個のペインを idle にして、ClaimNext を n 回呼び、流れた順の queue_id を返す。
func claimOrder(t *testing.T, r *rig, skip, n int) []string {
	t.Helper()
	for _, pos := range []string{"T1", "T2", "T3", "T4", "B1", "B2", "B3", "B4"}[skip : skip+n] {
		r.become(pos, agent.StateIdle)
	}
	var got []string
	for range n {
		got = append(got, r.claimNext(t))
	}
	return got
}

// Front の依頼は waiting の先頭（先頭へ入れた順）に入る。ほかの waiting は作った順のまま後ろ。
func TestFrontSubmitGoesToHeadOfWaiting(t *testing.T) {
	r := newRig(t, nil) // 空きなし
	w1 := mustSubmit(t, r, entry("bug-fix-wt", 1), true)
	w2 := mustSubmit(t, r, entry("bug-fix-wt", 2), true)
	f1 := mustSubmit(t, r, front(entry("bug-fix-wt", 3)), true)
	f2 := mustSubmit(t, r, front(entry("bug-fix-wt", 4)), true)
	w3 := mustSubmit(t, r, entry("bug-fix-wt", 5), true)
	if !f1.Entry.Front || !f2.Entry.Front || w1.Entry.Front {
		t.Errorf("front 項目 = %v %v %v", f1.Entry.Front, f2.Entry.Front, w1.Entry.Front)
	}
	want := []string{f1.Entry.ID, f2.Entry.ID, w1.Entry.ID, w2.Entry.ID, w3.Entry.ID}
	for i, id := range want {
		if p := r.listed(t, id).Position; p != i+1 {
			t.Errorf("%s の順番 = %d（want %d）", id, p, i+1)
		}
	}
	if got := claimOrder(t, r, 0, 5); !slices.Equal(got, want) {
		t.Errorf("流れた順 = %v\nwant %v", got, want)
	}
}

// 空きペインがあれば front でもそのまま流れる。ほかに waiting が無い front は末尾（先頭でもある）に入る。
func TestFrontSubmitWithFreePaneStartsImmediately(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, front(entry("bug-fix-wt", 1)), true)
	if sub.Claim == nil || sub.Position != 1 {
		t.Errorf("sub = %+v", sub)
	}
}

// front でも starting・受理済みは追い越さない（position は starting が先。受理済みのペインは奪えない）。
func TestFrontDoesNotPassStartingOrAccepted(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	r.working(t, entry("bug-fix-wt", 1)) // T1 受理（作業中）
	starting := mustSubmit(t, r, entry("bug-fix-wt", 2), true)
	if starting.Claim == nil || starting.Claim.Ref.Pos != "T2" {
		t.Fatalf("starting = %+v", starting.Claim)
	}
	w := mustSubmit(t, r, entry("bug-fix-wt", 3), true)
	f := mustSubmit(t, r, front(entry("bug-fix-wt", 4)), true)
	if f.Claim != nil {
		t.Fatalf("空きが無いのに front が流れました: %+v", f.Claim)
	}
	if got := r.listed(t, starting.Entry.ID).Position; got != 1 {
		t.Errorf("starting の順番 = %d", got)
	}
	if f.Position != 2 || r.listed(t, f.Entry.ID).Position != 2 || r.listed(t, w.Entry.ID).Position != 3 {
		t.Errorf("順番 front=%d w=%d", r.listed(t, f.Entry.ID).Position, r.listed(t, w.Entry.ID).Position)
	}
	// wait: false の front も、受理済み・starting のペインは奪えず no_free_pane。
	if _, err := r.Submit(context.Background(), front(entry("bug-fix-wt", 5)), false); codeOf(err) != apperr.NoFreePane {
		t.Errorf("err = %v", err)
	}
}

// MoveFront: waiting を waiting の先頭（先頭へ入れた依頼の前）へ移して、移したあとの順番（starting のあと）を返す。
func TestMoveFrontToHead(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	starting := mustSubmit(t, r, entry("bug-fix-wt", 1), true)
	if starting.Claim == nil {
		t.Fatal("starting が作れません")
	}
	w1 := mustSubmit(t, r, entry("bug-fix-wt", 2), true)
	w2 := mustSubmit(t, r, entry("bug-fix-wt", 3), true)
	f1 := mustSubmit(t, r, front(entry("bug-fix-wt", 4)), true)
	pos, err := r.MoveFront(context.Background(), w2.Entry.ID, all)
	if err != nil || pos != 2 {
		t.Fatalf("MoveFront = %d, %v（starting の次の 2 番のはず）", pos, err)
	}
	if got := r.listed(t, f1.Entry.ID).Position; got != 3 {
		t.Errorf("先頭へ入れていた依頼の順番 = %d（MoveFront した依頼の後ろ）", got)
	}
	if !r.listed(t, w2.Entry.ID).Front {
		t.Error("MoveFront した依頼の front が false")
	}
	if got := r.listed(t, starting.Entry.ID).Position; got != 1 {
		t.Errorf("starting の順番 = %d", got)
	}
	// すでに先頭なら動かず、同じ順番を返す。先頭を MoveFront してもう 1 件を MoveFront すると、そちらが先頭。
	if pos, err := r.MoveFront(context.Background(), w2.Entry.ID, all); err != nil || pos != 2 {
		t.Errorf("先頭の MoveFront = %d, %v", pos, err)
	}
	if pos, err := r.MoveFront(context.Background(), w1.Entry.ID, all); err != nil || pos != 2 {
		t.Errorf("もう 1 件の MoveFront = %d, %v", pos, err)
	}
	// 流れる順: w1（あとから MoveFront）→ w2 → f1。新しい front の入れ物は、front の依頼すべての後ろ。
	f2 := mustSubmit(t, r, front(entry("bug-fix-wt", 5)), true)
	if got := r.listed(t, f2.Entry.ID).Position; got != 5 {
		t.Errorf("あとから front で入れた依頼の順番 = %d", got)
	}
	want := []string{w1.Entry.ID, w2.Entry.ID, f1.Entry.ID, f2.Entry.ID}
	if got := claimOrder(t, r, 1, 4); !slices.Equal(got, want) {
		t.Errorf("流れた順 = %v\nwant %v", got, want)
	}
}

// MoveFront の拒否: starting・failed・受理済みは invalid_state（state つき）、不明・見えない session は not_found。
func TestMoveFrontRejections(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateIdle})
	ctx := context.Background()
	accepted, _ := r.working(t, entry("bug-fix-wt", 1)) // T1
	failedSub := mustSubmit(t, r, entry("bug-fix-wt", 2), true)
	if acc, err := r.Run(ctx, *failedSub.Claim, func(context.Context, queue.Claim) (bool, error) { return false, nil }, nil); err != nil || acc {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	r.become("T2", agent.StateWorking) // failed で空いたペインは塞いでおく（waiting を流さない）
	starting := mustSubmit(t, r, entry("bug-fix-wt", 3), true)
	waiting := mustSubmit(t, r, entry("bug-fix-wt", 4), true)
	if starting.Claim == nil || waiting.Claim != nil {
		t.Fatalf("前提: starting=%+v waiting=%+v", starting.Claim, waiting.Claim)
	}
	for _, tc := range []struct {
		name, id, state, pane string
	}{
		{"starting", starting.Entry.ID, "starting", starting.Claim.Ref.Pos},
		{"failed", failedSub.Entry.ID, "failed", failedSub.Claim.Ref.Pos},
		{"accepted", accepted.Entry.ID, "working", "T1"},
	} {
		_, err := r.MoveFront(ctx, tc.id, all)
		if codeOf(err) != apperr.InvalidState || detail(t, err, "state") != tc.state {
			t.Errorf("%s: err = %v", tc.name, err)
		} else if tc.pane != "" && detail(t, err, "pane") != tc.pane {
			t.Errorf("%s: pane = %v（want %s）", tc.name, detail(t, err, "pane"), tc.pane)
		}
	}
	for name, tc := range map[string]struct {
		id      string
		visible func(string) bool
	}{
		"不明な id":        {"q_00000000000000000000000000000000", all},
		"見えない session":  {waiting.Entry.ID, func(string) bool { return false }},
		"見えない受理済み":      {accepted.Entry.ID, func(string) bool { return false }},
		"見えない starting": {starting.Entry.ID, func(string) bool { return false }},
	} {
		if _, err := r.MoveFront(ctx, tc.id, tc.visible); codeOf(err) != apperr.NotFound {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// 拒否された依頼の並びは変わらない。
	if got := r.listed(t, waiting.Entry.ID); got.Front || got.Position != 2 {
		t.Errorf("waiting が変わりました: %+v", got)
	}
}

// #199 で止められた依頼を MoveFront しても、前のスイープが終わるまで流れない（後ろの依頼が先に流れる）。
func TestMoveFrontDoesNotBypassSweepHold(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	holder, _ := r.working(t, sweepOn(sameRepo, "issue-sweep", 1))
	held := mustSubmit(t, r, sweepOn(sameRepo, "refine-sweep", 2), true)
	bug := mustSubmit(t, r, entry("bug-fix-wt", 3), true)
	pos, err := r.MoveFront(context.Background(), held.Entry.ID, all)
	if err != nil || pos != 1 {
		t.Fatalf("MoveFront = %d, %v", pos, err)
	}
	if l := r.listed(t, held.Entry.ID); l.HeldBy != holder.Entry.ID || !l.Front {
		t.Errorf("held=%+v", l)
	}
	r.become("T2", agent.StateIdle)
	if id := r.claimNext(t); id != bug.Entry.ID {
		t.Fatalf("先頭へ移した止められた依頼が流れました（%q）", id)
	}
	r.become("T3", agent.StateIdle)
	if id := r.claimNext(t); id != "" {
		t.Fatalf("止められた依頼が流れました: %s", id)
	}
	r.become("T1", agent.StateIdle) // 前のスイープが終わった
	if id := r.claimNext(t); id != held.Entry.ID {
		t.Errorf("前のスイープが終わったのに流れません: %q", id)
	}
}

// MoveFront・front の Submit で変えた順序と front は、queue.json を開き直しても残る。
func TestFrontOrderSurvivesReopen(t *testing.T) {
	r := newRig(t, nil)
	w1 := mustSubmit(t, r, entry("bug-fix-wt", 1), true)
	w2 := mustSubmit(t, r, entry("bug-fix-wt", 2), true)
	w3 := mustSubmit(t, r, entry("bug-fix-wt", 3), true)
	f := mustSubmit(t, r, front(entry("bug-fix-wt", 4)), true)
	if _, err := r.MoveFront(context.Background(), w3.Entry.ID, all); err != nil {
		t.Fatal(err)
	}
	want := []string{w3.Entry.ID, f.Entry.ID, w1.Entry.ID, w2.Entry.ID}
	r.reopen(t)
	if got := r.order(); !slices.Equal(got, want) {
		t.Fatalf("開き直したあとの順 = %v\nwant %v", got, want)
	}
	for _, l := range r.List(all) {
		isFront := l.ID == w3.Entry.ID || l.ID == f.Entry.ID
		if l.Front != isFront || l.Position != slices.Index(want, l.ID)+1 {
			t.Errorf("%s: front=%v position=%d", l.ID, l.Front, l.Position)
		}
	}
	// 開き直したあとの front の Submit は、残っている front の後ろ・ほかの待ちの前。
	f2 := mustSubmit(t, r, front(entry("bug-fix-wt", 5)), true)
	if got := r.listed(t, f2.Entry.ID).Position; got != 3 {
		t.Errorf("開き直したあとの front の順番 = %d", got)
	}
	if got := claimOrder(t, r, 0, 5); !slices.Equal(got, []string{w3.Entry.ID, f.Entry.ID, f2.Entry.ID, w1.Entry.ID, w2.Entry.ID}) {
		t.Errorf("流れた順 = %v", got)
	}
}
