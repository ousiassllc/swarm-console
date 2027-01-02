package tasktests_test

import (
	"strconv"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// Issue #198: 通知先は、依頼の notify_id → トークンの通知先 → デフォルト（空）の順に受付時に決まり、順番待ちの依頼が持ち続ける。
func TestWaitingTaskNotifyIDPriority(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	requested, owned := notifyAdd(t, e, "requested"), notifyAdd(t, e, "owned")
	withNotify := auth.Client{Name: "bot", Scope: auth.ScopeOps, NotifyID: owned}
	cases := []struct {
		name, extra string
		client      auth.Client
		want        string
	}{
		{"依頼の指定", `,"notify_id":"` + requested + `"`, withNotify, requested},
		{"省略はトークンの通知先", "", withNotify, owned},
		{"null はトークンの通知先", `,"notify_id":null`, withNotify, owned},
		{"空はトークンの通知先", `,"notify_id":""`, withNotify, owned},
		{"どちらも無ければデフォルト", "", taskenv.OpsClient, ""},
	}
	ids := make([]string, len(cases))
	for i, c := range cases {
		args := e.Task(`"skill":"issue-sweep","issues":[` + strconv.Itoa(i+1) + `]` + c.extra)
		if _, err := e.CallAs(t, c.client, toolkit.EndpointOps, "dispatch_task", args); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		list := e.List(t)
		ids[i], _ = list[len(list)-1]["queue_id"].(string)
	}
	for i, c := range cases {
		got, err := e.Queue.Get(ids[i], func(string) bool { return true })
		if err != nil || got.NotifyID != c.want {
			t.Errorf("%s: NotifyID = %q (%v), want %q", c.name, got.NotifyID, err, c.want)
		}
	}
}

// トークンの通知先がマスターから消えていても依頼は受け付け、デフォルトの送り先にする。
func TestDispatchTaskRemovedTokenNotifyFallsBack(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	id := notifyAdd(t, e, "gone")
	e.Must(t, "notify_remove", `{"id":"`+id+`"}`)
	c := auth.Client{Name: "bot", Scope: auth.ScopeOps, NotifyID: id}
	if _, err := e.CallAs(t, c, toolkit.EndpointOps, "dispatch_task", e.Task(taskenv.SweepArgs)); err != nil {
		t.Fatal(err)
	}
	if got := notifyTo(t, e, "%1"); got != "" {
		t.Errorf("notify_to = %q", got)
	}
}
