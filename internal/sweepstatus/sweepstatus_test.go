package sweepstatus_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/sweepstatus"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

const startedAt = "2026-12-12T10:00:00Z"

// gitRun は dir で git を動かす（利用者の設定・HOME に触れない）。
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // テストの一時フォルダに対する固定の git コマンド
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// newRepo は git init したリポジトリを作って返す。テストの間、git が見る HOME・グローバル設定を一時のものにする。
func newRepo(t *testing.T) string {
	t.Helper()
	testutil.UnsetGitEnv(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q")
	return dir
}

// put は dir/.sweep/name に body を書く。
func put(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, ".sweep", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, cwd string) sweepstatus.Status {
	t.Helper()
	return sweepstatus.Read(t.Context(), cwd, time.Time{})
}

func wantNotFound(t *testing.T, got sweepstatus.Status) {
	t.Helper()
	if !got.OK || got.Found || got.Detail != nil {
		t.Fatalf("found:false のはず: %+v", got)
	}
}

func marshal(t *testing.T, s sweepstatus.Status) map[string]any {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

const iterating = `{"phase":"iterating","mode":"parallel","parallel":2,"queue_total":4,"processed_count":2,"started_at":"` + startedAt + `","updated_at":"2026-12-12T11:00:00Z"}`

// 作業中: state.json・queue.txt・metrics.jsonl から、残りのバッチと終えたバッチを返す。
// done は started_at より前の行と source が refine で始まる行を含めない。
func TestReadInProgress(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", iterating)
	put(t, dir, "queue.txt", "142\n\n137\n")
	put(t, dir, "metrics.jsonl", strings.Join([]string{
		`{"ts":"2026-12-12T09:59:59Z","issues":[1],"status":"integrated","source":"issue-sweep"}`,
		`{"ts":"2026-12-12T10:05:00Z","issues":[135,136],"status":"integrated","source":"issue-sweep"}`,
		`{"ts":"2026-12-12T10:06:00Z","issues":[140],"status":"integrated","source":"refine-sweep"}`,
		`{"ts":"2026-12-12T10:07:00Z","issues":[141],"status":"failed"}`,
	}, "\n")+"\n")
	got := read(t, dir)
	if !got.OK || !got.Found || got.Detail == nil {
		t.Fatalf("Read = %+v", got)
	}
	d := got.Detail
	if d.Phase != "iterating" || *d.Mode != "parallel" || *d.Parallel != 2 || *d.QueueTotal != 4 || *d.ProcessedCount != 2 || d.PR != nil || *d.UpdatedAt != "2026-12-12T11:00:00Z" {
		t.Errorf("detail = %+v", d)
	}
	if want := [][]int{{142}, {137}}; !reflect.DeepEqual(d.Queue, want) {
		t.Errorf("queue = %v, want %v", d.Queue, want)
	}
	want := []sweepstatus.Done{
		{Issues: []int{135, 136}, Status: "integrated", At: "2026-12-12T10:05:00Z"},
		{Issues: []int{141}, Status: "failed", At: "2026-12-12T10:07:00Z"},
	}
	if !reflect.DeepEqual(d.Done, want) {
		t.Errorf("done = %+v, want %+v", d.Done, want)
	}
	m := marshal(t, got)
	if m["ok"] != true || m["found"] != true || m["phase"] != "iterating" || m["pr"] != nil {
		t.Errorf("JSON = %v", m)
	}
	if _, ok := m["pr"]; !ok {
		t.Errorf("pr は null で出す: %v", m)
	}
	if q := fmt.Sprint(m["queue"]); q != "[[142] [137]]" {
		t.Errorf("queue = %s", q)
	}
	if d0 := m["done"].([]any)[0].(map[string]any); d0["pr"] != nil || d0["at"] != "2026-12-12T10:05:00Z" {
		t.Errorf("done[0] = %v", d0)
	}
}

// --single-pr: state.json の pr_number と、metrics の pr_number が出る。
func TestReadSinglePR(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", `{"phase":"integrating","started_at":"`+startedAt+`","pr_number":210}`)
	put(t, dir, "metrics.jsonl", `{"ts":"2026-12-12T10:05:00Z","issues":[1,2],"status":"integrated","pr_number":210}`+"\n")
	got := read(t, dir)
	if !got.Found || *got.PR != 210 || len(got.Done) != 1 || *got.Done[0].PR != 210 {
		t.Fatalf("Read = %+v", got.Detail)
	}
	m := marshal(t, got)
	if m["pr"] != float64(210) || m["mode"] != nil || m["updated_at"] != nil {
		t.Errorf("JSON = %v", m)
	}
}

// 終わったあと: phase が terminal で queue.txt が無ければ、queue は空の配列（null にしない）。
func TestReadFinished(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", `{"phase":"terminal","started_at":"`+startedAt+`"}`)
	got := read(t, dir)
	if !got.Found || got.Phase != "terminal" || got.Queue == nil || len(got.Queue) != 0 || got.Done == nil || len(got.Done) != 0 {
		t.Fatalf("Read = %+v", got.Detail)
	}
	m := marshal(t, got)
	if q, ok := m["queue"].([]any); !ok || len(q) != 0 {
		t.Errorf("queue = %#v", m["queue"])
	}
	if d, ok := m["done"].([]any); !ok || len(d) != 0 {
		t.Errorf("done = %#v", m["done"])
	}
}

// found:false のときは ok だけで、phase などのキーは出ない。
func TestNotFoundJSONHasNoDetailKeys(t *testing.T) {
	dir := newRepo(t)
	got := read(t, dir) // .sweep が無い
	wantNotFound(t, got)
	m := marshal(t, got)
	if !reflect.DeepEqual(m, map[string]any{"ok": true, "found": false}) {
		t.Errorf("JSON = %v", m)
	}
}

func TestNotFoundWhenNotAGitRepo(t *testing.T) {
	newRepo(t) // HOME・git 設定の切り替えだけ使う
	plain, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put(t, plain, "state.json", iterating)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(plain)) // 親に git があっても探しに行かない
	wantNotFound(t, read(t, plain))
	wantNotFound(t, read(t, filepath.Join(plain, "missing")))
}

// state.json が壊れている・必須の項目が無い・型が違う・queue.txt に不正行がある → found:false。
func TestNotFoundWhenFilesAreMalformed(t *testing.T) {
	cases := []struct{ name, state, queue string }{
		{"壊れた JSON", `{"phase":`, ""},
		{"phase 欠落", `{"started_at":"` + startedAt + `"}`, ""},
		{"phase が空", `{"phase":"","started_at":"` + startedAt + `"}`, ""},
		{"phase が数値", `{"phase":3,"started_at":"` + startedAt + `"}`, ""},
		{"parallel が文字列", `{"phase":"x","parallel":"2","started_at":"` + startedAt + `"}`, ""},
		{"started_at 欠落", `{"phase":"x"}`, ""},
		{"started_at が RFC3339 でない", `{"phase":"x","started_at":"yesterday"}`, ""},
		{"配列", `[]`, ""},
		{"queue.txt に不正行（文字）", iterating, "142\nabc\n"},
		{"queue.txt に不正行（空要素）", iterating, "1,,2\n"},
		{"queue.txt に不正行（負）", iterating, "-3\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := newRepo(t)
			put(t, dir, "state.json", c.state)
			if c.queue != "" {
				put(t, dir, "queue.txt", c.queue)
			}
			wantNotFound(t, read(t, dir))
		})
	}
	dir := newRepo(t) // state.json が無い
	put(t, dir, "queue.txt", "1\n")
	wantNotFound(t, read(t, dir))
}

