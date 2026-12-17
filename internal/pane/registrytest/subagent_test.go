package registrytest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// Issue #222: サブエージェントが 1 つでも running の omp ペインは、本体の画面が入力待ちでも working と読む。
// running が 0 件になれば、本体の画面どおり（idle）に戻る。

func subs(states ...agent.SubagentState) []agent.Subagent {
	out := make([]agent.Subagent, len(states))
	for i, s := range states {
		out[i] = agent.Subagent{ID: string(rune('A' + i)), Agent: "omp", State: s}
	}
	return out
}

// 確かめ方 1: サブエージェントが running なら、本体が入力待ちでも working（長く画面が変わらなくても stalled にしない）。
func TestPaneIsWorkingWhileSubagentRuns(t *testing.T) {
	g := newLogRig(t)
	if got := g.state(t); got != agent.StateIdle {
		t.Fatalf("サブエージェントが無いとき %s, want idle", got)
	}
	g.probe.SetSubagents(logPID, subs(agent.SubagentDone, agent.SubagentRunning))
	for waited := time.Duration(0); waited < 40*time.Minute; waited += 5 * time.Minute {
		g.env.Clock.Advance(5 * time.Minute)
		if got := g.state(t); got != agent.StateWorking {
			t.Fatalf("running が 1 つあるのに（%s 後）%s, want working", waited, got)
		}
	}
}

// 確かめ方 2: running が 0 件になったら（終わった・止まった）idle に戻る。running 以外の状態だけでは working にしない。
func TestPaneGoesIdleWhenNoSubagentRuns(t *testing.T) {
	g := newLogRig(t)
	g.probe.SetSubagents(logPID, subs(agent.SubagentRunning))
	if got := g.state(t); got != agent.StateWorking {
		t.Fatalf("running のとき %s, want working", got)
	}
	for _, rest := range [][]agent.SubagentState{
		{agent.SubagentDone}, {agent.SubagentAborted, agent.SubagentError}, {agent.SubagentStopped, agent.SubagentDone}, nil,
	} {
		g.probe.SetSubagents(logPID, subs(rest...))
		if got := g.state(t); got != agent.StateIdle {
			t.Fatalf("サブエージェントの状態 %v で %s, want idle", rest, got)
		}
		g.probe.SetSubagents(logPID, subs(agent.SubagentRunning))
		if got := g.state(t); got != agent.StateWorking {
			t.Fatalf("running に戻したのに %s, want working", got)
		}
	}
}

// サブエージェントが走っていても、質問中（asking）・シェル（shell）・サブエージェントを持たないアダプタのペインの状態は変えない。
func TestSubagentDoesNotChangeOtherStates(t *testing.T) {
	g := newLogRig(t)
	g.probe.SetSubagents(logPID, subs(agent.SubagentRunning))
	g.env.Tmux.SetScreen("%0", panetest.ScreenAsk("omp", "どうする？", 1, false, "a", "b"))
	if got := g.state(t); got != agent.StateAsking {
		t.Fatalf("質問中に %s, want asking", got)
	}
	g.env.Tmux.SetScreen("%0", panetest.ScreenIdle("omp"))
	g.env.Adapters["omp"] = panetest.FakeAdapter{AgentName: "omp"} // SubagentProbe を持たないアダプタ（claude と同じ）
	r := newTestRegistry(t, g.env)
	if got := byID(t, mustRefresh(t, r), "%0").State; got != agent.StateIdle {
		t.Fatalf("サブエージェントを持たないアダプタで %s, want idle", got)
	}
}
