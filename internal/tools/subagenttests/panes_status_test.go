// Package subagenttests は、panes_status が omp のサブエージェント（agent.SubagentProbe）を subagents[] に載せ、state に数えることを確かめる。
package subagenttests

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

// call は /ops に出ているツール name を args で呼ぶ。
func call(t *testing.T, f *toolstest.Fixture, name, args string) (string, error) {
	t.Helper()
	tool, ok := f.Tools.Lookup(toolkit.EndpointOps, name)
	if !ok {
		t.Fatalf("ツール %s がありません", name)
	}
	res, err := tool.Handler(context.Background(), auth.Client{Name: "tester", Scope: auth.ScopeOps}, json.RawMessage(args))
	return res.Text, err
}

// subProbeAdapter は agent.SubagentProbe を実装するアダプタ（panetest.FakeAdapter と同じ最小限に Subagents を足したもの）。
type subProbeAdapter struct {
	agent.Adapter
	byPID map[int][]agent.Subagent
	calls []int
}

func (a *subProbeAdapter) Subagents(pid int, _ time.Time) []agent.Subagent {
	a.calls = append(a.calls, pid)
	return a.byPID[pid]
}

// withProbe は T1・T2（omp）を pid 付きにし、omp のアダプタに subs を持たせた Fixture。
func withProbe(t *testing.T, subs map[int][]agent.Subagent) (*toolstest.Fixture, *subProbeAdapter) {
	t.Helper()
	f := toolstest.New(t)
	for i := range f.Registry.Snap.Panes {
		p := &f.Registry.Snap.Panes[i]
		switch p.Agent {
		case "omp":
			p.AgentPID = 1000 + i
		case "claude":
			p.AgentPID = 2000 + i
		}
	}
	ad := &subProbeAdapter{byPID: subs}
	f.Deps.Adapters = map[string]agent.Adapter{"omp": ad, "claude": plainAdapter{}}
	var err error
	if f.Tools, err = tools.New(f.Deps); err != nil {
		t.Fatal(err)
	}
	return f, ad
}

// plainAdapter は SubagentProbe を実装しないアダプタ（agent.Adapter を埋め込むだけ。呼ばれたら nil 参照で落ちる）。
type plainAdapter struct{ agent.Adapter }

var subStart = time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)

func sampleSubs() []agent.Subagent {
	pct := 70
	return []agent.Subagent{
		{
			ID: "Review", Agent: "omp", Name: "Review", State: agent.SubagentRunning, Stage: "読んでいる", Pct: &pct,
			StartedAt: subStart, UpdatedAt: subStart.Add(9 * time.Minute), Elapsed: 10*time.Minute + 500*time.Millisecond,
			CtxTokens: 31000, CostUSD: 0.7600000000000001, Log: "/s/Review.jsonl", RecentFile: "/w/a.go",
		},
		{
			ID: "Review.Grep", Agent: "omp", Name: "Grep", Parent: "Review", State: agent.SubagentDone,
			StartedAt: subStart.Add(time.Minute), UpdatedAt: subStart.Add(2 * time.Minute), Elapsed: time.Minute, Log: "/s/Review/Review.Grep.jsonl",
		},
	}
}

