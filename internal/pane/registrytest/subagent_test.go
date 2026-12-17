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

// サブエージェントが走っていても、質問中（asking）・サブエージェントを持たないアダプタのペインの状態は変えない。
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

// runningSince は updated に最後の更新があった running のサブエージェント 1 件（Issue #222 の、更新が止まった running を見切る規則を確かめる）。
func runningSince(updated time.Time) []agent.Subagent {
	return []agent.Subagent{{ID: "A", Agent: "omp", State: agent.SubagentRunning, UpdatedAt: updated}}
}

// 上限（agent.SubagentStaleAfter）ちょうどまでは working、1 秒過ぎたら running と見なさず、本体の画面どおり idle に戻る。
func TestStaleRunningSubagentIsNotWorking(t *testing.T) {
	g := newLogRig(t)
	updated := g.env.Clock.Now()
	g.probe.SetSubagents(logPID, runningSince(updated))
	g.env.Clock.Advance(agent.SubagentStaleAfter - time.Second)
	if got := g.state(t); got != agent.StateWorking {
		t.Fatalf("上限の 1 秒前に %s, want working", got)
	}
	g.env.Clock.Advance(time.Second)
	if got := g.state(t); got != agent.StateWorking {
		t.Fatalf("上限ちょうどに %s, want working", got)
	}
	g.env.Clock.Advance(time.Second)
	if got := g.state(t); got != agent.StateIdle {
		t.Fatalf("上限を 1 秒過ぎたのに %s, want idle", got)
	}
	// 更新が戻れば、また working。
	g.probe.SetSubagents(logPID, runningSince(g.env.Clock.Now()))
	if got := g.state(t); got != agent.StateWorking {
		t.Fatalf("更新が戻ったのに %s, want working", got)
	}
}

// updated_at が更新され続けている running は、上限（45 分）をはるかに超えて走っても working のまま。
func TestUpdatingRunningSubagentStaysWorkingPastLimit(t *testing.T) {
	g := newLogRig(t)
	for waited := time.Duration(0); waited <= 3*agent.SubagentStaleAfter; waited += 10 * time.Minute {
		g.probe.SetSubagents(logPID, runningSince(g.env.Clock.Now()))
		g.env.Clock.Advance(10 * time.Minute)
		if got := g.state(t); got != agent.StateWorking {
			t.Fatalf("更新され続けているのに（%s 後）%s, want working", waited, got)
		}
	}
}

// 画面は作業中に見えるが、アダプタの WaitProbe（完了待ちの行）は当たらないペイン。running のサブエージェントがいれば、
// 画面が長く変わらなくても stalled にせず working。サブエージェントがいなければ、これまでどおり stalled。
func TestWorkingScreenWithoutWaitProbeIsWorkingWhileSubagentRuns(t *testing.T) {
	g := newLogRig(t)
	g.env.Tmux.SetScreen("%0", panetest.ScreenWorking("omp", "1", "調べている"))
	if got := g.state(t); got != agent.StateWorking {
		t.Fatalf("画面が作業中なのに %s, want working", got)
	}
	g.env.Clock.Advance(20 * time.Minute) // stalled_after（15 分）を過ぎても画面は同じ
	if got := g.state(t); got != agent.StateStalled {
		t.Fatalf("サブエージェントが無く 20 分画面が変わらないのに %s, want stalled", got)
	}
	for range 8 {
		g.probe.SetSubagents(logPID, runningSince(g.env.Clock.Now()))
		g.env.Clock.Advance(5 * time.Minute)
		if got := g.state(t); got != agent.StateWorking {
			t.Fatalf("running のサブエージェントがいるのに %s, want working", got)
		}
	}
}
