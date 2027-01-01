package taskexttests_test

import (
	"encoding/json"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

const reserveTask = `"skill":"issue-sweep","issues":[172,173],"base":"main"`

// panesReserved は panes_status の panes から、位置 → pane オブジェクトを返す。
func (e *env) panesReserved(t *testing.T) map[string]map[string]any {
	t.Helper()
	text, err := e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Panes []map[string]any `json:"panes"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	byPos := map[string]map[string]any{}
	for _, p := range out.Panes {
		byPos[p["pos"].(string)] = p
	}
	return byPos
}

// Issue #234: pane_reserve は {ok, pane, reserved} を返し、panes_status の reserved は専用のときだけ true（専用でなければキーなし）。
func TestPaneReserveSetsAndPanesStatusShowsIt(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateShell})
	if m := e.Must(t, "pane_reserve", `{"pane":"T1","reserved":true}`); m["ok"] != true || m["pane"] != "T1" || m["reserved"] != true || len(m) != 3 {
		t.Fatalf("pane_reserve = %v", m)
	}
	ps := e.panesReserved(t)
	if ps["T1"]["reserved"] != true {
		t.Errorf("T1 = %v, want reserved: true", ps["T1"])
	}
	if _, ok := ps["T2"]["reserved"]; ok {
		t.Errorf("専用でない T2 に reserved のキーがあります: %v", ps["T2"])
	}
	// tmux ID でも指定でき、外すとキーごと消える。
	if m := e.Must(t, "pane_reserve", `{"pane":"%1","reserved":false}`); m["ok"] != true || m["reserved"] != false {
		t.Fatalf("pane_reserve(false) = %v", m)
	}
	if _, ok := e.panesReserved(t)["T1"]["reserved"]; ok {
		t.Error("外したのに reserved のキーが残っています")
	}
}

func TestPaneReserveErrors(t *testing.T) {
	e := newEnv(t, nil)
	_, err := e.Call(t, "pane_reserve", `{"pane":"T9","reserved":true}`)
	taskenv.WantErr(t, err, apperr.PaneNotFound)
	_, err = e.Call(t, "pane_reserve", `{"pane":"T1"}`)
	if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "reserved" {
		t.Errorf("details = %v", d)
	}
	_, err = e.Call(t, "pane_reserve", `{"pane":"T1","reserved":"yes"}`)
	taskenv.WantErr(t, err, apperr.InvalidArgs)
}

// 専用のペインには、wait の有無によらず dispatch_task の依頼が流れない。wait: false は空きが無いときと同じ no_free_pane、
// wait: true は順番待ち。専用を外すと待っていた依頼が流れる（Runner の自動消化は ClaimNext で行う）。
func TestDispatchTaskSkipsReservedPane(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateIdle})
	e.Must(t, "pane_reserve", `{"pane":"T1","reserved":true}`)
	e.Must(t, "pane_reserve", `{"pane":"T2","reserved":true}`)

	_, err := e.Call(t, "dispatch_task", e.Task(reserveTask+`,"wait":false`))
	taskenv.WantErr(t, err, apperr.NoFreePane)
	m := e.Must(t, "dispatch_task", e.Task(reserveTask))
	if m["state"] != "waiting" || m["queue_id"] == nil {
		t.Fatalf("wait: true の応答 = %v, want waiting", m)
	}
	if e.Rec.Total() != 0 {
		t.Fatalf("専用のペインへ %d 回送りました", e.Rec.Total())
	}

	// 専用を外すと、待っていた依頼が流れる。
	e.Must(t, "pane_reserve", `{"pane":"T1","reserved":false}`)
	c, err := e.Queue.ClaimNext(t.Context())
	if err != nil || c == nil || c.Ref.Pos != "T1" {
		t.Fatalf("ClaimNext = %+v, %v; 待っていた依頼が T1 へ流れません", c, err)
	}
}

// 利用者が位置を指定して行う操作（dispatch・send_text・pane_tail）は、専用のペインにもこれまでどおりできる。
func TestReservedPaneStillAcceptsManualOperations(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Must(t, "pane_reserve", `{"pane":"T1","reserved":true}`)
	if m := e.Must(t, "dispatch", `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`); m["accepted"] != true {
		t.Fatalf("dispatch = %v", m)
	}
	if e.Rec.Total() != 1 {
		t.Fatalf("専用のペインへの dispatch が送られていません")
	}
	if _, err := e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "pane_tail", `{"pane":"T1"}`); err != nil {
		t.Fatalf("pane_tail: %v", err)
	}
}

// 指定が無いときは、これまでどおり T1 から順に空きへ流れる。
func TestNoReservedPaneKeepsDispatchOrder(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateShell})
	if m := e.Must(t, "dispatch_task", e.Task(reserveTask)); m["pane"] != "T1" {
		t.Fatalf("dispatch_task = %v, want T1", m)
	}
	for pos, p := range e.panesReserved(t) {
		if _, ok := p["reserved"]; ok {
			t.Errorf("%s に reserved があります", pos)
		}
	}
}
