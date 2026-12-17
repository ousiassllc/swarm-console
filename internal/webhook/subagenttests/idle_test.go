// Package subagenttests は、omp のサブエージェントが running の間の pane.idle_report（Issue #222）を、
// 実際の SnapshotRegistry（Observer は Notifier）と httptest の受け手で確かめる。
package subagenttests

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

const ompPID = 101 // env.Pane("%0", 100, ...) の omp のプロセス（シェルが 100、その子が 101）

type rig struct {
	t     *testing.T
	env   *panetest.Env
	probe *panetest.ProbeAdapter
	reg   *pane.SnapshotRegistry
	dir   string
	posts atomic.Int32
}

func newRig(t *testing.T) *rig {
	t.Helper()
	g := &rig{t: t, dir: t.TempDir()}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		g.posts.Add(1)
	}))
	t.Cleanup(srv.Close)
	n, err := webhook.New(webhook.Options{
		Config: config.Webhook{
			URL: config.Secret(srv.URL + "/KEY-S"), Secret: config.Secret("KEY-S"), Token: config.Secret("TOK-S"),
			MaxAttempts: 3, RetryInterval: 30 * time.Second, Timeout: 5 * time.Second,
		},
		ReportDir: filepath.Join(g.dir, "reports"), StatePath: filepath.Join(g.dir, "webhook-state.json"), Version: "test",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sleep:  func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	wait := n.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })

	g.env = panetest.NewEnv()
	g.env.Cfg.ReportDir = filepath.Join(g.dir, "reports")
	g.probe = panetest.NewProbeAdapter("omp")
	g.env.Adapters["omp"] = g.probe
	g.env.Tmux.SetPanes(g.env.Pane("%0", 100, 0, 0, panetest.ScreenIdle("omp"), []string{"omp"})) // 本体は入力待ち
	g.reg, err = pane.NewRegistry(pane.Deps{
		Cfg: g.env.Cfg, Tmux: g.env.Tmux, Host: g.env.Host, Adapters: g.env.Adapters, Notes: g.env.Notes,
		Clock: g.env.Clock, Observer: n,
	})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// see は時計を d 進めてスナップショットを作り、ペインの状態を返す（Observer の判定は取得の完了前に済む）。
func (g *rig) see(d time.Duration) agent.State {
	g.t.Helper()
	g.env.Clock.Advance(d)
	snap, err := g.reg.Refresh(context.Background())
	if err != nil {
		g.t.Fatal(err)
	}
	return snap.Panes[0].State
}

func (g *rig) writeReport() {
	g.t.Helper()
	dir := filepath.Join(g.dir, "reports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "T1.md"), []byte("done\n"), 0o600); err != nil {
		g.t.Fatal(err)
	}
}

func sub(state agent.SubagentState) []agent.Subagent {
	return []agent.Subagent{{ID: "Review", Agent: "omp", Name: "Review", State: state}}
}

// サブエージェントが running の間は、本体が入力待ちで最終報告があっても pane.idle_report を送らない。
// 全部終わって idle に戻ったら、その回の pane.idle_report が 1 回だけ届く。
func TestNoIdleReportWhileSubagentRuns(t *testing.T) {
	g := newRig(t)
	g.env.Tmux.SetScreen("%0", panetest.ScreenWorking("omp", "1", "サブエージェントを呼ぶ"))
	if got := g.see(time.Second); got != agent.StateWorking { // 本体が作業中。回が始まる
		t.Fatalf("本体が作業中なのに %s, want working", got)
	}
	g.probe.SetSubagents(ompPID, sub(agent.SubagentRunning))
	g.writeReport() // 本体が最終報告を書いて入力待ちに戻ったが、サブエージェントはまだ走っている
	g.env.Tmux.SetScreen("%0", panetest.ScreenIdle("omp"))
	for range 30 {
		if got := g.see(30 * time.Second); got != agent.StateWorking {
			t.Fatalf("サブエージェントが running の間に %s, want working", got)
		}
	}
	if n := g.posts.Load(); n != 0 {
		t.Fatalf("サブエージェントが走っている間に pane.idle_report を %d 回送った", n)
	}

	g.probe.SetSubagents(ompPID, sub(agent.SubagentDone))
	if got := g.see(5 * time.Second); got != agent.StateIdle {
		t.Fatalf("サブエージェントが全部終わったのに %s, want idle", got)
	}
	testutil.Eventually(t, "終わったあとの pane.idle_report が届く", func() bool { g.see(5 * time.Second); return g.posts.Load() >= 1 })
	for range 5 {
		g.see(5 * time.Second)
	}
	if n := g.posts.Load(); n != 1 {
		t.Fatalf("POST = %d 回, want 1", n)
	}
}

// running のまま updated_at が上限（agent.SubagentStaleAfter）を超えて更新されないサブエージェントは、running と見なさない。
// working が外れて本体の状態（idle）に戻り、止まっていた回の pane.idle_report が 1 回だけ届く（それまでは送らない）。
func TestIdleReportSentWhenRunningSubagentGoesStale(t *testing.T) {
	g := newRig(t)
	g.env.Tmux.SetScreen("%0", panetest.ScreenWorking("omp", "1", "サブエージェントを呼ぶ"))
	if got := g.see(time.Second); got != agent.StateWorking { // 本体が作業中。回が始まる
		t.Fatalf("本体が作業中なのに %s, want working", got)
	}
	stuck := []agent.Subagent{{ID: "Review", Agent: "omp", Name: "Review", State: agent.SubagentRunning, UpdatedAt: g.env.Clock.Now()}}
	g.probe.SetSubagents(ompPID, stuck) // この 1 回きりで、このあとは更新されない
	g.writeReport()
	g.env.Tmux.SetScreen("%0", panetest.ScreenIdle("omp"))
	for waited := time.Duration(0); waited < agent.SubagentStaleAfter; waited += 5 * time.Minute {
		if got := g.see(5 * time.Minute); got != agent.StateWorking {
			t.Fatalf("更新が止まって %s（上限以内）で %s, want working", waited+5*time.Minute, got)
		}
	}
	if n := g.posts.Load(); n != 0 {
		t.Fatalf("上限以内に pane.idle_report を %d 回送った", n)
	}

	if got := g.see(time.Second); got != agent.StateIdle {
		t.Fatalf("上限を過ぎたのに %s, want idle", got)
	}
	testutil.Eventually(t, "上限を過ぎたあとの pane.idle_report が届く", func() bool { g.see(5 * time.Second); return g.posts.Load() >= 1 })
	for range 5 {
		g.see(5 * time.Second)
	}
	if n := g.posts.Load(); n != 1 {
		t.Fatalf("POST = %d 回, want 1", n)
	}
}
