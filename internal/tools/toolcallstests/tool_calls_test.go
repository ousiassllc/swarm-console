package toolcallstests_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

// toolProbeAdapter は agent.ToolCallProbe のフェイク（Issue #227）。引数と pid を記録する。
type toolProbeAdapter struct {
	page  agent.ToolCallPage
	calls map[string]agent.ToolCall
	pids  []int
	limit int
	bef   int
}

func (a *toolProbeAdapter) ToolCalls(pid, limit, before int) (agent.ToolCallPage, error) {
	a.pids, a.limit, a.bef = append(a.pids, pid), limit, before
	return a.page, nil
}

func (a *toolProbeAdapter) ToolOutput(pid int, id string) (agent.ToolCall, string, bool, error) {
	a.pids = append(a.pids, pid)
	c, ok := a.calls[id]
	return c, "log-1", ok, nil
}

var toolAt = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func withToolProbe(t *testing.T, page agent.ToolCallPage, calls ...agent.ToolCall) (*toolstest.Fixture, *toolProbeAdapter) {
	t.Helper()
	f := toolstest.New(t)
	for i := range f.Registry.Snap.Panes {
		p := &f.Registry.Snap.Panes[i]
		if p.Agent != "" {
			p.AgentPID = 1000 + i
		}
	}
	ad := &toolProbeAdapter{page: page, calls: map[string]agent.ToolCall{}}
	for _, c := range calls {
		ad.calls[c.ID] = c
	}
	f.Deps.ToolProbes = map[string]agent.ToolCallProbe{"omp": ad}
	var err error
	if f.Tools, err = tools.New(f.Deps); err != nil {
		t.Fatal(err)
	}
	return f, ad
}

// fakeToken は秘密に見えるダミー（実在のトークンではない）。
func fakeToken() string { return "sk-" + strings.Repeat("a", 24) }

func TestPaneToolCallsFields(t *testing.T) {
	long := strings.Repeat("a", 1500) + "ここから" + strings.Repeat("z", 2000) // 末尾 2000 字だけ残る
	page := agent.ToolCallPage{LogID: "log-1", NextBefore: 40, Calls: []agent.ToolCall{
		{ID: "c1", Tool: "bash", StartedAt: toolAt, FinishedAt: toolAt.Add(2 * time.Second), State: agent.ToolCallDone, InputSummary: "ls", Output: long, CallLine: 41, ResultLine: 42},
		{ID: "c2", Tool: "edit", StartedAt: toolAt, State: agent.ToolCallError, Interrupted: true, InputSummary: "use " + fakeToken(), CallLine: 43},
		{ID: "c3", Tool: "read", StartedAt: toolAt, State: agent.ToolCallRunning, CallLine: 45},
		{ID: "c4", Tool: "bash", StartedAt: toolAt, FinishedAt: toolAt, State: agent.ToolCallError, Output: "out " + fakeToken() + " end", CallLine: 47, ResultLine: 48},
	}}
	f, ad := withToolProbe(t, page)
	m := mustCall(t, f, "pane_tool_calls", `{"pane":"T1"}`)
	if ad.limit != 50 || ad.bef != 0 || ad.pids[0] != 1000 {
		t.Errorf("既定の limit・before・pid = %d・%d・%v", ad.limit, ad.bef, ad.pids)
	}
	if m["pane"] != "T1" || m["log_id"] != "log-1" || m["next_before"] != float64(40) {
		t.Errorf("応答 = %v", m)
	}
	calls := m["calls"].([]any)
	c := func(i int) map[string]any { return calls[i].(map[string]any) }
	// c1: 末尾 2000 字の抜粋と切り詰め印。全体の字数も返す。
	out := c(0)["output"].(string)
	if len([]rune(out)) != 2000 || !strings.HasSuffix(out, strings.Repeat("z", 2000)) || c(0)["output_truncated"] != true || c(0)["output_chars"] != float64(3504) {
		t.Errorf("c1 output: %d 字 truncated=%v chars=%v", len([]rune(out)), c(0)["output_truncated"], c(0)["output_chars"])
	}
	if c(0)["state"] != "done" || c(0)["started_at"] == nil || c(0)["finished_at"] == nil || c(0)["call_line"] != float64(41) || c(0)["result_line"] != float64(42) || c(0)["input_summary"] != "ls" {
		t.Errorf("c1 = %v", c(0))
	}
	if _, ok := c(0)["error_reason"]; ok {
		t.Errorf("done に error_reason が付いています: %v", c(0))
	}
	// c2: 結果が無いまま止まった。state は error のまま error_reason: interrupted。input_summary の秘密は伏せる。
	if c(1)["state"] != "error" || c(1)["error_reason"] != "interrupted" || c(1)["finished_at"] != nil || c(1)["result_line"] != nil {
		t.Errorf("c2 = %v", c(1))
	}
	if c(1)["input_summary"] != "use [redacted]" || c(1)["contains_secret"] != true {
		t.Errorf("c2 の秘密が伏せられていません: %v", c(1))
	}
	if c(2)["state"] != "running" || c(2)["finished_at"] != nil || c(2)["output"] != "" {
		t.Errorf("c3 = %v", c(2))
	}
	if c(3)["output"] != "out [redacted] end" || c(3)["contains_secret"] != true || c(3)["state"] != "error" {
		t.Errorf("c4 = %v", c(3))
	}
	if _, ok := c(0)["contains_secret"]; ok {
		t.Error("秘密の無い呼び出しに contains_secret が付いています")
	}
	if strings.Contains(m2s(m), fakeToken()) {
		t.Error("応答に秘密の値が残っています")
	}
}

