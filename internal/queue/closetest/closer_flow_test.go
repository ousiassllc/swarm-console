package closetest

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// 閉じている間、そのペインは予約中（closing）で、dispatch（ペイン指定）も順番待ちの流し込みも入れない。閉じたあとは空き（shell）になり、
// 順番待ちが流れる。重複キーは idle に戻った時点で外れているので、閉じたあとの同じ依頼は新しく受け付ける。
func TestAutoCloseReservesPaneThenQueueFlows(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	next := closerig.Entry("issue-sweep", 200)
	var guardErr error
	var waiting queue.Submission
	g.Cl.Hook = func(ref pane.Ref) {
		_, guardErr = g.Guard(context.Background(), ref)
		var err error
		waiting, err = g.Submit(context.Background(), next, true)
		if err != nil {
			t.Errorf("Submit: %v", err)
		}
	}
	snd := closerig.NewSender(g.Rig)
	run := autorun.New(g.Scheduler, g.Reg, snd.Send, g.Cl.Close, nil)
	g.IdleFor(t, queue.IdleConfirm)

	if g.Cl.Count() != 1 {
		t.Fatal("閉じていない")
	}
	if ae := apperr.As(guardErr); ae.Code != apperr.InvalidState || ae.Details["state"] != "closing" {
		t.Errorf("閉じている間の Guard = %v", guardErr)
	}
	if waiting.Claim != nil {
		t.Error("閉じている最中のペインに、順番待ちが流れ込んだ")
	}
	// 閉じ終わって予約が解けると、ランナーが待ちを T1 へ流す。
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	run.Observe(g.Reg.Get())
	call := testutil.Recv(t, snd.Got, "待ちが流れる")
	if call.Issue != 200 || call.Pos != closerig.ClosePane || call.PaneState != agent.StateShell {
		t.Fatalf("流れた = %+v", call)
	}
	// 閉じたあと、前の依頼と同じ依頼は、重複にならず受け付ける。
	if _, err := g.Submit(context.Background(), g.Entry, true); err != nil {
		t.Fatalf("閉じたあとの同じ依頼: %v", err)
	}
}

// Start のループ：スナップショットの観測（Observe）だけで動き、閉じ、終了で goroutine を残さない。
func TestAutoCloseRunsFromObservationsAndStops(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	ctx, cancel := context.WithCancel(context.Background())
	wait := g.Closer.Start(ctx)
	defer func() { cancel(); wait() }()
	for _, d := range []time.Duration{0, queue.IdleConfirm} {
		g.SetState(closerig.FinishedAt+d, agent.StateIdle)
		g.Closer.Observe(g.Reg.Get())
		if d == 0 {
			// 対象に移って数え始めたことを、queue.json で待つ。
			testutil.Eventually(t, "idle の数え始め", func() bool {
				b, _ := os.ReadFile(g.Path)
				return strings.Contains(string(b), `"closable": [`) && strings.Contains(string(b), "srv-1")
			})
		}
	}
	testutil.Eventually(t, "自動クローズされる", func() bool { return g.ClosedCount() == 1 })
	cancel()
	wait() // 戻れば goroutine は残っていない（-race で確かめる）
}
