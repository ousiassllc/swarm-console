package taskexttests_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

const sweepState = `{"phase":"iterating","mode":"parallel","parallel":2,"queue_total":3,"processed_count":1,"started_at":"2026-12-12T10:00:00Z"}`

// sweepStatus は ep の sweep_status を c として呼ぶ。
func (e *env) sweepStatus(t *testing.T, c auth.Client, ep, id string) (map[string]any, error) {
	t.Helper()
	text, err := e.CallAs(t, c, ep, "sweep_status", `{"queue_id":"`+id+`"}`)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("JSON ではありません: %q", text)
	}
	return m, nil
}

// initSweepRepo は e.cwd を git init して .sweep/ にファイルを置く（git は一時の HOME・設定で動かす）。
func initSweepRepo(t *testing.T, e *env, files map[string]string) {
	t.Helper()
	testutil.UnsetGitEnv(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	if out, err := exec.CommandContext(t.Context(), "git", "-C", e.Cwd, "init", "-q").CombinedOutput(); err != nil { //nolint:gosec // テストの一時フォルダに対する固定の git コマンド
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(e.Cwd, ".sweep"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(e.Cwd, ".sweep", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// 受理済み（Run まで流した）のスイープは、cwd の .sweep/ を読んだ結果が返る。/report と /ops の両方に出る。
func TestSweepStatusReadsCwd(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	initSweepRepo(t, e, map[string]string{
		"state.json":    sweepState,
		"queue.txt":     "142\n137,138\n",
		"metrics.jsonl": `{"ts":"2026-12-12T10:05:00Z","issues":[135,136],"status":"integrated"}` + "\n",
	})
	id := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[135,136,137,138,142]`))["queue_id"].(string)
	for _, ep := range []string{toolkit.EndpointReport, toolkit.EndpointOps} {
		m, err := e.sweepStatus(t, taskenv.OpsClient, ep, id)
		if err != nil {
			t.Fatalf("%s: %v", ep, err)
		}
		if m["ok"] != true || m["found"] != true || m["phase"] != "iterating" || m["mode"] != "parallel" || m["parallel"] != float64(2) ||
			m["queue_total"] != float64(3) || m["processed_count"] != float64(1) || m["pr"] != nil {
			t.Errorf("%s: 応答 = %v", ep, m)
		}
		q, _ := m["queue"].([]any)
		if len(q) != 2 || q[0].([]any)[0] != float64(142) || len(q[1].([]any)) != 2 {
			t.Errorf("%s: queue = %v", ep, m["queue"])
		}
		d, _ := m["done"].([]any)
		if len(d) != 1 || d[0].(map[string]any)["status"] != "integrated" {
			t.Errorf("%s: done = %v", ep, m["done"])
		}
	}
	// 作業を終えた（idle に戻った）あとも、終えたスイープとして引ける。
	if err := os.Remove(filepath.Join(e.Cwd, ".sweep", "queue.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.Cwd, ".sweep", "state.json"), []byte(`{"phase":"terminal","started_at":"2026-12-12T10:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.settle("%1", agent.StateIdle, 4242, "")
	if c, err := e.Queue.ClaimNext(t.Context()); err != nil || c != nil {
		t.Fatalf("ClaimNext = %+v, %v", c, err)
	}
	m, err := e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, id)
	if err != nil || m["found"] != true || m["phase"] != "terminal" {
		t.Errorf("終えたあと = %v, %v", m, err)
	}
	if q, ok := m["queue"].([]any); !ok || len(q) != 0 {
		t.Errorf("queue = %#v", m["queue"])
	}
}

// まだ流れていない（waiting）スイープは found:false。.sweep/ が無くても found:false（ok: true）。
func TestSweepStatusNotFoundCases(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	initSweepRepo(t, e, map[string]string{"state.json": sweepState})
	waiting := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))["queue_id"].(string)
	m, err := e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, waiting)
	if err != nil || len(m) != 2 || m["ok"] != true || m["found"] != false {
		t.Errorf("waiting = %v, %v", m, err)
	}
	// 流れたが .sweep/ が無い（まだ作っていない）。
	e = newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	initSweepRepo(t, e, nil)
	if err := os.Remove(filepath.Join(e.Cwd, ".sweep")); err != nil {
		t.Fatal(err)
	}
	id := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))["queue_id"].(string)
	m, err = e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointOps, id)
	if err != nil || len(m) != 2 || m["found"] != false {
		t.Errorf(".sweep 無し = %v, %v", m, err)
	}
}

// スイープ系でない依頼は invalid_args（field=queue_id）。存在しない・見えない session は not_found、形不正・省略は invalid_args。
func TestSweepStatusArgumentErrors(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	fix := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[1]`))["queue_id"].(string)
	sweep := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[2]`))["queue_id"].(string)
	_, err := e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, fix)
	if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "queue_id" {
		t.Errorf("スイープ系でない: details = %v", d)
	}
	_, err = e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, "q_00000000000000000000000000000000")
	taskenv.WantErr(t, err, apperr.NotFound)
	for _, id := range []string{"nope", "q_ABC", ""} {
		_, err = e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, id)
		taskenv.WantErr(t, err, apperr.InvalidArgs)
	}
	_, err = e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "sweep_status", `{}`)
	taskenv.WantErr(t, err, apperr.InvalidArgs)
	stranger := auth.Client{Name: "x", Scope: auth.ScopeOps, AllowedSessions: []string{"1"}}
	for _, ep := range []string{toolkit.EndpointReport, toolkit.EndpointOps} {
		_, err = e.sweepStatus(t, stranger, ep, sweep)
		taskenv.WantErr(t, err, apperr.NotFound)
	}
	// 取り消した依頼は引けない。
	e.Must(t, "queue_cancel", `{"queue_id":"`+sweep+`"}`)
	_, err = e.sweepStatus(t, taskenv.OpsClient, toolkit.EndpointReport, sweep)
	taskenv.WantErr(t, err, apperr.NotFound)
}