func m2s(m map[string]any) string { b, _ := json.Marshal(m); return string(b) }

// 切り口にかかる位置の秘密は、置き換えてから切るので断片も残らない。input_summary は 300 字で切る。
func TestPaneToolCallsRedactsBeforeTruncating(t *testing.T) {
	tok := fakeToken()
	out := strings.Repeat("x", 100) + " " + tok + strings.Repeat("y", 1990) // 末尾 2000 字の切り口が秘密の中に来る
	page := agent.ToolCallPage{Calls: []agent.ToolCall{
		{ID: "c1", Tool: "bash", State: agent.ToolCallDone, Output: out, InputSummary: strings.Repeat("あ", 400), CallLine: 3, ResultLine: 4},
	}}
	f, _ := withToolProbe(t, page)
	text, err := call(t, f, "pane_tool_calls", `{"pane":"T1"}`)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Calls []struct {
			Output         string `json:"output"`
			InputSummary   string `json:"input_summary"`
			InputTruncated bool   `json:"input_truncated"`
		} `json:"calls"`
	}
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Calls[0].Output, "sk-") || strings.Contains(r.Calls[0].Output, "aaaa") {
		t.Errorf("切り口の秘密の断片が残っています: %q", r.Calls[0].Output[:60])
	}
	if len([]rune(r.Calls[0].InputSummary)) != 300 || !r.Calls[0].InputTruncated {
		t.Errorf("input_summary = %d 字 truncated=%v", len([]rune(r.Calls[0].InputSummary)), r.Calls[0].InputTruncated)
	}
	if !strings.Contains(text, `"started_at":null`) {
		t.Errorf("時刻が無いとき null になっていません: %s", text)
	}
}

func TestPaneToolCallsArgsAndAgents(t *testing.T) {
	f, ad := withToolProbe(t, agent.ToolCallPage{})
	m := mustCall(t, f, "pane_tool_calls", `{"pane":"T1","limit":100,"before":7}`)
	if ad.limit != 100 || ad.bef != 7 || m["next_before"] != nil || len(m["calls"].([]any)) != 0 {
		t.Errorf("limit・before・応答 = %d・%d・%v", ad.limit, ad.bef, m)
	}
	for _, args := range []string{`{"pane":"T1","limit":0}`, `{"pane":"T1","limit":101}`, `{"pane":"T1","before":0}`, `{"pane":"T1","before":-1}`} {
		if _, err := call(t, f, "pane_tool_calls", args); err == nil {
			t.Errorf("%s が通りました", args)
		} else {
			wantCode(t, err, apperr.InvalidArgs)
		}
	}
	// omp 以外（claude・エージェントなし）は unsupported_agent。アダプタは呼ばれない。
	n := len(ad.pids)
	for _, pos := range []string{"B2", "B1", "B3"} {
		_, err := call(t, f, "pane_tool_calls", `{"pane":"`+pos+`"}`)
		wantCode(t, err, apperr.UnsupportedAgent)
		_, err = call(t, f, "pane_tool_output", `{"pane":"`+pos+`","id":"c1"}`)
		wantCode(t, err, apperr.UnsupportedAgent)
	}
	if len(ad.pids) != n {
		t.Error("対応していないペインでアダプタが呼ばれました")
	}
}

