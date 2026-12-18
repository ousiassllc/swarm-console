package agent

import "time"

// ToolCallState はツール呼び出し 1 件の状態（ToolCallProbe）。
type ToolCallState string

// ツール呼び出しの状態。
const (
	// ToolCallRunning は結果がまだ無く、エージェントが実行を待っている。
	ToolCallRunning ToolCallState = "running"
	// ToolCallDone は結果が返った（失敗の印なし）。
	ToolCallDone ToolCallState = "done"
	// ToolCallError は結果が失敗として返った、または結果が無いまま止まった（Interrupted）。
	ToolCallError ToolCallState = "error"
)

// ToolCall はペインのエージェントが行ったツール呼び出し 1 件（ToolCallProbe。Issue #227）。
// 文字列（InputSummary・Output）は記録の生の値。秘密の伏せ字・切り詰めは呼び出し側（tools 層）が行う。
type ToolCall struct {
	// ID は呼び出しの識別子（1 つの記録の中で一意）。
	ID   string
	Tool string
	// StartedAt は呼び出しを記録した時刻。FinishedAt は結果を記録した時刻（結果が無ければゼロ）。
	StartedAt  time.Time
	FinishedAt time.Time
	State      ToolCallState
	// Interrupted は結果が無いまま止まったこと（State は error）。
	Interrupted  bool
	InputSummary string
	// Output は結果の本文（text の部分をつないだもの）。結果が無ければ空。
	Output string
	// CallLine・ResultLine は記録の jsonl の 1 始まりの行番号。結果が無ければ ResultLine は 0。
	CallLine   int
	ResultLine int
}

// ToolCallPage は ToolCalls の 1 ページ。
type ToolCallPage struct {
	// LogID は記録の jsonl のファイル名から `.jsonl` を除いたもの。記録が見つからなければ空（Calls も空）。
	LogID string
	// Calls は呼び出しの古い順（同じ行の並列の呼び出しは記録の順）。
	Calls []ToolCall
	// NextBefore は、まだ古い呼び出しがあるときの、次のページの before に渡す値（Calls の最も古い CallLine）。無ければ 0。
	NextBefore int
}

// ToolCallProbe は、エージェントのツール呼び出しが会話の記録のファイルに残るとき、その記録を読む（omp。Issue #227）。
// pane_tool_calls・pane_tool_output が、エージェント名ごとに引く（toolkit.Deps.ToolProbes）。Claude Code・Codex も同じ形で足せる（載っていないエージェントは unsupported_agent）。
type ToolCallProbe interface {
	// ToolCalls は pid のエージェントの記録から、CallLine が before より小さい（before が 0 なら全部）呼び出しのうち新しいほうの最大 limit 件を返す。
	// 同じ行の並列の呼び出しは分けず、1 つの行だけで limit を超えるときはその行の呼び出しを全部返す。記録が無ければ空のページ。
	ToolCalls(pid, limit, before int) (ToolCallPage, error)
	// ToolOutput は pid のエージェントの記録から、id の呼び出しを（Output つきで）返す。無ければ ok=false。
	ToolOutput(pid int, id string) (call ToolCall, logID string, ok bool, err error)
}
