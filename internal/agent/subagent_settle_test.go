package agent_test

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// SettleStale: 上限を過ぎた running だけを stopped（Elapsed は開始から最後の更新まで）にする。ちょうど・0 の時刻・running 以外・元の一覧は変えない。
func TestSettleStale(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	start := now.Add(-3 * time.Hour)
	mk := func(id string, st agent.SubagentState, updated time.Time) agent.Subagent {
		return agent.Subagent{ID: id, State: st, StartedAt: start, UpdatedAt: updated, Elapsed: now.Sub(start)}
	}
	in := []agent.Subagent{
		mk("stale", agent.SubagentRunning, now.Add(-agent.SubagentStaleAfter-time.Nanosecond)),
		mk("edge", agent.SubagentRunning, now.Add(-agent.SubagentStaleAfter)),
		mk("fresh", agent.SubagentRunning, now.Add(-time.Minute)),
		mk("zero", agent.SubagentRunning, time.Time{}),
		mk("done", agent.SubagentDone, now.Add(-2*agent.SubagentStaleAfter)),
	}
	got := agent.SettleStale(in, now)
	want := map[string]agent.SubagentState{
		"stale": agent.SubagentStopped, "edge": agent.SubagentRunning, "fresh": agent.SubagentRunning,
		"zero": agent.SubagentRunning, "done": agent.SubagentDone,
	}
	for _, s := range got {
		if s.State != want[s.ID] {
			t.Errorf("%s: state = %s, want %s", s.ID, s.State, want[s.ID])
		}
	}
	if d := got[0].Elapsed; d != in[0].UpdatedAt.Sub(start) {
		t.Errorf("stale の Elapsed = %s, want 開始から最後の更新まで", d)
	}
	if in[0].State != agent.SubagentRunning || in[0].Elapsed != now.Sub(start) {
		t.Error("渡した一覧を書き換えた")
	}
	if got := agent.SettleStale(in[1:], now); &got[0] != &in[1] {
		t.Error("止まったものが無いのにコピーした")
	}
}
