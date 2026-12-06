// Package transcript は omp のセッションの記録（~/.omp/agent/sessions の jsonl）の末尾を読み、やり取り（指示・応答・ツールの呼び出し）と、
// ask ツールの質問を取り出す。omp の画面（capture-pane）が使えない tern の画面（TSP）の読み取りの土台（Issue #121）。
package transcript

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"time"
)

var messagePrefix = []byte(`{"type":"message"`)

// transcriptMessages は画面を組み立てるために読むやり取りの上限（新しいほうから）。
const transcriptMessages = 40

// Message は会話の記録のやり取り 1 つ（"type":"message" の行）。
type Message struct {
	At    time.Time
	Role  string // user | assistant | toolResult（ほかの役は読まない）
	Stop  string // assistant の stopReason（toolUse・stop・aborted・error など）
	Text  string // text の部分をつないだもの
	Calls []Call
	// CallID は toolResult の toolCallId（どの呼び出しの結果か）。
	CallID string
	// Answers は ask の toolResult の details.answers の answer（質問の順の答えの文言）。取り消されたなどで答えが無ければ nil。
	Answers []string
}

// Call はモデルのツールの呼び出し。
type Call struct {
	ID     string
	Name   string
	Intent string
	Args   json.RawMessage
}

// rawMessage は記録の行のうち、読む項目。content は文字列か、ブロックの配列。
type rawMessage struct {
	Timestamp string `json:"timestamp"`
	Message   struct {
		Role       string          `json:"role"`
		StopReason string          `json:"stopReason"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"toolCallId"`
		ToolName   string          `json:"toolName"`
		Details    json.RawMessage `json:"details"`
	} `json:"message"`
}

// askDetails は ask の toolResult の details のうち、読む項目（omp v19 の `{answers: [{name, question, answer}]}`）。
type askDetails struct {
	Answers []struct {
		Answer string `json:"answer"`
	} `json:"answers"`
}

type rawBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Intent    string          `json:"intent"`
	Arguments json.RawMessage `json:"arguments"`
}

// Read は path の末尾から、新しいほうの最大 transcriptMessages 個のやり取りを古い順で返す。
// ファイルが読めないときは ok=false。やり取りが 1 つも無い（起動しただけ）ときは ok=true で空。
func Read(path string) (msgs []Message, ok bool) {
	f, err := os.Open(path) //nolint:gosec // 名前は /proc/<pid>/fd が指す、~/.omp/agent/sessions の下のセッションの記録だけ
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	err = GrowTail(f, TailMin, TailMax, func(buf []byte, _ bool) bool {
		msgs = parseMessages(buf)
		return len(msgs) > 0
	})
	if err != nil {
		return nil, false
	}
	return msgs, true
}

// parseMessages は記録の行から、新しいほうの最大 transcriptMessages 個のやり取りを古い順で返す。
func parseMessages(buf []byte) []Message {
	var rev []Message
	for end := len(buf); end > 0 && len(rev) < transcriptMessages; {
		start := bytes.LastIndexByte(buf[:end], '\n') + 1
		line := buf[start:end]
		end = start - 1
		if !bytes.HasPrefix(line, messagePrefix) {
			continue
		}
		if m, ok := parseMessage(line); ok {
			rev = append(rev, m)
		}
	}
	msgs := make([]Message, len(rev))
	for i, m := range rev {
		msgs[len(rev)-1-i] = m
	}
	return msgs
}

// parseMessage は記録の 1 行を message にする。時刻が読めない・役が user・assistant・toolResult でないものは ok=false。
func parseMessage(line []byte) (Message, bool) {
	var r rawMessage
	if json.Unmarshal(line, &r) != nil {
		return Message{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, r.Timestamp)
	if err != nil {
		return Message{}, false
	}
	switch r.Message.Role {
	case "user", "assistant", "toolResult":
	default:
		return Message{}, false
	}
	m := Message{At: at, Role: r.Message.Role, Stop: r.Message.StopReason, CallID: r.Message.ToolCallID}
	if m.Role == "toolResult" && r.Message.ToolName == "ask" {
		m.Answers = askAnswers(r.Message.Details)
	}
	var text string
	if json.Unmarshal(r.Message.Content, &text) == nil {
		m.Text = text
		return m, true
	}
	var blocks []rawBlock
	if json.Unmarshal(r.Message.Content, &blocks) != nil {
		return m, true
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "toolCall":
			m.Calls = append(m.Calls, Call{ID: b.ID, Name: b.Name, Intent: b.Intent, Args: b.Arguments})
		}
	}
	m.Text = strings.Join(parts, "\n")
	return m, true
}

// askAnswers は ask の toolResult の details から答えの文言を質問の順で返す。読めない・答えが無ければ nil。
func askAnswers(raw json.RawMessage) []string {
	var d askDetails
	if len(raw) == 0 || json.Unmarshal(raw, &d) != nil || len(d.Answers) == 0 {
		return nil
	}
	out := make([]string, len(d.Answers))
	for i, a := range d.Answers {
		out[i] = a.Answer
	}
	return out
}

// AskResult は callID の ask の呼び出しの結果を探し、記録された答え（取り消されたなどで無ければ nil）を返す。結果がまだ無ければ ok=false。
func AskResult(msgs []Message, callID string) (answers []string, ok bool) {
	if callID == "" {
		return nil, false
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if m := msgs[i]; m.Role == "toolResult" && m.CallID == callID {
			return m.Answers, true
		}
	}
	return nil, false
}

// InTurn は最後のやり取りで番が終わっていないか。ユーザーの指示・ツールの結果・ツールの呼び出し（assistant で stopReason=toolUse）は番の途中
// （omp アダプタの session.go の lastTurnIn と同じ規則）。やり取りが無ければ false。
func InTurn(msgs []Message) bool {
	if len(msgs) == 0 {
		return false
	}
	last := msgs[len(msgs)-1]
	switch last.Role {
	case "user", "toolResult":
		return true
	default:
		return last.Stop == "toolUse"
	}
}

// PendingAsk は番の途中で、最後のやり取りが ask ツールの呼び出し（結果がまだ無い）ならその呼び出しを返す。
func PendingAsk(msgs []Message) (Call, bool) {
	if len(msgs) == 0 || !InTurn(msgs) {
		return Call{}, false
	}
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" {
		return Call{}, false
	}
	for i := len(last.Calls) - 1; i >= 0; i-- {
		if last.Calls[i].Name == "ask" {
			return last.Calls[i], true
		}
	}
	return Call{}, false
}

// TurnStart は進行中の番の始まり（最後のユーザーの指示の時刻）。見つからなければ読んだ最初のやり取りの時刻。
func TurnStart(msgs []Message) time.Time {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i].At
		}
	}
	if len(msgs) > 0 {
		return msgs[0].At
	}
	return time.Time{}
}

// LastCall は最後のやり取り（ツールの結果を除く）が assistant のツールの呼び出しなら、その呼び出しの最後を返す。
func LastCall(msgs []Message) (Call, bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "toolResult" {
			continue
		}
		if msgs[i].Role == "assistant" && len(msgs[i].Calls) > 0 {
			return msgs[i].Calls[len(msgs[i].Calls)-1], true
		}
		return Call{}, false
	}
	return Call{}, false
}
