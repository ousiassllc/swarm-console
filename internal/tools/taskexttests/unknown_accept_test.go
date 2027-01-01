package taskexttests_test

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// 受理を確かめきれない依頼は失敗と扱わない（Issue #258）。ペインを閉じて再送せず、failed にもせず、accepted は null。
func TestUnknownAcceptanceIsNotTreatedAsFailure(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.Seq = []pane.DispatchResult{{State: agent.StateIdle, Unknown: true, Sent: true}}
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))
	if v, ok := m["accepted"]; !ok || v != nil {
		t.Fatalf("accepted は null のはず: %v", m)
	}
	if m["state"] != "idle" || e.Rec.Total() != 1 || len(e.Rec.Calls) != 0 || len(e.List(t)) != 0 {
		t.Fatalf("m = %v, 送信=%d Calls=%v 一覧=%v", m, e.Rec.Total(), e.Rec.Calls, e.List(t))
	}
}

// 確かめきれなくても送れていない根拠があれば、従来どおり閉じて再送し、駄目なら failed(not_accepted)。再送の回は指示を捨てさせる。
func TestUndeliveredIsResentThenFailed(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	stuck := pane.DispatchResult{State: agent.StateIdle, Unknown: true, NotDelivered: true, Sent: true}
	e.Rec.Seq = []pane.DispatchResult{stuck, stuck}
	e.Rec.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))
	if m["accepted"] != false || m["state"] != "failed" {
		t.Fatalf("m = %v", m)
	}
	list := e.List(t)
	if e.Rec.Total() != 2 || len(list) != 1 || e.Must(t, "queue_get", `{"queue_id":"`+m["queue_id"].(string)+`"}`)["reason"] != "not_accepted" {
		t.Fatalf("送信=%d 一覧=%v", e.Rec.Total(), list)
	}
	if e.Rec.Args[0].DiscardUndelivered || !e.Rec.Args[1].DiscardUndelivered {
		t.Fatalf("DiscardUndelivered = %v, %v", e.Rec.Args[0].DiscardUndelivered, e.Rec.Args[1].DiscardUndelivered)
	}
}

// 画面が読めず決められない依頼は、受理済みにも failed にもせず starting のまま持つ。応答は accepted: null。
// 読めたら貼り直さずに確かめ直し（Confirm）、送れていなければ閉じて再送する。
func TestUndecidedStaysStartingUntilReconfirmed(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.Seq = []pane.DispatchResult{{State: agent.StateUnknown, Unknown: true, Sent: true}}
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))
	if v, ok := m["accepted"]; !ok || v != nil || m["state"] != "unknown" {
		t.Fatalf("m = %v", m)
	}
	if got := e.Must(t, "queue_get", `{"queue_id":"`+m["queue_id"].(string)+`"}`); got["state"] != "starting" {
		t.Fatalf("queue_get = %v", got)
	}
}