func TestPaneToolOutputPaging(t *testing.T) {
	tok := fakeToken()
	body := strings.Repeat("a", 19995) + " " + tok + " " + strings.Repeat("b", 10003) // 秘密が 20000 字目をまたぐ（伏せる前の位置は 19996〜20022）
	full := agent.ToolCall{ID: "c1", Tool: "bash", State: agent.ToolCallDone, Output: body, CallLine: 5, ResultLine: 6}
	f, ad := withToolProbe(t, agent.ToolCallPage{}, full)
	m := mustCall(t, f, "pane_tool_output", `{"pane":"T1","id":"c1"}`)
	text := m["text"].(string)
	// 伏せたあとの文字列（19996 + 10 + 10004 = 30010 字）を 20000 字で区切る。
	if len([]rune(text)) != 20000 || m["truncated"] != true || m["next_offset"] != float64(20000) || m["total_chars"] != float64(30010) || m["offset"] != float64(0) {
		t.Fatalf("1 ページ目 = %d 字 %v next=%v total=%v off=%v", len([]rune(text)), m["truncated"], m["next_offset"], m["total_chars"], m["offset"])
	}
	if m["contains_secret"] != true || strings.Contains(text, "sk-") || !strings.HasSuffix(text, " [red") {
		t.Errorf("秘密が伏せられていません")
	}
	if m["log_id"] != "log-1" || m["call_line"] != float64(5) || m["result_line"] != float64(6) || m["tool"] != "bash" || m["state"] != "done" {
		t.Errorf("応答 = %v", m)
	}
	if ad.pids[0] != 1000 {
		t.Errorf("pid = %v", ad.pids)
	}
	m2 := mustCall(t, f, "pane_tool_output", `{"pane":"T1","id":"c1","offset":20000,"limit":20000}`)
	if len([]rune(m2["text"].(string))) != 10010 || m2["truncated"] != false || m2["next_offset"] != nil || m2["offset"] != float64(20000) {
		t.Errorf("2 ページ目 = %v", m2["truncated"])
	}
	if got := m["text"].(string) + m2["text"].(string); strings.Count(got, "[redacted]") != 1 || len([]rune(got)) != 30010 {
		t.Errorf("ページをつなぐと伏せ字が 1 つ・30010 字になるはず: %d 字", len([]rune(got)))
	}
	// 範囲外の offset は空の本文（エラーにしない）。
	m3 := mustCall(t, f, "pane_tool_output", `{"pane":"T1","id":"c1","offset":99999}`)
	if m3["text"] != "" || m3["truncated"] != false || m3["total_chars"] != float64(30010) {
		t.Errorf("範囲外の offset = %v", m3)
	}
	// 結果が無いまま止まった呼び出し。
	f2, _ := withToolProbe(t, agent.ToolCallPage{}, agent.ToolCall{ID: "c9", Tool: "bash", State: agent.ToolCallError, Interrupted: true, CallLine: 9})
	m4 := mustCall(t, f2, "pane_tool_output", `{"pane":"T1","id":"c9"}`)
	if m4["state"] != "error" || m4["error_reason"] != "interrupted" || m4["result_line"] != nil || m4["text"] != "" || m4["total_chars"] != float64(0) {
		t.Errorf("interrupted = %v", m4)
	}
}

func TestPaneToolOutputArgs(t *testing.T) {
	f, _ := withToolProbe(t, agent.ToolCallPage{}, agent.ToolCall{ID: "c1", State: agent.ToolCallDone, Output: "x"})
	_, err := call(t, f, "pane_tool_output", `{"pane":"T1","id":"nope"}`)
	if d := wantCode(t, err, apperr.NotFound); d["field"] != "id" {
		t.Errorf("details = %v", d)
	}
	for _, args := range []string{`{"pane":"T1"}`, `{"pane":"T1","id":""}`, `{"pane":"T1","id":"c1","offset":-1}`, `{"pane":"T1","id":"c1","limit":0}`, `{"pane":"T1","id":"c1","limit":20001}`, `{"pane":"T1","id":"` + strings.Repeat("a", 201) + `"}`} {
		_, err := call(t, f, "pane_tool_output", args)
		wantCode(t, err, apperr.InvalidArgs)
	}
	// session を取る。許可外・未知のセッションは他のツールと同じ扱い。
	_, err = call(t, f, "pane_tool_output", `{"pane":"T1","id":"c1","session":"nosuch"}`)
	wantCode(t, err, apperr.InvalidArgs)
}
