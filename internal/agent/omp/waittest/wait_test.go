package waittest

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	_ "github.com/ousiassllc/swarm-console/internal/agent/omp"
)

// Issue #218：最後の本文の行が `▸ wait: Waiting for subagents` なら待機中とみなす。
func TestWaitingFromScreen(t *testing.T) {
	a, ok := agenttest.New(t, "omp").(agent.WaitProbe)
	if !ok {
		t.Fatal("omp のアダプタが agent.WaitProbe を実装していません")
	}
	const status = "\ue0b6 \u283c 2s \ue0b1 devbox"
	with := func(body ...string) agent.Screen {
		return agent.NewScreen(append(append([]string{" Please review."}, body...), status, "╰─"))
	}
	for _, tc := range []struct {
		name string
		s    agent.Screen
		want bool
	}{
		{"実画面（working-wait-subagents.txt）", agenttest.Load(t, "omp-wait", "working-wait-subagents.txt"), true},
		{"間に空行と活動行があっても最後の本文の行", with("▸ wait: Waiting for subagents", "", "  \U000f12b7 Working…"), true},
		{"記号なし", with("wait: Waiting for subagents"), true},
		{"待機の行のあとに本文が続けば当たらない", with("▸ wait: Waiting for subagents", "", " Subagent reported back."), false},
		{"待機の行が無い作業中の画面", agenttest.Load(t, "omp", "working.txt"), false},
		{"本文中の wait の言及は当たらない", with(" I will call wait: later"), false},
		{"待機の行だけでステータス行が無い", agent.NewScreen([]string{"▸ wait: Waiting for subagents"}), false},
	} {
		if got := a.Waiting(tc.s); got != tc.want {
			t.Errorf("%s: Waiting = %v, want %v", tc.name, got, tc.want)
		}
	}
}
