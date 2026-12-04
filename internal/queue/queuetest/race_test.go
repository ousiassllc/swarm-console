package queuetest

import (
	"context"
	"sync"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// 同時の Submit でも、空きペイン 1 つに流れる依頼は 1 件だけ。残りは順番待ち（-race で競合も確かめる）。
func TestConcurrentSubmitNeverSharesAPane(t *testing.T) {
	free := map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateShell, "B3": agent.StateIdle}
	r := newRig(t, free)
	const n = 24
	var wg sync.WaitGroup
	var mu sync.Mutex
	claimed := map[string]int{}
	waiting := 0
	start := make(chan struct{})
	for i := 1; i <= n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			sub, err := r.Submit(context.Background(), entry("issue-sweep", i), true)
			if err != nil {
				t.Errorf("Submit(%d): %v", i, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if sub.Claim == nil {
				waiting++
				return
			}
			claimed[sub.Claim.Ref.Pos]++
		}()
	}
	close(start)
	wg.Wait()
	if len(claimed) != len(free) || waiting != n-len(free) {
		t.Fatalf("流れたペイン = %v, 待ち = %d", claimed, waiting)
	}
	for pos, c := range claimed {
		if c != 1 {
			t.Errorf("%s に %d 件流れました", pos, c)
		}
	}
}

// dispatch（Guard）と dispatch_task（Submit）が同じ空きペインを同時に取りに来ても、どちらか一方だけが取る。
func TestConcurrentGuardAndSubmitExclusive(t *testing.T) {
	for range 50 {
		r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
		var wg sync.WaitGroup
		var guarded, claimed bool
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, err := r.Guard(context.Background(), pane.Ref{ID: "%1", Pos: "T1"})
			guarded = err == nil
			if err != nil && codeOf(err) != apperr.InvalidState {
				t.Errorf("Guard: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			sub, err := r.Submit(context.Background(), entry("issue-sweep", 1), true)
			claimed = err == nil && sub.Claim != nil
		}()
		close(start)
		wg.Wait()
		if guarded == claimed {
			t.Fatalf("guard=%v claimed=%v（どちらか一方だけが取るはず）", guarded, claimed)
		}
	}
}

// dispatch_task がスナップショットを取ってからロックを取るまでの間に、手の dispatch が同じ空きペインへ送り終えても（予約が解けても）、
// その古いスナップショットでペインを選ばない（取り直す）。手の dispatch は受理済みの記録に残らないので、前は同じペインへ二重に送っていた。
func TestSubmitRetakesSnapshotAfterManualDispatch(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	ref := pane.Ref{ID: "%1", Pos: "T1"}
	r.Reg.afterRefresh = func() {
		release, err := r.Guard(context.Background(), ref)
		if err != nil {
			t.Errorf("Guard: %v", err)
			return
		}
		r.Reg.set(t0, map[string]agent.State{"T1": agent.StateWorking}) // 送って受理された
		release()
	}
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if sub.Claim != nil {
		t.Fatalf("手の dispatch が送ったペインを予約した: %+v", sub.Claim.Ref)
	}
	if l := r.List(all); len(l) != 1 || l[0].State != queue.StateWaiting {
		t.Fatalf("一覧 = %+v", l)
	}
}
