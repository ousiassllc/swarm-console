package view

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/safety"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// pane_tool_calls・pane_tool_output の数量の上限（API 仕様 §7。Issue #227）。
const (
	toolCallsDefault = 50
	toolCallsMax     = 100
	summaryMax       = 300   // input_summary の字数
	excerptMax       = 2000  // 一覧の output の字数（末尾側を残す）
	outputPageMax    = 20000 // pane_tool_output の 1 回の字数
	toolIDMax        = 200   // id の長さ
	interrupted      = "interrupted"
)

const (
	descPaneToolCalls = "omp のペインのツール呼び出しを、新しいほうから最大 limit 件（既定 50・上限 100）、古い順で返す。" +
		"1 件ごとに id・tool・started_at・finished_at・state（running・done・error）・input_summary（300 字まで）・" +
		"output（末尾 2,000 字。切ったら output_truncated: true）・call_line・result_line（セッションの記録 jsonl の 1 始まりの行番号）。" +
		"結果が無いまま止まった呼び出しは state: error・error_reason: interrupted。秘密に見える値は [redacted] に置き換え、置き換えたら contains_secret: true。" +
		"next_before があれば、before にそれを渡して古い呼び出しへ遡る。全文は pane_tool_output。omp 以外のペインは unsupported_agent。"
	descPaneToolOutput = "omp のペインのツール呼び出し 1 件（pane_tool_calls の id）の出力の全文を、offset・limit（字。1 回 20,000 字まで）で区切って返す。" +
		"続きがあれば truncated: true と next_offset。秘密に見える値は [redacted] に置き換えたあとの文字列で数える。omp 以外のペインは unsupported_agent。"
)

type toolCallsArgs struct {
	Session *string `json:"session"`
	Pane    *string `json:"pane"`
	Limit   *int    `json:"limit"`
	Before  *int    `json:"before"`
}

type toolOutputArgs struct {
	Session *string `json:"session"`
	Pane    *string `json:"pane"`
	ID      *string `json:"id"`
	Offset  *int    `json:"offset"`
	Limit   *int    `json:"limit"`
}

type toolCallJSON struct {
	ID              string  `json:"id"`
	Tool            string  `json:"tool"`
	StartedAt       *string `json:"started_at"`
	FinishedAt      *string `json:"finished_at"`
	State           string  `json:"state"`
	ErrorReason     string  `json:"error_reason,omitempty"`
	InputSummary    string  `json:"input_summary"`
	InputTruncated  bool    `json:"input_truncated,omitempty"`
	Output          string  `json:"output"`
	OutputChars     int     `json:"output_chars"`
	OutputTruncated bool    `json:"output_truncated,omitempty"`
	CallLine        int     `json:"call_line"`
	ResultLine      *int    `json:"result_line"`
	ContainsSecret  bool    `json:"contains_secret,omitempty"`
}

type toolCallsJSON struct {
	Pane       string         `json:"pane"`
	LogID      string         `json:"log_id"`
	Calls      []toolCallJSON `json:"calls"`
	NextBefore *int           `json:"next_before"`
}

type toolOutputJSON struct {
	Pane           string `json:"pane"`
	ID             string `json:"id"`
	Tool           string `json:"tool"`
	State          string `json:"state"`
	ErrorReason    string `json:"error_reason,omitempty"`
	LogID          string `json:"log_id"`
	CallLine       int    `json:"call_line"`
	ResultLine     *int   `json:"result_line"`
	Offset         int    `json:"offset"`
	Text           string `json:"text"`
	TotalChars     int    `json:"total_chars"`
	Truncated      bool   `json:"truncated"`
	NextOffset     *int   `json:"next_offset"`
	ContainsSecret bool   `json:"contains_secret,omitempty"`
}

func (e *env) paneToolCallsTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "pane_tool_calls",
		Description: descPaneToolCalls,
		Scope:       toolkit.ScopeReport,
		Schema: toolkit.Object([]string{"pane"}, toolkit.Props{
			"pane":    toolkit.PaneProp(),
			"session": toolkit.SessionProp(),
			"limit":   toolkit.IntProp("返す件数（既定 50）", 1, toolCallsMax),
			"before":  toolkit.IntProp("この行番号（call_line）より前の呼び出しだけ返す（前のページの next_before）", 1, 1<<31-1),
		}),
		Handler: e.paneToolCalls,
	}
}

func (e *env) paneToolOutputTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "pane_tool_output",
		Description: descPaneToolOutput,
		Scope:       toolkit.ScopeReport,
		Schema: toolkit.Object([]string{"pane", "id"}, toolkit.Props{
			"pane":    toolkit.PaneProp(),
			"session": toolkit.SessionProp(),
			"id":      toolkit.StrProp("pane_tool_calls の id"),
			"offset":  toolkit.IntProp("読み始める位置（字。既定 0）", 0, 1<<31-1),
			"limit":   toolkit.IntProp("返す字数（既定・上限 20000）", 1, outputPageMax),
		}),
		Handler: e.paneToolOutput,
	}
}

