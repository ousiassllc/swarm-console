package taskexttests_test

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// 前のスイープの .sweep/（started_at が受理の 1 分より前）は、新しいスイープの状態として返さない（found:false）。
// started_at が受理の 1 分前以後なら返す。受理していない（starting・failed）依頼は .sweep/ があっても found:false。
func TestSweepStatusIgnoresLeftoverFromPreviousSweep(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	now := e.Clock.Now().UTC()
	old := now.Add(-2 * time.Minute).Format(time.RFC3339)
	initSweepRepo(t, e, map[string]string{"state.json": `{"phase":"terminal","started_at":"` + old + `"}`})
	id := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))["queue_id"].(string)
	if m, err := e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, id); err != nil || m["found"] != false {
		t.Errorf("前のスイープの残り = %v, %v", m, err)
	}
	fresh := now.Add(-30 * time.Second).Format(time.RFC3339)
	initSweepRepo(t, e, map[string]string{"state.json": `{"phase":"iterating","started_at":"` + fresh + `"}`})
	if m, err := e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, id); err != nil || m["found"] != true || m["phase"] != "iterating" {
		t.Errorf("新しいスイープ = %v, %v", m, err)
	}
}
