package queuetest

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/store"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// accepted: false → ペインを閉じて 1 回だけ再送。再送が受理されれば作業中（failed にならない）。
// 再送の回数は、閉じる前に保存する（そのとき再起動しても戻らない）。再送は閉じた shell から起動して送る。
func TestResendOnceAfterClose(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	s := newSender(r, false, true)
	c := &closer{rig: r}
	var persisted int
	c.hook = func(pane.Ref) { // 閉じる最中に再起動したと見立て、同じファイルを別の Scheduler で開く
		l := r.restartFrom(t).List(all)
		persisted = l[0].Resends
	}
	acc, err := r.Run(context.Background(), *sub.Claim, s.send, c.close)
	if err != nil || !acc {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	if persisted != 1 {
		t.Errorf("閉じる前に保存された再送の回数 = %d", persisted)
	}
	calls := s.snapshot()
	if len(calls) != 2 || calls[0].PaneState != agent.StateIdle || calls[1].PaneState != agent.StateShell || c.count() != 1 {
		t.Fatalf("送信 = %+v, close = %d", calls, c.count())
	}
	if l := r.List(all); len(l) != 0 {
		t.Errorf("受理されたのに一覧に残っています: %+v", l)
	}
	if started, failed := r.Sink.counts(); started != 1 || failed != 0 {
		t.Errorf("started=%d failed=%d（再送で流れ始めは増えない）", started, failed)
	}
}

// 再送も受理されなければ failed（ペインを空きに戻し、次の待ちが流れる）。同じ依頼を並べ直さず、送信は 2 回まで。
func TestResendFailsThenFailedAndNextFlows(t *testing.T) {
	r := newRig(t, nil)
	a := mustSubmit(t, r, entry("issue-sweep", 1), true)
	mustSubmit(t, r, entry("issue-sweep", 2), true)
	s := newSender(r, false, false) // 1 件目は 2 回とも受理されない。3 回目（2 件目）は受理
	c := &closer{rig: r}
	run, _ := startRunner(t, r, s, c)
	r.free(run, map[string]agent.State{"T1": agent.StateIdle})
	calls := recvCalls(t, s, 3)
	if calls[0].Issue != 1 || calls[1].Issue != 1 || calls[2].Issue != 2 || calls[2].Pos != "T1" {
		t.Fatalf("送信の順 = %+v", calls)
	}
	// 1 件目の閉じたペイン（shell）が空きに戻り、2 件目が流れた。
	testutil.Eventually(t, "failed と受理が出そろう", func() bool {
		l := r.List(all)
		return len(l) == 1 && l[0].State == queue.StateFailed
	})
	l := r.List(all)
	if l[0].ID != a.Entry.ID || l[0].Reason != queue.ReasonNotAccepted || l[0].Resends != 1 || c.count() != 1 {
		t.Errorf("failed の依頼 = %+v, close = %d", l[0], c.count())
	}
	if len(r.Sink.failed) != 1 || r.Sink.failed[0].QueueID != a.Entry.ID || r.Sink.failed[0].Pane != "T1" || r.Sink.failed[0].Reason != queue.ReasonNotAccepted {
		t.Errorf("queue.failed = %+v", r.Sink.failed)
	}
	if n := len(s.snapshot()); n != 3 {
		t.Errorf("送信 %d 回（並べ直さない）", n)
	}
	// failed は 7 日、重複として残る（並べ直せない）。
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("failed の再提出: %v", err)
	}
}

// 再送の前にペインを閉じられなければ、再送せず failed（close_failed）。
func TestResendCloseFailureFails(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	s := newSender(r, false)
	c := &closer{rig: r, err: apperr.New(apperr.ExitTimeout)}
	acc, err := r.Run(context.Background(), *sub.Claim, s.send, c.close)
	if acc || err != nil {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	l := r.List(all)
	if len(l) != 1 || l[0].State != queue.StateFailed || l[0].Reason != queue.ReasonCloseFailed || len(s.snapshot()) != 1 {
		t.Fatalf("一覧 = %+v, 送信 = %d", l, len(s.snapshot()))
	}
}

// 閉じようとしたらペインがもう作業中だった（受理が画面に出るのが遅れていた）→ 重ねて送らず、受理として扱う。
func TestResendSkippedWhenPaneIsWorkingLate(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	s := newSender(r, false)
	c := &closer{rig: r, err: apperr.New(apperr.InvalidState, "pane", "T1", "state", string(agent.StateWorking))}
	acc, err := r.Run(context.Background(), *sub.Claim, s.send, c.close)
	if !acc || err != nil || len(s.snapshot()) != 1 {
		t.Fatalf("accepted=%v err=%v 送信=%d", acc, err, len(s.snapshot()))
	}
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateWorking})
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest || detail(t, err, "state") != "working" {
		t.Errorf("作業中の重複: %v", err)
	}
	if _, failed := r.Sink.counts(); failed != 0 {
		t.Errorf("failed = %d", failed)
	}
}

// 保存された再送の回数は再起動で戻らない: すでに 1 回再送した依頼は、受理されなければペインを閉じずに failed。
func TestResendCountSurvivesRestart(t *testing.T) {
	r := newRig(t, nil)
	mustSubmit(t, r, entry("issue-sweep", 1), true)
	raw, err := os.ReadFile(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["entries"].([]any)[0].(map[string]any)["resends"] = 1
	patched, _ := json.Marshal(doc)
	if err := os.WriteFile(r.Path, patched, 0o600); err != nil {
		t.Fatal(err)
	}
	r.reopen(t)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateIdle})
	claim, err := r.ClaimNext(context.Background())
	if err != nil || claim == nil || claim.Entry.Resends != 1 {
		t.Fatalf("claim = %+v %v", claim, err)
	}
	s := newSender(r, false)
	c := &closer{rig: r}
	if acc, err := r.Run(context.Background(), *claim, s.send, c.close); acc || err != nil {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	if c.count() != 0 || len(s.snapshot()) != 1 {
		t.Errorf("close=%d 送信=%d（2 回目の再送はしない）", c.count(), len(s.snapshot()))
	}
	if l := r.List(all); len(l) != 1 || l[0].Reason != queue.ReasonNotAccepted || l[0].Resends != 1 {
		t.Errorf("一覧 = %+v", l)
	}
}

// 送るときの「送り始めた」を保存できなければ、送らずに waiting へ戻す（再起動で二重に送らないため）。
func TestRunRequeuesWhenSendingMarkCannotBeSaved(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	failWrites := false
	s2, err := queue.New(queue.Options{Path: r.Path, Clock: r.Clk, Panes: r.Reg, Events: r.Sink, Write: func(path string, data []byte, perm os.FileMode) error {
		if failWrites {
			return os.ErrPermission
		}
		return store.WriteFileAtomic(path, data, perm)
	}})
	if err != nil {
		t.Fatal(err)
	}
	r.Scheduler = s2
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	s := newSender(r)
	failWrites = true
	if _, err := r.Run(context.Background(), *sub.Claim, s.send, nil); err == nil {
		t.Fatal("保存できないのに送りました")
	}
	failWrites = false
	if n := len(s.snapshot()); n != 0 {
		t.Fatalf("送信 %d 回", n)
	}
	if l := r.List(all); len(l) != 1 || l[0].State != queue.StateWaiting || l[0].Pane != "" || l[0].SendingAt != nil {
		t.Fatalf("一覧 = %+v", l)
	}
	if claim, err := r.ClaimNext(context.Background()); err != nil || claim == nil {
		t.Errorf("もう一度流せるはず: %v %v", claim, err)
	}
}