// toolCallProbe は pane のペインのエージェントのツール呼び出しの読み取りと、そのペインの pid。エージェントが対応していなければ unsupported_agent。
func (e *env) toolCallProbe(ctx context.Context, c auth.Client, sessionArg, paneArg *string) (agent.ToolCallProbe, int, string, error) {
	ref, err := e.ResolvePane(ctx, c, sessionArg, paneArg)
	if err != nil {
		return nil, 0, "", err
	}
	snap, err := e.Registry.Current(ctx)
	if err != nil {
		return nil, 0, "", apperr.Wrap(apperr.Internal, err)
	}
	p, ok := snap.Find(ref.ID)
	if !ok {
		return nil, 0, "", apperr.New(apperr.PaneNotFound, "pane", ref.Pos)
	}
	probe, ok := e.ToolProbes[p.Agent]
	if !ok {
		return nil, 0, "", apperr.New(apperr.UnsupportedAgent, "pane", ref.Pos)
	}
	return probe, p.AgentPID, ref.Local, nil
}

func (e *env) paneToolCalls(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a toolCallsArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	limit, before := toolCallsDefault, 0
	if a.Limit != nil {
		if limit = *a.Limit; limit < 1 || limit > toolCallsMax {
			return toolkit.Result{}, toolkit.InvalidArg("limit")
		}
	}
	if a.Before != nil {
		if before = *a.Before; before < 1 {
			return toolkit.Result{}, toolkit.InvalidArg("before")
		}
	}
	probe, pid, local, err := e.toolCallProbe(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	page, err := probe.ToolCalls(pid, limit, before)
	if err != nil {
		return toolkit.Result{}, apperr.Wrap(apperr.Internal, err)
	}
	out := toolCallsJSON{Pane: local, LogID: page.LogID, Calls: make([]toolCallJSON, 0, len(page.Calls))}
	for _, tc := range page.Calls {
		out.Calls = append(out.Calls, toolCallView(tc))
	}
	if page.NextBefore > 0 {
		out.NextBefore = &page.NextBefore
	}
	return toolkit.MarshalResult(out)
}

func (e *env) paneToolOutput(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a toolOutputArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	id, err := toolkit.RequireStr(a.ID, "id")
	if err != nil {
		return toolkit.Result{}, err
	}
	if len(id) > toolIDMax {
		return toolkit.Result{}, toolkit.InvalidArg("id")
	}
	offset, limit := 0, outputPageMax
	if a.Offset != nil {
		if offset = *a.Offset; offset < 0 {
			return toolkit.Result{}, toolkit.InvalidArg("offset")
		}
	}
	if a.Limit != nil {
		if limit = *a.Limit; limit < 1 || limit > outputPageMax {
			return toolkit.Result{}, toolkit.InvalidArg("limit")
		}
	}
	probe, pid, local, err := e.toolCallProbe(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	tc, logID, ok, err := probe.ToolOutput(pid, id)
	if err != nil {
		return toolkit.Result{}, apperr.Wrap(apperr.Internal, err)
	}
	if !ok {
		return toolkit.Result{}, apperr.New(apperr.NotFound, "field", "id")
	}
	// 秘密の置き換えは全文に行い、そのあとの文字列を切る（切り口にかかった秘密の断片を残さない）。
	text, secret := safety.RedactSecrets(tc.Output)
	runes := []rune(text)
	out := toolOutputJSON{
		Pane: local, ID: tc.ID, Tool: tc.Tool, State: string(tc.State), ErrorReason: errorReason(tc), LogID: logID,
		CallLine: tc.CallLine, ResultLine: resultLine(tc), Offset: offset, TotalChars: len(runes), ContainsSecret: secret,
	}
	if offset < len(runes) {
		end := min(offset+limit, len(runes))
		out.Text = string(runes[offset:end])
		if end < len(runes) {
			out.Truncated, out.NextOffset = true, &end
		}
	}
	return toolkit.MarshalResult(out)
}

// toolCallView は ToolCall を一覧の 1 件にする。input_summary・output は秘密に見える値を置き換えてから切る。
func toolCallView(tc agent.ToolCall) toolCallJSON {
	input, s1 := safety.RedactSecrets(tc.InputSummary)
	output, s2 := safety.RedactSecrets(tc.Output)
	j := toolCallJSON{
		ID: tc.ID, Tool: tc.Tool, StartedAt: timeString(tc.StartedAt), FinishedAt: timeString(tc.FinishedAt),
		State: string(tc.State), ErrorReason: errorReason(tc), CallLine: tc.CallLine, ResultLine: resultLine(tc), ContainsSecret: s1 || s2,
	}
	j.InputSummary, j.InputTruncated = headRunes(input, summaryMax)
	j.Output, j.OutputChars, j.OutputTruncated = tailRunes(output, excerptMax)
	return j
}

func errorReason(tc agent.ToolCall) string {
	if tc.Interrupted {
		return interrupted
	}
	return ""
}

func resultLine(tc agent.ToolCall) *int {
	if tc.ResultLine == 0 {
		return nil
	}
	return &tc.ResultLine
}

func timeString(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.Local().Format(time.RFC3339)
	return &s
}

// headRunes は s の先頭 n 字。切ったら truncated。
func headRunes(s string, n int) (string, bool) {
	if r := []rune(s); len(r) > n {
		return string(r[:n]), true
	}
	return s, false
}

// tailRunes は s の末尾 n 字と s の全体の字数。切ったら truncated。
func tailRunes(s string, n int) (out string, chars int, truncated bool) {
	r := []rune(s)
	if len(r) > n {
		return string(r[len(r)-n:]), len(r), true
	}
	return s, len(r), false
}