// metrics.jsonl の壊れた行・必須の項目が無い行は、その行だけ読み飛ばす。
func TestMetricsBadLinesAreSkipped(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", iterating)
	put(t, dir, "metrics.jsonl", strings.Join([]string{
		`{"ts":"2026-12-12T10:01:00Z","issues":[1],"status":"integrated"}`,
		`{broken`,
		`{"ts":"2026-12-12T10:02:00Z","issues":"x","status":"integrated"}`,
		`{"ts":"2026-12-12T10:02:00Z","status":"integrated"}`,
		`{"ts":"2026-12-12T10:02:00Z","issues":[9]}`,
		`{"ts":"not-a-time","issues":[9],"status":"integrated"}`,
		`{"ts":"2026-12-12T10:03:00Z","issues":[2],"status":"integrated"}`,
	}, "\n"))
	got := read(t, dir)
	if !got.Found || len(got.Done) != 2 || got.Done[0].Issues[0] != 1 || got.Done[1].Issues[0] != 2 {
		t.Fatalf("done = %+v", got.Done)
	}
}

// metrics.jsonl が 1,000 行を超えるときは、最後の 1,000 行だけを見る。
func TestMetricsKeepsLast1000Lines(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", iterating)
	var b strings.Builder
	for i := 1; i <= 1200; i++ {
		fmt.Fprintf(&b, `{"ts":"2026-12-12T10:05:00Z","issues":[%d],"status":"integrated"}`+"\n", i)
	}
	put(t, dir, "metrics.jsonl", b.String())
	got := read(t, dir)
	if !got.Found || len(got.Done) != sweepstatus.MaxMetricsLines || sweepstatus.MaxMetricsLines != 1000 {
		t.Fatalf("done = %d 件", len(got.Done))
	}
	if first, last := got.Done[0].Issues[0], got.Done[len(got.Done)-1].Issues[0]; first != 201 || last != 1200 {
		t.Errorf("先頭 = %d, 末尾 = %d, want 201・1200", first, last)
	}
}

// .sweep がリンク・state.json が .sweep の外へのリンク → found:false（リンクをたどって外を読まない）。
func TestSymlinksAreNotFollowed(t *testing.T) {
	dir := newRepo(t)
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "state.json"), []byte(iterating), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, ".sweep")); err != nil {
		t.Fatal(err)
	}
	wantNotFound(t, read(t, dir))

	dir = newRepo(t)
	outside := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(outside, []byte(iterating), 0o600); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "queue.txt", "1\n")
	if err := os.Symlink(outside, filepath.Join(dir, ".sweep", "state.json")); err != nil {
		t.Fatal(err)
	}
	wantNotFound(t, read(t, dir))
}

// worktree の作業フォルダからでも、メインのリポジトリの .sweep/ を読む。
func TestReadsMainRepoFromWorktree(t *testing.T) {
	dir := newRepo(t)
	gitRun(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(t.TempDir(), "wt")
	gitRun(t, dir, "worktree", "add", "-q", "-b", "work", wt)
	put(t, dir, "state.json", iterating)
	put(t, dir, "queue.txt", "7\n")
	got := read(t, wt)
	if !got.Found || got.Phase != "iterating" || !reflect.DeepEqual(got.Queue, [][]int{{7}}) {
		t.Fatalf("worktree から: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(wt, ".sweep")); err == nil {
		t.Fatal("worktree に .sweep を作ってはいけない（読むだけ）")
	}
}
