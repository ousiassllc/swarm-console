// Package taskexttests は dispatch_task の拡張（スイープは同じ repo で 1 本ずつ・plugin_dir・sweep_status・pane_reserve・issues の無い bug-fix-wt。Issue #199・#200・#203・#234・#240）を
// MCP ハンドラ経由で確かめる。env の組み方は internal/tools/tasktests と同じ（Fake の Ops が受理すると、そのペインを working にする）。
package taskexttests_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

var opsClient = auth.Client{Name: "tester", Scope: auth.ScopeOps}

// reg は状態を書き換えられる pane.Registry。
type reg struct {
	mu   sync.Mutex
	snap *pane.Snapshot
}

var _ pane.Registry = (*reg)(nil)

func (r *reg) Current(context.Context) (*pane.Snapshot, error) { return r.get(), nil }
func (r *reg) Refresh(context.Context) (*pane.Snapshot, error) { return r.get(), nil }
func (r *reg) Tail(context.Context, pane.Ref, int, bool) (pane.Tail, error) {
	return pane.Tail{}, nil
}
func (r *reg) Card(context.Context, pane.Ref) (*agent.Card, error) { return nil, nil }

func (r *reg) get() *pane.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snap
}

// edit は全ペインに f を当てた新しいスナップショットに差し替える。
func (r *reg) edit(f func(next *pane.Snapshot)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.Panes = append([]pane.PaneState(nil), r.snap.Panes...)
	f(&next)
	r.snap = &next
}

func (r *reg) setState(id string, st agent.State) {
	r.edit(func(s *pane.Snapshot) {
		for i := range s.Panes {
			if s.Panes[i].ID == id {
				s.Panes[i].State = st
			}
		}
	})
}

// rec は pane.Ops のうち Dispatch だけを記録し、受理されたペインを working にする。
type rec struct {
	toolstest.Ops
	reg *reg

	mu      sync.Mutex
	calls   []pane.DispatchArgs
	seq     []pane.DispatchResult // 先頭から 1 回ずつ返す（尽きたら受理）
	onClose func()                // 閉じる直前に呼ぶ
}

func (r *rec) Dispatch(_ context.Context, ref pane.Ref, a pane.DispatchArgs) (pane.DispatchResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, a)
	res := pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	if len(r.seq) > 0 {
		res, r.seq = r.seq[0], r.seq[1:]
	}
	r.mu.Unlock()
	if res.Accepted {
		r.reg.setState(ref.ID, agent.StateWorking)
	}
	return res, nil
}

func (r *rec) Close(ctx context.Context, ref pane.Ref) (pane.CloseResult, error) {
	if r.onClose != nil {
		r.onClose()
	}
	return r.Ops.Close(ctx, ref)
}

func (r *rec) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *rec) last() pane.DispatchArgs {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[len(r.calls)-1]
}

// env は 8 ペイン（T1..T4・B1..B4）を持つ Fixture。states に無い位置は working。
type env struct {
	*toolstest.Fixture
	reg *reg
	ops *rec
	cwd string
}

var allWorking = map[string]agent.State{}

func allFree() map[string]agent.State {
	return map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateShell, "B1": agent.StateIdle}
}

func newEnv(t *testing.T, states map[string]agent.State) *env {
	t.Helper()
	f := toolstest.New(t)
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	base := toolstest.DefaultSnapshot()
	base.Panes = nil
	id := 1
	for _, row := range []string{"T", "B"} {
		for col := 1; col <= 4; col++ {
			pos := row + string(rune('0'+col))
			st, ok := states[pos]
			if !ok {
				st = agent.StateWorking
			}
			ag := "omp"
			if st == agent.StateShell {
				ag = ""
			}
			base.Panes = append(base.Panes, pane.PaneState{
				ID: "%" + string(rune('0'+id)), Pos: pos, Session: "0", Top: (id - 1) / 4 * 20, Left: (id - 1) % 4 * 40,
				Agent: ag, State: st, Title: "agent: " + pos,
			})
			id++
		}
	}
	r := &reg{snap: base}
	ops := &rec{reg: r}
	f.Deps.Profiles, f.Deps.Registry, f.Deps.Ops = prof, r, ops
	if f.Queue, err = queue.New(queue.Options{Path: f.QueuePath, Clock: f.Clock, Panes: r}); err != nil {
		t.Fatal(err)
	}
	f.Deps.Queue = f.Queue
	if f.Tools, err = tools.New(f.Deps); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(f.Root, "repo")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	if cwd, err = filepath.EvalSymlinks(cwd); err != nil {
		t.Fatal(err)
	}
	r.edit(func(s *pane.Snapshot) { // idle のペインは、いまの作業フォルダが依頼の cwd と同じときだけ空き
		for i := range s.Panes {
			s.Panes[i].Cwd = cwd
		}
	})
	return &env{Fixture: f, reg: r, ops: ops, cwd: cwd}
}

func (e *env) callAs(t *testing.T, c auth.Client, endpoint, name, args string) (string, error) {
	t.Helper()
	tool, ok := e.Tools.Lookup(endpoint, name)
	if !ok {
		t.Fatalf("%s に %s がありません", endpoint, name)
	}
	res, err := tool.Handler(context.Background(), c, json.RawMessage(args))
	return res.Text, err
}

func (e *env) call(t *testing.T, name, args string) (string, error) {
	t.Helper()
	return e.callAs(t, opsClient, toolkit.EndpointOps, name, args)
}

func (e *env) must(t *testing.T, name, args string) map[string]any {
	t.Helper()
	text, err := e.call(t, name, args)
	if err != nil {
		t.Fatalf("%s(%s): %v", name, args, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("%s の返り値が JSON ではありません: %q", name, text)
	}
	return m
}

// wantErr は err が code の *apperr.Error であることを確かめ、details を返す。
func wantErr(t *testing.T, err error, code apperr.Code) map[string]any {
	t.Helper()
	if err == nil {
		t.Fatalf("エラー %s を期待しましたが成功しました", code)
	}
	e := apperr.As(err)
	if e.Code != code {
		t.Fatalf("エラーコード = %s, want %s (%v)", e.Code, code, err)
	}
	return e.Details
}

// task は dispatch_task の引数 JSON（repo・agent・cwd 込み）。extra は {"key":value,...} の中身。同じキーは後ろが勝つ。
func (e *env) task(extra string) string {
	cwd, _ := json.Marshal(e.cwd)
	s := `{"repo":"ousiassllc/swarm-console","agent":"omp","cwd":` + string(cwd)
	if extra != "" {
		s += "," + extra
	}
	return s + "}"
}

func (e *env) list(t *testing.T) []map[string]any {
	t.Helper()
	text, err := e.callAs(t, opsClient, toolkit.EndpointReport, "queue_list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Queue []map[string]any `json:"queue"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out.Queue
}

func (e *env) get(t *testing.T, id string) map[string]any {
	t.Helper()
	text, err := e.callAs(t, opsClient, toolkit.EndpointReport, "queue_get", `{"queue_id":"`+id+`"}`)
	if err != nil {
		t.Fatalf("queue_get(%s): %v", id, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return m
}
