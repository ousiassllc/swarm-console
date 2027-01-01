package tasktests_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// accepted: false のときは、そのペインを pane_close と同じ経路で閉じ、shell から 1 回だけ再送する。
// 再送が受理されたら作業中（failed にならない）。再送でも受理されなければ failed でペインを空きに戻し、それ以上は並べ直さない。
func TestNotAcceptedClosesAndResendsOnce(t *testing.T) {
	notAccepted := pane.DispatchResult{OK: false, State: agent.StateIdle, Sent: true}
	accepted := pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}

	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	e.Rec.Seq = []pane.DispatchResult{notAccepted, accepted}
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	if m["accepted"] != true || m["pane"] != "T1" || m["state"] != "working" || e.Rec.Count("%1") != 2 || strings.Join(e.Rec.Calls, ",") != "Close" {
		t.Fatalf("再送して受理 = %v 送信=%d Calls=%v", m, e.Rec.Count("%1"), e.Rec.Calls)
	}
	if e.Rec.LastRef.ID != "%1" || len(e.List(t)) != 0 {
		t.Errorf("close した先 = %+v, 一覧 = %v", e.Rec.LastRef, e.List(t))
	}

	e = taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	e.Rec.Seq = []pane.DispatchResult{notAccepted, notAccepted}
	m = e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	if m["accepted"] != false || m["state"] != "failed" || e.Rec.Count("%1") != 2 {
		t.Fatalf("再送も受理されない = %v 送信=%d", m, e.Rec.Count("%1"))
	}
	if g := e.Get(t, m["queue_id"].(string)); g["state"] != "failed" || g["reason"] != queue.ReasonNotAccepted {
		t.Errorf("failed の依頼 = %v", g)
	}
}

// 順番待ちの自動消化（autorun.Runner）は dispatch_task と同じ sendTask で送る。メモは送信後に保存する。
func TestRunnerSendsWaitingThroughSendTask(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	if m["state"] != "waiting" {
		t.Fatalf("待つはず: %v", m)
	}
	run := autorun.New(e.Queue, e.Reg, e.Tools.TaskSender(), queue.ClosePane(e.Rec), nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	e.Reg.SetState("%2", agent.StateIdle)
	run.Observe(e.Reg.Get())
	testutil.Eventually(t, "T2 へ送られる", func() bool { return e.Rec.Count("%2") == 1 })
	args := e.Rec.Last()
	if args.Agent != "omp" || !strings.Contains(args.Text, "/issue-sweep #172 #173") || args.Cwd != e.Cwd {
		t.Errorf("送った内容 = %+v", args)
	}
	testutil.Eventually(t, "メモが保存される", func() bool { n, ok := e.Notes.Get("%2"); return ok && n.Repo == "ousiassllc/swarm-console" })
	testutil.Eventually(t, "一覧から外れる", func() bool { return len(e.List(t)) == 0 })
	if e.Rec.Total() != 1 {
		t.Errorf("送信 %d 回", e.Rec.Total())
	}
}
