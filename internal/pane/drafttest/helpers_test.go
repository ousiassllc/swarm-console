// Package drafttest は、受理を確かめきれなかった指示（入力欄の下書き）の扱いを、フェイクの Tmux・Host・Adapter で確かめるテスト。
// 道具（fixture・run など）は opstest の複製（opstest はディレクトリの行数の上限のため、下書きの確かめをここへ分けた）。
package drafttest

import (
	"bytes"
	"log/slog"
	"runtime"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/ops"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

type fixture struct {
	env  *panetest.Env
	reg  *pane.SnapshotRegistry
	op   *ops.Operator
	logs *bytes.Buffer // Operator のログ。操作が終わってから（run が戻ってから）読む
}

// newFixtureWith は env を作ったあと、tune で設定やアダプタを替えてから Registry・Operator を作る。
func newFixtureWith(t *testing.T, tune func(*panetest.Env)) *fixture {
	t.Helper()
	env := panetest.NewEnv()
	if tune != nil {
		tune(env)
	}
	logs := &bytes.Buffer{}
	reg, err := pane.NewRegistry(pane.Deps{
		Cfg: env.Cfg, Tmux: env.Tmux, Host: env.Host, Adapters: env.Adapters,
		Notes: env.Notes, Clock: env.Clock, FS: env.FS,
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{env: env, reg: reg, op: ops.New(reg), logs: logs}
}

// single は 1 ペイン（%0・T1）だけを登録する。
func (f *fixture) single(screen string, argv []string) pane.Ref {
	f.env.Tmux.SetPanes(f.env.Pane("%0", 100, 0, 0, screen, argv))
	return pane.Ref{ID: "%0", Pos: "T1"}
}

// run は fn を別 goroutine で走らせ、fn が時計（After）で待つたびに Fake の時計を進める。
// fn が終わるまで繰り返す。固定の sleep は使わない。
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

func (f *fixture) countPastes() int {
	n := 0
	for _, o := range f.env.Tmux.Ops() {
		if o.Kind == "paste" {
			n++
		}
	}
	return n
}
