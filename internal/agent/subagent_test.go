package agent_test

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Subagent.Running の境目（Issue #222）。running だけが対象で、updated_at が上限ちょうどまでは running、それを過ぎたら running と見なさない。
func TestSubagentRunningBoundary(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		state agent.SubagentState
		age   time.Duration
		want  bool
	}{
		{"更新直後", agent.SubagentRunning, 0, true},
		{"上限の 1 ナノ秒前", agent.SubagentRunning, agent.SubagentStaleAfter - time.Nanosecond, true},
		{"上限ちょうど", agent.SubagentRunning, agent.SubagentStaleAfter, true},
		{"上限の 1 ナノ秒後", agent.SubagentRunning, agent.SubagentStaleAfter + time.Nanosecond, false},
		{"何時間も更新が無い", agent.SubagentRunning, 5 * time.Hour, false},
		{"終わったものは数えない", agent.SubagentDone, 0, false},
		{"止まったものは数えない", agent.SubagentStopped, 0, false},
	} {
		s := agent.Subagent{State: c.state, UpdatedAt: now.Add(-c.age)}
		if got := s.Running(now); got != c.want {
			t.Errorf("%s: Running = %v, want %v", c.name, got, c.want)
		}
	}
	// 1 件でも動いていれば true。古い running があっても、更新が続く running が別にあれば true。
	stale := agent.Subagent{State: agent.SubagentRunning, UpdatedAt: now.Add(-time.Hour)}
	fresh := agent.Subagent{State: agent.SubagentRunning, UpdatedAt: now}
	if agent.AnyRunning([]agent.Subagent{stale}, now) || !agent.AnyRunning([]agent.Subagent{stale, fresh}, now) || agent.AnyRunning(nil, now) {
		t.Error("AnyRunning が古い running の数え方を誤った")
	}
}
