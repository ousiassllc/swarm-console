package omp

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
)

// 自動クローズ（Issue #177）：画面にバックグラウンドのジョブを待つ行があれば、ジョブありとみなす。
func TestBackgroundJobsFromScreen(t *testing.T) {
	a := agenttest.New(t, "omp").(agent.JobProbe)
	lines := func(extra ...string) agent.Screen {
		return agent.NewScreen(append([]string{"╭─ 作業", "done"}, extra...))
	}
	for _, tc := range []struct {
		name string
		s    agent.Screen
		want bool
	}{
		{"実画面（working-todo.txt）", agenttest.Load(t, "omp", "working-todo.txt"), true},
		{"1 件", lines("\uf129 waiting on 1 job"), true},
		{"複数", lines("\uf129 waiting on 3 jobs"), true},
		{"サービス", lines("\uf129 waiting on 2 services"), true},
		{"ジョブの完了待ち", lines("Waiting for background job bg_1"), true},
		{"待つのをやめたあとも 1 件動いている", lines("Stopped waiting \u00b7 1 background job still running (/jobs)"), true},
		{"待つのをやめたあとも複数動いている", lines("Stopped waiting \u00b7 3 background jobs still running (/jobs)"), true},
		{"完了したジョブの行は当たらない", lines("\uf00c Background job completed [bash] bg_1 (25m)"), false},
		{"ジョブなしの idle", agenttest.Load(t, "omp", "idle.txt"), false},
		{"数の無い文は当たらない", lines("waiting on the user"), false},
		{"空", agent.NewScreen(nil), false},
	} {
		if got := a.BackgroundJobs(tc.s); got != tc.want {
			t.Errorf("%s: BackgroundJobs = %v, want %v", tc.name, got, tc.want)
		}
	}
}
