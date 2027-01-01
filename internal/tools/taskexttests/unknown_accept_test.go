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
