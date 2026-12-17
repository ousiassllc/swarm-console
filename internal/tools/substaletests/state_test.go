package substaletests

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

// nowAdapter は agent.SubagentProbe を実装するアダプタ。呼ばれた時刻 now から subs を作って返す（更新が続くサブエージェントを作るため）。
type nowAdapter struct {
	agent.Adapter
	subs func(now time.Time) []agent.Subagent
}

func (a nowAdapter) Subagents(_ int, now time.Time) []agent.Subagent { return a.subs(now) }

// pane は panes_status の T1 の state と、subagents[] の Review の state。
type pane struct{ State, Sub string }

// subsFn が返す一覧を T1（pid 付きの omp）に持たせた Fixture。
func fixtureWith(t *testing.T, subsFn func(now time.Time) []agent.Subagent) *toolstest.Fixture {
	t.Helper()
	f := toolstest.New(t)
	for i := range f.Registry.Snap.Panes {
		if p := &f.Registry.Snap.Panes[i]; p.Pos == "T1" {
			p.AgentPID = ompPID
		}
	}
	f.Deps.Adapters = map[string]agent.Adapter{"omp": nowAdapter{subs: subsFn}}
	var err error
	if f.Tools, err = tools.New(f.Deps); err != nil {
		t.Fatal(err)
	}
	return f
}

func statusOf(t *testing.T, f *toolstest.Fixture) pane {
	t.Helper()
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
			Pos       string `json:"pos"`
			State     string `json:"state"`
			Subagents []struct {
				ID    string `json:"id"`
				State string `json:"state"`
			} `json:"subagents"`
		} `json:"panes"`
	}
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range out.Panes {
		if p.Pos != "T1" {
			continue
		}
		if len(p.Subagents) != 1 || p.Subagents[0].ID != "Review" {
			t.Fatalf("T1 の subagents = %+v", p.Subagents)
		}
		return pane{State: p.State, Sub: p.Subagents[0].State}
	}
	t.Fatal("T1 がありません")
	return pane{}
}

func running(started, updated time.Time) []agent.Subagent {
	return []agent.Subagent{{ID: "Review", Agent: "omp", Name: "Review", State: agent.SubagentRunning, StartedAt: started, UpdatedAt: updated}}
}

// 上限（agent.SubagentStaleAfter）を過ぎると subagents[].state は stopped。過ぎる前（1 ナノ秒前・ちょうど）は running のまま。
// ペインの state は、running が残れば working、止まったら本体の画面（idle）。
func TestPanesStatusSubagentStateAtLimit(t *testing.T) {
	for _, c := range []struct {
		name string
		age  time.Duration
		want pane
	}{
		{"上限の 1 ナノ秒前", agent.SubagentStaleAfter - time.Nanosecond, pane{"working", "running"}},
		{"上限ちょうど", agent.SubagentStaleAfter, pane{"working", "running"}},
		{"上限の 1 ナノ秒後", agent.SubagentStaleAfter + time.Nanosecond, pane{"idle", "stopped"}},
		{"上限を大きく過ぎた", 3 * agent.SubagentStaleAfter, pane{"idle", "stopped"}},
	} {
		f := fixtureWith(t, func(now time.Time) []agent.Subagent { return running(now.Add(-c.age-time.Hour), now.Add(-c.age)) })
		if got := statusOf(t, f); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// 更新が続く（最後の更新が 1 分前の）running は、開始から上限の 3 倍の時間が経っても running、ペインは working のまま。
func TestPanesStatusSubagentKeepsRunningWhileUpdated(t *testing.T) {
	var start time.Time
	f := fixtureWith(t, func(now time.Time) []agent.Subagent { return running(start, now.Add(-time.Minute)) })
	start = f.Clock.Now()
	for elapsed := time.Duration(0); elapsed <= 3*agent.SubagentStaleAfter; elapsed += 10 * time.Minute {
		if got, want := statusOf(t, f), (pane{"working", "running"}); got != want {
			t.Fatalf("開始から %s 後: %+v, want %+v", elapsed, got, want)
		}
		f.Clock.Advance(10 * time.Minute)
	}
}

// UpdatedAt がゼロの running は古さを決められないので、いつまでも running のまま（stopped にしない）。ペインは working。
func TestPanesStatusSubagentZeroUpdatedAtStaysRunning(t *testing.T) {
	f := fixtureWith(t, func(time.Time) []agent.Subagent { return running(time.Time{}, time.Time{}) })
	for range 2 {
		if got, want := statusOf(t, f), (pane{"working", "running"}); got != want {
			t.Fatalf("%+v, want %+v", got, want)
		}
		f.Clock.Advance(3 * agent.SubagentStaleAfter)
	}
}
