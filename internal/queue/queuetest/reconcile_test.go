package queuetest

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// restartFrom は今の queue.json のコピーを別の Scheduler で開く（再起動の見立て。元の Scheduler はそのまま残してよい）。
func (r *rig) restartFrom(t *testing.T) *rig {
	t.Helper()
	raw, err := os.ReadFile(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "queue.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil { //nolint:gosec // テストの一時フォルダの中のコピー
		t.Fatal(err)
	}
	n := &rig{Reg: r.Reg, Clk: r.Clk, Path: path, Sink: &sink{}}
	s, err := queue.New(queue.Options{Path: path, Clock: n.Clk, Panes: n.Reg, Events: n.Sink})
	if err != nil {
		t.Fatal(err)
	}
	n.Scheduler = s
	return n
}

// sending は 1 件を T1 に予約して「送っている最中」にし、その状態の queue.json を再起動で開いた rig を返す。
func sending(t *testing.T) (restarted *rig, id string) {
	t.Helper()
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	entered, gate := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = r.Run(context.Background(), *sub.Claim, func(context.Context, queue.Claim) (bool, error) {
			close(entered)
			<-gate
			return true, nil
		}, nil)
	})
	t.Cleanup(func() { close(gate); wg.Wait() })
	testutil.Recv(t, entered, "送信の開始")
	return r.restartFrom(t), sub.Entry.ID
}

// 再起動のとき、予約しただけで送り始めていない starting は waiting に戻る（何も送っていない）。
func TestReconcileUnsentStartingBecomesWaiting(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true) // 予約しただけ（Run しない）
	n := r.restartFrom(t)
	if err := n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	l := n.List(all)
	if len(l) != 1 || l[0].ID != sub.Entry.ID || l[0].State != queue.StateWaiting || l[0].Pane != "" {
		t.Fatalf("一覧 = %+v", l)
	}
	if _, failed := n.Sink.counts(); failed != 0 {
		t.Errorf("failed = %d", failed)
	}
	if claim, err := n.ClaimNext(context.Background()); err != nil || claim == nil || claim.Ref.Pos != "T1" {
		t.Errorf("もう一度流せるはず: %+v %v", claim, err)
	}
}

// 送り始めていて、ペインが作業中（working・asking・stalled）なら受理として扱う（一覧から外れ、重複のキーが残る。再送しない）。
func TestReconcileSendingAndPaneBusyIsAccepted(t *testing.T) {
	for _, st := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(st), func(t *testing.T) {
			n, id := sending(t)
			n.Reg.set(n.Clk.Now(), map[string]agent.State{"T1": st})
			if err := n.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if l := n.List(all); len(l) != 0 {
				t.Fatalf("一覧 = %+v", l)
			}
			_, err := n.Submit(context.Background(), entry("issue-sweep", 1), true)
			if codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != id || detail(t, err, "state") != "working" || detail(t, err, "pane") != "T1" {
				t.Errorf("重複 = %v", err)
			}
			if _, failed := n.Sink.counts(); failed != 0 {
				t.Errorf("failed = %d", failed)
			}
		})
	}
}

// 送り始めていて、ペインが作業中でない（idle・shell・unknown・消えた）→ 送ったか分からないので、送り直さず failed（interrupted）。
// ペインは空きに戻り、次の依頼が流れる。再起動のあとに予約した依頼には触れない。
func TestReconcileSendingAndPaneNotBusyFails(t *testing.T) {
	cases := map[string]func(n *rig){
		"idle":    func(n *rig) { n.Reg.set(n.Clk.Now(), map[string]agent.State{"T1": agent.StateIdle}) },
		"shell":   func(n *rig) { n.Reg.set(n.Clk.Now(), map[string]agent.State{"T1": agent.StateShell}) },
		"unknown": func(n *rig) { n.Reg.set(n.Clk.Now(), map[string]agent.State{"T1": agent.StateUnknown}) },
		"gone": func(n *rig) {
			next := *n.Reg.get()
			next.Panes = next.Panes[1:]
			n.Reg.mu.Lock()
			n.Reg.snap = &next
			n.Reg.mu.Unlock()
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			n, id := sending(t)
			setup(n)
			var later *queue.Submission
			if name != "gone" { // 再起動のあとに T2 へ予約した依頼
				n.Reg.set(n.Clk.Now(), map[string]agent.State{"T2": agent.StateIdle})
				sub := mustSubmit(t, n, entry("issue-sweep", 2), true)
				later = &sub
			}
			if err := n.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			l := n.List(all)
			if len(l) == 0 || l[0].ID != id || l[0].State != queue.StateFailed || l[0].Reason != queue.ReasonInterrupted {
				t.Fatalf("一覧 = %+v", l)
			}
			if len(n.Sink.failed) != 1 || n.Sink.failed[0].QueueID != id || n.Sink.failed[0].Pane != "T1" || n.Sink.failed[0].Reason != queue.ReasonInterrupted {
				t.Errorf("queue.failed = %+v", n.Sink.failed)
			}
			if later != nil && (len(l) != 2 || l[1].ID != later.Entry.ID || l[1].State != queue.StateStarting) {
				t.Errorf("再起動のあとの依頼が変わりました: %+v", l)
			}
			// 二度目の Reconcile は何もしない（failed を重ねない）。
			if err := n.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, failed := n.Sink.counts(); failed != 1 {
				t.Errorf("failed = %d", failed)
			}
		})
	}
}

// ランナーは起動時に Reconcile してから流す。送り始めていなかった starting は waiting に戻り、そのまま流れる。
func TestRunnerReconcilesAtStart(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	n := r.restartFrom(t)
	s := newSender(n)
	startRunner(t, n, s, nil)
	if c := recvCalls(t, s, 1)[0]; c.ID != sub.Entry.ID || c.Pos != "T1" {
		t.Fatalf("送信 = %+v", c)
	}
}
