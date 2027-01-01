// Package askscrolltest は、画面に収まらない omp の html フォームへの回答（ask_pick）と、途中で断ったときの戻しを擬似端末で確かめる（Issue #257）。
// 道具（fixture・run・askForm など）は askformtest の複製（ディレクトリの行数の上限のため、ここへ分けた）。
package askscrolltest

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	_ "github.com/ousiassllc/swarm-console/internal/agent/omp"
	"github.com/ousiassllc/swarm-console/internal/agent/omp/transcript"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/ops"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

type fixture struct {
	env *panetest.Env
	reg *pane.SnapshotRegistry
	op  *ops.Operator
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := panetest.NewEnv()
	reg, err := pane.NewRegistry(pane.Deps{
		Cfg: env.Cfg, Tmux: env.Tmux, Host: env.Host, Adapters: env.Adapters,
		Notes: env.Notes, Clock: env.Clock, FS: env.FS,
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{env: env, reg: reg, op: ops.New(reg)}
}

// single は 1 ペイン（%0・T1）だけを登録する。
func (f *fixture) single(screen string, argv []string) pane.Ref {
	f.env.Tmux.SetPanes(f.env.Pane("%0", 100, 0, 0, screen, argv))
	return pane.Ref{ID: "%0", Pos: "T1"}
}

// run は fn を別 goroutine で走らせ、fn が時計（After）で待つたびに Fake の時計を進める。fn が終わるまで繰り返す。
func run[T any](t *testing.T, clk *clock.Fake, fn func() (T, error)) (T, error) {
	t.Helper()
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := fn()
		ch <- result{v, err}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case r := <-ch:
			return r.v, r.err
		default:
		}
		if clk.Waiters() > 0 {
			clk.Advance(100 * time.Millisecond)
		} else {
			runtime.Gosched()
		}
		if time.Now().After(deadline) {
			t.Fatal("操作が終わりません")
		}
	}
}

func opStrings(f *fixture) []string { return f.env.Tmux.OpStrings() }

func screenOf(t *testing.T, file string) string {
	t.Helper()
	return strings.Join(agent.SampleLines(agenttest.Text(t, "omp", file)), "\n")
}

// inlineAdapter は omp のアダプタに、会話の記録から読んだ全問（agent.AskForm）を足したもの。束縛（agent.FormBinder）は本物に任せる。
type inlineAdapter struct {
	agent.Adapter
	form []agent.FormQuestion
}

func (a inlineAdapter) AskForm(int) ([]agent.FormQuestion, bool) { return a.form, true }

func (a inlineAdapter) BindForm(f []agent.FormQuestion) agent.Adapter {
	return a.Adapter.(agent.FormBinder).BindForm(f)
}

// askForm は ask の html を、実機と同じ読み方で全問にする。
func askForm(t *testing.T, fieldsets ...string) []agent.FormQuestion {
	t.Helper()
	args, err := json.Marshal(map[string]string{"html": "<form>" + strings.Join(fieldsets, "") + "</form>"})
	if err != nil {
		t.Fatal(err)
	}
	return transcript.Form(transcript.ParseAsk(args))
}

func fieldset(legend, kind string, labels ...string) string {
	var b strings.Builder
	b.WriteString("<fieldset><legend>" + legend + "</legend>")
	for _, l := range labels {
		checked := ""
		if rest, ok := strings.CutPrefix(l, "*"); ok {
			l, checked = rest, " checked"
		}
		b.WriteString(`<label><input type="` + kind + `" name="` + legend + `"` + checked + `> ` + l + `</label>`)
	}
	return b.String() + "</fieldset>"
}

func inlineFixture(t *testing.T, form []agent.FormQuestion, screen string) (*fixture, pane.Ref) {
	t.Helper()
	f := newFixture(t)
	f.env.Adapters["omp"] = inlineAdapter{Adapter: agenttest.New(t, "omp"), form: form}
	return f, f.single(screen, []string{"omp"})
}
