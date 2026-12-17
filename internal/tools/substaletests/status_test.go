// Package substaletests は、panes_status の state が、更新が止まった running のサブエージェント（Issue #222）を数えないことを確かめる。
package substaletests

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

const ompPID = 1000

// probeAdapter は agent.SubagentProbe を実装するアダプタ（agent.Adapter は埋め込むだけ。omp のペインは読むだけで、画面は読まない）。
type probeAdapter struct {
	agent.Adapter
	subs []agent.Subagent
}

func (a probeAdapter) Subagents(int, time.Time) []agent.Subagent { return a.subs }

// T1 を pid 付きの omp にし、running の 1 件（最後の更新が updated）を持たせて panes_status を呼び、T1 の state と本文を返す。
func statusWith(t *testing.T, updated time.Time) (state, text string) {
	t.Helper()
	f := toolstest.New(t)
	for i := range f.Registry.Snap.Panes {
		if p := &f.Registry.Snap.Panes[i]; p.Pos == "T1" {
			p.AgentPID = ompPID
		}
	}
	subs := []agent.Subagent{{ID: "Review", Agent: "omp", Name: "Review", State: agent.SubagentRunning, UpdatedAt: updated}}
	f.Deps.Adapters = map[string]agent.Adapter{"omp": probeAdapter{subs: subs}}
	var err error
	if f.Tools, err = tools.New(f.Deps); err != nil {
		t.Fatal(err)
	}
	tool, ok := f.Tools.Lookup(toolkit.EndpointOps, "panes_status")
	if !ok {
		t.Fatal("panes_status がありません")
	}
	res, err := tool.Handler(context.Background(), auth.Client{Name: "tester", Scope: auth.ScopeOps}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Panes []struct {
			Pos   string `json:"pos"`
			State string `json:"state"`
		} `json:"panes"`
	}
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range out.Panes {
		if p.Pos == "T1" {
			return p.State, res.Text
		}
	}
	t.Fatal("T1 がありません")
	return "", ""
}

// running でも最後の更新が上限（agent.SubagentStaleAfter）を超えて古いものは数えない。上限ちょうどまでは working、
// 1 秒過ぎたらスナップショットの状態（idle）。subagents[] の state は、ちょうどまでは running、過ぎたら stopped（Issue #222）。
func TestPanesStatusIgnoresStaleRunningSubagent(t *testing.T) {
	for _, c := range []struct {
		name    string
		age     time.Duration
		want    string
		wantSub string
	}{
		{"上限ちょうど", agent.SubagentStaleAfter, "working", "running"},
		{"上限を 1 秒過ぎた", agent.SubagentStaleAfter + time.Second, "idle", "stopped"},
	} {
		state, text := statusWith(t, toolstest.At.Add(-c.age))
		if state != c.want {
			t.Errorf("%s: T1 の state = %s, want %s", c.name, state, c.want)
		}
		if !strings.Contains(text, `"state":"`+c.wantSub+`"`) {
			t.Errorf("%s: subagents[] の state が %s ではない: %s", c.name, c.wantSub, text)
		}
	}
}
