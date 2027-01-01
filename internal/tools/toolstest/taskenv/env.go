// Package taskenv は dispatch_task 系のテスト（internal/tools/tasktests・taskexttests）が使う共通の土台。
// 状態を書き換えられる pane.Registry と、受理するとそのペインを working にする Ops を MCP ハンドラに組む。
package taskenv

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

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

// OpsClient はテストの呼び出し元（ops スコープ）。
var OpsClient = auth.Client{Name: "tester", Scope: auth.ScopeOps}

// Env は 8 ペイン（T1..T4・B1..B4）を持つ Fixture。states に無い位置は working。
type Env struct {
	*toolstest.Fixture
	Reg *Reg
	Rec *Rec
	Cwd string
}

// NewEnv は states のペインを持つ Env を組み立てる。
func NewEnv(t *testing.T, states map[string]agent.State) *Env {
	t.Helper()
	f := toolstest.New(t)
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	r := &Reg{Snap: snapshot(states)}
	ops := &Rec{reg: r, Res: pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}}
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
	return &Env{Fixture: f, Reg: r, Rec: ops, Cwd: cwd}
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

// CallAs は c として endpoint のツール name を呼ぶ。
func (e *Env) CallAs(t *testing.T, c auth.Client, endpoint, name, args string) (string, error) {
	t.Helper()
	tool, ok := e.Tools.Lookup(endpoint, name)
	if !ok {
		t.Fatalf("%s に %s がありません", endpoint, name)
	}
	res, err := tool.Handler(context.Background(), c, json.RawMessage(args))
	return res.Text, err
}

// Call は /ops のツール name を呼ぶ。
func (e *Env) Call(t *testing.T, name, args string) (string, error) {
	t.Helper()
	return e.CallAs(t, OpsClient, toolkit.EndpointOps, name, args)
}

// Must は /ops のツール name を呼び、成功した JSON を返す。
func (e *Env) Must(t *testing.T, name, args string) map[string]any {
	t.Helper()
	text, err := e.Call(t, name, args)
	if err != nil {
		t.Fatalf("%s(%s): %v", name, args, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("%s の返り値が JSON ではありません: %q", name, text)
	}
	return m
}

// WantErr は err が code の *apperr.Error であることを確かめ、details を返す。
func WantErr(t *testing.T, err error, code apperr.Code) map[string]any {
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

// Task は dispatch_task の引数 JSON（repo・agent・cwd 込み）。extra は {"key":value,...} の中身（先頭にカンマなし）。
func (e *Env) Task(extra string) string {
	cwd, _ := json.Marshal(e.Cwd)
	s := `{"repo":"ousiassllc/swarm-console","agent":"omp","cwd":` + string(cwd)
	if extra != "" {
		s += "," + extra
	}
	return s + "}"
}

// List は /report の queue_list の queue 配列。
func (e *Env) List(t *testing.T) []map[string]any {
	t.Helper()
	text, err := e.CallAs(t, OpsClient, toolkit.EndpointReport, "queue_list", `{}`)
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

// Get は /report の queue_get の返り値。
func (e *Env) Get(t *testing.T, id string) map[string]any {
	t.Helper()
	text, err := e.CallAs(t, OpsClient, toolkit.EndpointReport, "queue_get", `{"queue_id":"`+id+`"}`)
	if err != nil {
		t.Fatalf("queue_get(%s): %v", id, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// AllWorking は空きが 1 つも無いスナップショット（nil と同じ）。
var AllWorking = map[string]agent.State{}

// SweepArgs は issue-sweep の dispatch_task の引数の例。
const SweepArgs = `"skill":"issue-sweep","issues":[172,173],"base":"main"`

// Free は id のペインを、受理のあとで作業が終わって idle に戻ったものにする（受理より後の時刻のスナップショットで見せる）。
func (r *Reg) Free(id string) {
	r.SetState(id, agent.StateIdle)
	r.Mu.Lock()
	defer r.Mu.Unlock()
	next := *r.Snap
	next.At = next.At.Add(time.Minute)
	r.Snap = &next
}

// AllFree は T1・T2・B1 が idle、T3 が shell のスナップショット。
func AllFree() map[string]agent.State {
	return map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateShell, "B1": agent.StateIdle}
}
