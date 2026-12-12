package sweeptests_test

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

const sameRepo = "o/same"

// 同じ repo のスイープが starting・受理済みで作業中のあいだ、後ろのスイープ（issue-sweep・refine-sweep。repo の大文字小文字違いも）は
// 空きペインがあっても waiting のまま。止められた待ちを List が HeldBy で示す。
func TestSweepHoldsSameRepoWhileStartingOrWorking(t *testing.T) {
	for _, mode := range []string{"starting", "working"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateIdle})
			var first queue.Submission
			if mode == "starting" {
				first = mustSubmit(t, r, sweepOn(sameRepo, "issue-sweep", 1), true)
				if first.Claim == nil {
					t.Fatal("1 本目が流れませんでした")
				}
			} else {
				first, _ = r.working(t, sweepOn(sameRepo, "issue-sweep", 1))
			}
			second := mustSubmit(t, r, sweepOn("O/Same", "refine-sweep", 2), true)
			third := mustSubmit(t, r, sweepOn(sameRepo, "issue-sweep", 3), true)
			if second.Claim != nil || third.Claim != nil {
				t.Fatalf("同じ repo のスイープが流れました: %+v / %+v", second.Claim, third.Claim)
			}
			for _, id := range []string{second.Entry.ID, third.Entry.ID} {
				if l := r.listed(t, id); l.State != queue.StateWaiting || l.HeldBy != first.Entry.ID {
					t.Errorf("%s: state=%s held_by=%q（want %s）", id, l.State, l.HeldBy, first.Entry.ID)
				}
			}
			if l := r.List(all); mode == "starting" && l[0].ID == first.Entry.ID && l[0].HeldBy != "" {
				t.Errorf("止めている側に held_by: %q", l[0].HeldBy)
			}
			if r.Claimable(r.Reg.get()) {
				t.Error("止められた待ちだけなのに Claimable が true")
			}
			if id := r.claimNext(t); id != "" {
				t.Errorf("止められた待ちが ClaimNext で流れました: %s", id)
			}
		})
	}
}

// 先のスイープのペインが idle・shell に戻る・消えると、次の Claimable / ClaimNext で後ろのスイープが流れ、HeldBy が消える。
func TestSweepReleasedWhenPaneLeavesWork(t *testing.T) {
	releases := map[string]func(r *rig){
		"idle":  func(r *rig) { r.become("T1", agent.StateIdle) },
		"shell": func(r *rig) { r.become("T1", agent.StateShell) },
		"gone":  func(r *rig) { r.vanish("T1") },
	}
	for name, release := range releases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
			first, pos := r.working(t, sweepOn(sameRepo, "issue-sweep", 1))
			if pos != "T1" {
				t.Fatalf("1 本目のペイン = %s", pos)
			}
			second := mustSubmit(t, r, sweepOn(sameRepo, "refine-sweep", 2), true)
			if second.Claim != nil {
				t.Fatal("2 本目が流れました")
			}
			if l := r.listed(t, second.Entry.ID); l.HeldBy != first.Entry.ID {
				t.Fatalf("held_by = %q", l.HeldBy)
			}
			release(r)
			if !r.Claimable(r.Reg.get()) {
				t.Fatal("1 本目が終わったのに Claimable が false")
			}
			if l := r.listed(t, second.Entry.ID); l.State != queue.StateWaiting || l.HeldBy != "" {
				t.Errorf("止めが外れていません: %+v", l)
			}
			if id := r.claimNext(t); id != second.Entry.ID {
				t.Errorf("ClaimNext = %q（want %s）", id, second.Entry.ID)
			}
			if l := r.listed(t, second.Entry.ID); l.State != queue.StateStarting || l.HeldBy != "" {
				t.Errorf("流れたあと: %+v", l)
			}
		})
	}
}

// 止められた待ちの後ろの bug-fix-wt・別 repo のスイープは、追い越して先に流れる。止められた待ちは動かず、先のスイープが終わってから流れる。
func TestSweepHeldIsOvertakenByOthers(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	first, _ := r.working(t, sweepOn(sameRepo, "issue-sweep", 1))
	held := mustSubmit(t, r, sweepOn(sameRepo, "refine-sweep", 2), true)
	bug := mustSubmit(t, r, entry("bug-fix-wt", 3), true)
	other := mustSubmit(t, r, sweepOn("o/other", "issue-sweep", 4), true)
	for _, s := range []queue.Submission{held, bug, other} {
		if s.Claim != nil {
			t.Fatalf("空きが無いのに流れました: %+v", s.Claim)
		}
	}
	if l := r.listed(t, held.Entry.ID); l.HeldBy != first.Entry.ID {
		t.Errorf("held_by = %q", l.HeldBy)
	}
	for _, id := range []string{bug.Entry.ID, other.Entry.ID} {
		if l := r.listed(t, id); l.HeldBy != "" {
			t.Errorf("止められていない依頼に held_by: %+v", l)
		}
	}
	r.become("T2", agent.StateIdle)
	r.become("T3", agent.StateIdle)
	r.become("T4", agent.StateIdle)
	if id := r.claimNext(t); id != bug.Entry.ID {
		t.Fatalf("1 件目 = %q（want bug-fix-wt %s）", id, bug.Entry.ID)
	}
	if id := r.claimNext(t); id != other.Entry.ID {
		t.Fatalf("2 件目 = %q（want 別 repo のスイープ %s）", id, other.Entry.ID)
	}
	if id := r.claimNext(t); id != "" {
		t.Fatalf("止められた待ちが流れました: %s", id)
	}
	r.become("T1", agent.StateIdle)
	if id := r.claimNext(t); id != held.Entry.ID {
		t.Errorf("先のスイープが終わったのに流れません: %q", id)
	}
}

// 先の依頼がスイープ系でない（bug-fix-wt が作業中・starting）なら、同じ repo のスイープは止められない。failed のスイープも止めない。
func TestSweepNotHeldByNonSweepOrFailed(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateIdle, "T4": agent.StateIdle})
	bug := entry("bug-fix-wt", 1)
	bug.Repo = sameRepo
	r.working(t, bug)
	startingBug := entry("bug-fix-wt", 2)
	startingBug.Repo = sameRepo
	if s := mustSubmit(t, r, startingBug, true); s.Claim == nil {
		t.Fatal("2 本目の bug-fix-wt が流れませんでした")
	}
	sweep := mustSubmit(t, r, sweepOn(sameRepo, "issue-sweep", 3), true)
	if sweep.Claim == nil {
		t.Fatal("bug-fix-wt が先にいるだけで、スイープが止められました")
	}
	if l := r.listed(t, sweep.Entry.ID); l.HeldBy != "" {
		t.Errorf("held_by = %q", l.HeldBy)
	}
	// failed になったスイープは止めない。
	if acc, err := r.Run(context.Background(), *sweep.Claim, func(context.Context, queue.Claim) (bool, error) { return false, nil }, nil); err != nil || acc {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	next := mustSubmit(t, r, sweepOn(sameRepo, "refine-sweep", 4), true)
	if next.Claim == nil {
		t.Error("failed のスイープに止められました")
	}
}
