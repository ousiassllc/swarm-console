package taskexttests_test

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// 受理を確かめきれない依頼は失敗と扱わない（Issue #258）。ペインを閉じて再送せず、failed にもせず、accepted は null。
func TestUnknownAcceptanceIsNotTreatedAsFailure(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.ops.seq = []pane.DispatchResult{{State: agent.StateIdle, Unknown: true, Sent: true}}
	m := e.must(t, "dispatch_task", e.task(`"skill":"issue-sweep","issues":[1]`))
	if v, ok := m["accepted"]; !ok || v != nil {
		t.Fatalf("accepted は null のはず: %v", m)
	}
	if m["state"] != "idle" || e.ops.total() != 1 || len(e.ops.Calls) != 0 || len(e.list(t)) != 0 {
		t.Fatalf("m = %v, 送信=%d Calls=%v 一覧=%v", m, e.ops.total(), e.ops.Calls, e.list(t))
	}
}

// 確かめきれなくても送れていない根拠があれば、従来どおり閉じて再送し、駄目なら failed(not_accepted)。再送の回は指示を捨てさせる。
func TestUndeliveredIsResentThenFailed(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	stuck := pane.DispatchResult{State: agent.StateIdle, Unknown: true, NotDelivered: true, Sent: true}
	e.ops.seq = []pane.DispatchResult{stuck, stuck}
	e.ops.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	m := e.must(t, "dispatch_task", e.task(`"skill":"issue-sweep","issues":[1]`))
	if m["accepted"] != false || m["state"] != "failed" {
		t.Fatalf("m = %v", m)
	}
	list := e.list(t)
	if e.ops.total() != 2 || len(list) != 1 || e.must(t, "queue_get", `{"queue_id":"`+m["queue_id"].(string)+`"}`)["reason"] != "not_accepted" {
		t.Fatalf("送信=%d 一覧=%v", e.ops.total(), list)
	}
	if e.ops.calls[0].DiscardUndelivered || !e.ops.calls[1].DiscardUndelivered {
		t.Fatalf("DiscardUndelivered = %v, %v", e.ops.calls[0].DiscardUndelivered, e.ops.calls[1].DiscardUndelivered)
	}
}
