package tasktests_test

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

const manualArgs = `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`

// Issue #180 追加の決定 A: dispatch は autoclose を持たない。渡されたら（true でも false でも）invalid_args で、何も送らない。
func TestDispatchRejectsAutoclose(t *testing.T) {
	for _, v := range []string{"true", "false"} {
		e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
		_, err := e.Call(t, "dispatch", `{"pane":"T1","agent":"omp","profile":"sweep","task":"x","autoclose":`+v+`}`)
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "autoclose" {
			t.Fatalf("autoclose: %s の details = %v", v, d)
		}
		if e.Rec.Total() != 0 {
			t.Fatalf("autoclose: %s で送った", v)
		}
	}
}

// Issue #180 追加の決定 B: [ops] manual_dispatch_clients にないクライアントの dispatch は manual_dispatch_forbidden（dispatch_task を案内）で、
// 何も送らない。キーが無い（nil）ときは全員に許す。空の配列はだれにも許さない。dispatch_task は設定によらず呼べる。
func TestManualDispatchClients(t *testing.T) {
	boss := auth.Client{Name: "boss", Scope: auth.ScopeOps}
	for _, tc := range []struct {
		name    string
		clients []string
		client  auth.Client
		allowed bool
	}{
		{"キーなしは全員", nil, taskenv.OpsClient, true},
		{"一覧にある", []string{"boss"}, boss, true},
		{"一覧にない", []string{"boss"}, taskenv.OpsClient, false},
		{"空の配列はだれも", []string{}, boss, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
			e.Cfg.Ops = config.Ops{ManualDispatchClients: tc.clients}
			_, err := e.CallAs(t, tc.client, toolkit.EndpointOps, "dispatch", manualArgs)
			if tc.allowed {
				if err != nil || e.Rec.Total() != 1 {
					t.Fatalf("dispatch = %v（送信 %d 回）", err, e.Rec.Total())
				}
				return
			}
			if d := taskenv.WantErr(t, err, apperr.ManualDispatchForbidden); d["use"] != "dispatch_task" {
				t.Fatalf("details = %v", d)
			}
			if e.Rec.Total() != 0 {
				t.Fatal("断ったのに送った")
			}
			if _, ok := e.Notes.Get("%1"); ok {
				t.Fatal("断ったのにメモを書いた")
			}
			// 同じクライアントでも dispatch_task は呼べる。
			if _, err := e.CallAs(t, tc.client, toolkit.EndpointOps, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`)); err != nil {
				t.Fatalf("dispatch_task = %v", err)
			}
		})
	}
}
