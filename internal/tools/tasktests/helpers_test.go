// Package tasktests は dispatch_task・queue_list・queue_get・queue_cancel と、dispatch との共通ロック（Issue #177）のテスト。
package tasktests_test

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

// reg は状態を書き換えられる pane.Registry（Ops の送信が受理されたら、その pane を working にする本物らしい動き）。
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

// setState は id のペインの状態を変えた新しいスナップショットに差し替える。
func (r *reg) setState(id string, st agent.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.Panes = append([]pane.PaneState(nil), r.snap.Panes...)
	for i := range next.Panes {
		if next.Panes[i].ID == id {
			next.Panes[i].State = st
		}
	}
	r.snap = &next
}

// setCwd は全ペインの作業フォルダを cwd にした新しいスナップショットに差し替える。
func (r *reg) setCwd(cwd string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.Panes = append([]pane.PaneState(nil), r.snap.Panes...)
	for i := range next.Panes {
		next.Panes[i].Cwd = cwd
	}
	r.snap = &next
}

// setPaneCwd は id のペインの作業フォルダだけを変えた新しいスナップショットに差し替える。
func (r *reg) setPaneCwd(id, cwd string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.Panes = append([]pane.PaneState(nil), r.snap.Panes...)
	for i := range next.Panes {
		if next.Panes[i].ID == id {
			next.Panes[i].Cwd = cwd
		}
	}
	r.snap = &next
}

// rec は pane.Ops のうち Dispatch だけを記録する（ペインごとの回数と引数）。同時に呼ばれても安全。
type rec struct {
	toolstest.Ops
	reg *reg

	mu      sync.Mutex
	byID    map[string]int
	calls   []pane.DispatchArgs
	res     pane.DispatchResult
	seq     []pane.DispatchResult // 先頭から 1 回ずつ使う（尽きたら res）
	err     error
	entered chan string   // nil でなければ、Dispatch に入ったペイン ID を送る
	gate    chan struct{} // nil でなければ、閉じられるまで Dispatch を終えない
}

func (r *rec) Dispatch(_ context.Context, ref pane.Ref, a pane.DispatchArgs) (pane.DispatchResult, error) {
	r.mu.Lock()
	if r.byID == nil {
		r.byID = map[string]int{}
	}
	r.byID[ref.ID]++
	r.calls = append(r.calls, a)
	res, err, entered, gate := r.res, r.err, r.entered, r.gate
	if len(r.seq) > 0 {
		res, r.seq = r.seq[0], r.seq[1:]
	}
	r.mu.Unlock()
	if entered != nil {
		entered <- ref.ID
	}
	if gate != nil {
		<-gate
	}
	if err == nil && res.Accepted {
		r.reg.setState(ref.ID, agent.StateWorking)
	}
	return res, err
}

func (r *rec) count(id string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byID[id]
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

func newEnv(t *testing.T, states map[string]agent.State) *env {
	t.Helper()
	f := toolstest.New(t)
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	r := &reg{snap: snapshot(states)}
	ops := &rec{reg: r, res: pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}}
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
	r.setCwd(cwd) // idle のペインは、いまの作業フォルダが依頼の cwd と同じときだけ空き
	return &env{Fixture: f, reg: r, ops: ops, cwd: cwd}
}

func snapshot(states map[string]agent.State) *pane.Snapshot {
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
	return base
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

// task は dispatch_task の引数 JSON（repo・agent・cwd 込み）。extra は {"key":value,...} の中身（先頭にカンマなし）。
func (e *env) task(extra string) string {
	cwd, _ := json.Marshal(e.cwd)
	s := `{"repo":"ousiassllc/swarm-console","agent":"omp","cwd":` + string(cwd)
	if extra != "" {
		s += "," + extra
	}
	return s + "}"
}

// list は /report の queue_list の queue 配列。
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

// allWorking は空きが 1 つも無いスナップショット（nil と同じ）。
var allWorking = map[string]agent.State{}

const sweepArgs = `"skill":"issue-sweep","issues":[172,173],"base":"main"`
