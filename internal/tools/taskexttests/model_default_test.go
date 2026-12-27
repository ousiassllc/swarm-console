package taskexttests_test

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// Issue #244: model・thinking は指定した分だけを順番待ちに保存し、流すときの起動とメモに使う（省略した分は omp の既定に任せる）。
func TestQueuedTaskKeepsOnlyGivenModelAndThinking(t *testing.T) {
	for _, tc := range []struct{ name, extra, model, thinking string }{
		{name: "省略"},
		{name: "null", extra: `,"model":null,"thinking":null`},
		{name: "model だけ", extra: `,"model":"anthropic/claude-opus-5-5"`, model: "anthropic/claude-opus-5-5"},
		{name: "thinking だけ", extra: `,"thinking":"xhigh"`, thinking: "xhigh"},
		{name: "両方", extra: `,"model":"m","thinking":"low"`, model: "m", thinking: "low"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, allWorking)
			m := e.must(t, "dispatch_task", e.task(`"skill":"bug-fix-wt","issues":[7]`+tc.extra))
			g := e.get(t, m["queue_id"].(string))
			for key, want := range map[string]string{"model": tc.model, "thinking": tc.thinking} {
				if v, ok := g[key]; ok != (want != "") || (ok && v != want) {
					t.Errorf("queue_get の %s = %v（有無 %v）, want %q", key, v, ok, want)
				}
			}
			run := autorun.New(e.Queue, e.reg, e.Tools.TaskSender(), queue.ClosePane(e.ops), nil)
			ctx, cancel := context.WithCancel(context.Background())
			wait := run.Start(ctx)
			t.Cleanup(func() { cancel(); wait() })
			e.reg.setState("%2", agent.StateShell)
			run.Observe(e.reg.get())
			testutil.Eventually(t, "一覧から外れる", func() bool { return len(e.list(t)) == 0 })
			if got := e.ops.last().Start; got != (agent.StartOptions{Model: tc.model, Thinking: tc.thinking}) {
				t.Errorf("起動の指定 = %+v", got)
			}
			if n, ok := e.Notes.Get("%2"); !ok || n.Model != tc.model || n.Thinking != tc.thinking {
				t.Errorf("メモ = %+v", n)
			}
		})
	}
}