func panesByPos(t *testing.T, text string) map[string]map[string]json.RawMessage {
	t.Helper()
	var out struct {
		Panes []map[string]json.RawMessage `json:"panes"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	m := map[string]map[string]json.RawMessage{}
	for _, p := range out.Panes {
		var pos string
		_ = json.Unmarshal(p["pos"], &pos)
		m[pos] = p
	}
	return m
}

// Issue #220: panes_status は、サブエージェントのいる omp のペインに subagents[] を載せる（1 件ごとの項目・親子関係）。
func TestPanesStatusShowsSubagents(t *testing.T) {
	f, ad := withProbe(t, map[int][]agent.Subagent{1000: sampleSubs()})
	text, err := call(t, f, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(panesByPos(t, text)["T1"]["subagents"], &got); err != nil {
		t.Fatalf("T1 に subagents が無い: %s", text)
	}
	if len(got) != 2 {
		t.Fatalf("subagents = %v", got)
	}
	want := `{"id":"Review","agent":"omp","name":"Review","parent":null,"state":"running","stage":"読んでいる","pct":70,` +
		`"started_at":"2026-11-20T03:00:00+00:00","updated_at":"2026-11-20T03:09:00+00:00","elapsed_sec":600,"ctx_tokens":31000,"cost_usd":0.76,` +
		`"log":"/s/Review.jsonl","recent_file":"/w/a.go"}`
	if !strings.Contains(text, want) {
		t.Errorf("1 件目の形が違う:\n%s\nwant 含む:\n%s", text, want)
	}
	wantChild := `{"id":"Review.Grep","agent":"omp","name":"Grep","parent":"Review","state":"done","stage":null,"pct":null,` +
		`"started_at":"2026-11-20T03:01:00+00:00","updated_at":"2026-11-20T03:02:00+00:00","elapsed_sec":60,"ctx_tokens":0,"cost_usd":0,` +
		`"log":"/s/Review/Review.Grep.jsonl","recent_file":null}`
	if !strings.Contains(text, wantChild) {
		t.Errorf("孫の形が違う:\n%s\nwant 含む:\n%s", text, wantChild)
	}
	// 読むのは pid の分かる omp のペインだけ（claude の pid は 2000 台）。
	for _, pid := range ad.calls {
		if pid >= 2000 {
			t.Errorf("omp 以外の pid %d を読んだ", pid)
		}
	}
	// 共有のスナップショットは書き換えない。
	for _, p := range f.Registry.Snap.Panes {
		if p.Subagents != nil {
			t.Errorf("%s: 共有のスナップショットに Subagents が入った", p.Pos)
		}
	}
}

// サブエージェントのいないペイン・omp 以外のペインの応答は、これまでと 1 文字も変わらない（subagents のキーが出ない）。
func TestPanesStatusWithoutSubagentsIsUnchanged(t *testing.T) {
	base := toolstest.New(t)
	want, err := call(t, base, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	// アダプタ無し（既存の配線）・アダプタありでサブエージェント無し・サブエージェントがいるのは T1 だけ（ほかのペインは変わらない）。
	f, _ := withProbe(t, nil)
	if got, _ := call(t, f, "panes_status", `{}`); got != want {
		t.Errorf("サブエージェントが無いのに応答が変わった:\n%s\nwant\n%s", got, want)
	}
	f, _ = withProbe(t, map[int][]agent.Subagent{1000: sampleSubs()})
	text, _ := call(t, f, "panes_status", `{}`)
	panes := panesByPos(t, text)
	basePanes := panesByPos(t, want)
	for pos, p := range panes {
		if _, has := p["subagents"]; has != (pos == "T1") {
			t.Errorf("%s: subagents のキーの有無 = %v", pos, has)
		}
		if pos == "T1" {
			continue
		}
		for k, v := range basePanes[pos] {
			if string(p[k]) != string(v) {
				t.Errorf("%s の %s が変わった: %s → %s", pos, k, v, p[k])
			}
		}
	}
}

// omp 以外（claude）のペインは、pid があっても読みに行かない（SubagentProbe を実装していない）。pid が 0（画面だけで決めた）のペインも読まない。
func TestPanesStatusSkipsPanesWithoutProbeOrPID(t *testing.T) {
	f, ad := withProbe(t, map[int][]agent.Subagent{1000: sampleSubs()})
	for i := range f.Registry.Snap.Panes {
		if f.Registry.Snap.Panes[i].ID == "%1" {
			f.Registry.Snap.Panes[i].AgentPID = 0
		}
	}
	text, err := call(t, f, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "subagents") {
		t.Errorf("pid の分からないペインに載った: %s", text)
	}
	for _, pid := range ad.calls {
		if pid == 0 {
			t.Errorf("pid 0 を読んだ")
		}
	}
}

func paneState(t *testing.T, f *toolstest.Fixture, pos string) string {
	t.Helper()
	text, err := call(t, f, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	_ = json.Unmarshal(panesByPos(t, text)[pos]["state"], &s)
	return s
}

// Issue #222: running のサブエージェントがいるペインは、スナップショットが入力待ちでも panes_status の state が working。
// 全部終わったら idle（スナップショットの状態）に戻る。ほかのペイン（asking・shell・claude など）の state は変わらない。
func TestPanesStatusIsWorkingWhileSubagentRuns(t *testing.T) {
	f, ad := withProbe(t, map[int][]agent.Subagent{1000: sampleSubs()}) // Review が running
	want := map[string]string{"T1": "working", "T2": "asking", "B1": "shell", "B2": "working", "B3": "unknown"}
	for pos, w := range want {
		if got := paneState(t, f, pos); got != w {
			t.Errorf("%s の state = %s, want %s", pos, got, w)
		}
	}
	if f.Registry.Snap.Panes[0].State != agent.StateIdle {
		t.Error("共有のスナップショットの state を書き換えた")
	}
	done := sampleSubs()
	done[0].State = agent.SubagentDone
	ad.byPID[1000] = done
	if got := paneState(t, f, "T1"); got != "idle" {
		t.Errorf("サブエージェントが全部終わったあとの T1 の state = %s, want idle", got)
	}
}
