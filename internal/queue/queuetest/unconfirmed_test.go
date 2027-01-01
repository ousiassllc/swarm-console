package queuetest

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
)

// undecided は T1 に 1 件を送り、受理を確かめきれず画面も読めなくなったところ（unknown）まで進める。
func undecided(t *testing.T) (*rig, queue.Submission) {
	t.Helper()
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	send := func(context.Context, queue.Claim) (bool, error) {
		r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateUnknown})
		return false, queue.ErrUnconfirmed
	}
	if ok, err := r.Run(context.Background(), *sub.Claim, send, nil); err != nil || !ok {
		t.Fatalf("Run = %v, %v（failed にしない）", ok, err)
	}
	return r, sub
}

func (r *rig) observe(st agent.State) *pane.Snapshot {
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": st})
	return r.Reg.get()
}

// 確かめきれない依頼は消えず、idle に戻ってもペインは空きにならない。確かめ直して送れていなければ、閉じて再送する（Issue #258）。
func TestUnconfirmedIsReconfirmedThenResent(t *testing.T) {
	r, sub := undecided(t)
	if got := r.Reconfirm(r.observe(agent.StateUnknown)); len(got) != 0 {
		t.Fatalf("読めないのに確かめ直す: %+v", got)
	}
	snap := r.observe(agent.StateIdle)
	if next := mustSubmit(t, r, entry("issue-sweep-x", 2), true); next.Claim != nil {
		t.Fatalf("残った指示のあるペインが空きになった: %+v", next.Claim)
	}
	claims := r.Reconfirm(snap)
	if len(claims) != 1 || !claims[0].Confirm || len(r.Reconfirm(snap)) != 0 {
		t.Fatalf("claims = %+v", claims)
	}
	var confirms []bool
	send := func(_ context.Context, c queue.Claim) (bool, error) {
		confirms = append(confirms, c.Confirm)
		return !c.Confirm, nil
	}
	closed := 0
	closePane := func(context.Context, pane.Ref) (pane.CloseResult, error) {
		closed++
		return pane.CloseResult{OK: true}, nil
	}
	if ok, err := r.Run(context.Background(), claims[0], send, closePane); err != nil || !ok {
		t.Fatalf("Run = %v, %v", ok, err)
	}
	if len(confirms) != 2 || !confirms[0] || confirms[1] || closed != 1 {
		t.Fatalf("confirms = %v, 閉じた = %d", confirms, closed)
	}
	if _, err := r.Get(sub.Entry.ID, all); err == nil {
		t.Fatal("再送が受理されたのに一覧に残る")
	}
}

// 再送もできなければ failed になり、queue.failed を出す。shell に戻った・まだ確かめられないときの扱いも決まる。
func TestUnconfirmedSettles(t *testing.T) {
	t.Run("送れていない", func(t *testing.T) {
		r, _ := undecided(t)
		c := r.Reconfirm(r.observe(agent.StateIdle))[0]
		no := func(context.Context, queue.Claim) (bool, error) { return false, nil }
		if ok, err := r.Run(context.Background(), c, no, nil); err != nil || ok {
			t.Fatalf("Run = %v, %v", ok, err)
		}
		if _, failed := r.Sink.counts(); failed != 1 {
			t.Fatalf("queue.failed = %d 件", failed)
		}
	})
	t.Run("shell に戻った", func(t *testing.T) {
		r, _ := undecided(t)
		got := r.Reconfirm(r.observe(agent.StateShell))
		if _, failed := r.Sink.counts(); len(got) != 0 || failed != 1 {
			t.Fatalf("claims = %v, queue.failed = %d 件", got, failed)
		}
	})
	t.Run("作業中", func(t *testing.T) {
		r, sub := undecided(t)
		r.Claimable(r.observe(agent.StateWorking))
		if _, err := r.Get(sub.Entry.ID, all); err == nil {
			t.Fatal("作業中と読めたのに受理済みにならない")
		}
		if _, failed := r.Sink.counts(); failed != 0 {
			t.Fatal("受理しているのに failed を出した")
		}
	})
	t.Run("まだ確かめられない", func(t *testing.T) {
		r, sub := undecided(t)
		snap := r.observe(agent.StateIdle)
		c := r.Reconfirm(snap)[0]
		busy := func(context.Context, queue.Claim) (bool, error) { return false, context.DeadlineExceeded }
		if _, err := r.Run(context.Background(), c, busy, nil); err != nil {
			t.Fatal(err)
		}
		if e, err := r.Get(sub.Entry.ID, all); err != nil || e.State != queue.StateStarting || len(r.Reconfirm(snap)) != 0 {
			t.Fatalf("entry = %+v, %v（starting のまま、次の観測まで待つ）", e.State, err)
		}
		if len(r.Reconfirm(r.observe(agent.StateIdle))) != 1 {
			t.Fatal("次の観測で確かめ直さない")
		}
	})
}

// 自動消化は、スナップショットで idle と読めた未確認の依頼を確かめ直す（待ちが無くても）。
func TestRunnerReconfirmsUnconfirmed(t *testing.T) {
	r, _ := undecided(t)
	r.observe(agent.StateIdle)
	got := make(chan queue.Claim, 1)
	send := func(_ context.Context, c queue.Claim) (bool, error) {
		got <- c
		return true, nil
	}
	runner := autorun.New(r.Scheduler, r.Reg, send, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := runner.Start(ctx)
	defer func() { cancel(); wait() }()
	select {
	case c := <-got:
		if !c.Confirm {
			t.Fatalf("貼り直した: %+v", c)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("確かめ直さない")
	}
}
