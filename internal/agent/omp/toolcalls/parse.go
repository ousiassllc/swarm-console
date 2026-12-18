package toolcalls

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

var messagePrefix = []byte(`{"type":"message"`)

// summaryMax は input_summary の元にする入力の長さの上限（字）。見せる長さの上限は呼び出し側が決める。
const summaryMax = 8192

// summaryKeys は入力の要約に使う引数。先に見つかった文字列の値を要約にする。
var summaryKeys = []string{"command", "cmd", "path", "file_path", "pattern", "query", "url", "task", "description", "prompt"}

// ignoredArgs は要約から外す引数（omp が足す意図の文。ツールの入力ではない）。
var ignoredArgs = map[string]bool{"i": true, "intent": true}

// record は記録の 1 行（"type":"message"）のうち読む項目。
type record struct {
	Timestamp string `json:"timestamp"`
	Message   struct {
		Role       string          `json:"role"`
		StopReason string          `json:"stopReason"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"toolCallId"`
		IsError    bool            `json:"isError"`
	} `json:"message"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// call はモデルのツールの呼び出し 1 つ。
type call struct {
	id, tool, input string
}

// parseRecord は line が message の行なら読む。読めない行・message でない行は ok=false。
func parseRecord(line []byte) (r record, ok bool) {
	if !bytes.HasPrefix(line, messagePrefix) || json.Unmarshal(line, &r) != nil {
		return record{}, false
	}
	return r, true
}

// at は行の時刻。読めなければゼロ。
func (r record) at() time.Time {
	t, err := time.Parse(time.RFC3339Nano, r.Timestamp)
	if err != nil {
		return time.Time{}
	}
	return t
}

// blocks は content をブロックの配列として読む（文字列なら text のブロック 1 つ）。
func (r record) blocks() []block {
	var text string
	if json.Unmarshal(r.Message.Content, &text) == nil {
		return []block{{Type: "text", Text: text}}
	}
	var bs []block
	if json.Unmarshal(r.Message.Content, &bs) != nil {
		return nil
	}
	return bs
}

// calls は assistant の行のツールの呼び出し（記録の順）。
func (r record) calls() []call {
	var out []call
	for _, b := range r.blocks() {
		if b.Type == "toolCall" && b.ID != "" {
			out = append(out, call{id: b.ID, tool: b.Name, input: summarize(b.Arguments)})
		}
	}
	return out
}

// text は toolResult の行の本文（text のブロックを改行でつないだもの）。
func (r record) text() string {
	var parts []string
	for _, b := range r.blocks() {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// summarize は呼び出しの引数の要約。summaryKeys の最初の文字列の値、無ければ（意図を除いた）引数の JSON を 1 行にしたもの。
func summarize(args json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return ""
	}
	for _, k := range summaryKeys {
		var s string
		if json.Unmarshal(m[k], &s) == nil && s != "" {
			return clip(s)
		}
	}
	for k := range m {
		if ignoredArgs[k] {
			delete(m, k)
		}
	}
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m) // キーは辞書順
	if err != nil {
		return ""
	}
	return clip(string(b))
}

func clip(s string) string {
	if r := []rune(s); len(r) > summaryMax {
		return string(r[:summaryMax])
	}
	return s
}
