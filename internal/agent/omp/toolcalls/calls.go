package toolcalls

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// group は assistant の 1 行（1 つのモデルの応答）の、ツールの呼び出しをまとめたもの。
type group struct {
	line  int
	at    time.Time
	stop  string
	later bool // この行より後に user・assistant の行がある（呼び出しの後に会話が進んだ）
	calls []call
}

// resultRef は toolResult の行。本文は必要になるまで読まない（off・n は行の位置）。
type resultRef struct {
	line  int
	at    time.Time
	isErr bool
	off   int64
	n     int
}

// sessionLog は読んでいる記録。size は開いた時点の大きさ（そのあと書き足された分は読まない）。
type sessionLog struct {
	f    *os.File
	size int64
	id   string
}

func openLog(path string) (*sessionLog, error) {
	f, err := os.Open(path) //nolint:gosec // 名前は /proc/<pid>/fd が指す、~/.omp/agent/sessions の下のセッションの記録だけ
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &sessionLog{f: f, size: st.Size(), id: strings.TrimSuffix(filepath.Base(path), ".jsonl")}, nil
}

// walk は記録の message の行を新しいほうから visit に渡す。later は、その行より後に user・assistant の行があるか。
func (l *sessionLog) walk(visit func(no int, off int64, line []byte, r record, later bool) bool) error {
	later := false
	return eachLineReverse(l.f, l.size, func(no int, off int64, line []byte) bool {
		r, ok := parseRecord(line)
		if !ok {
			return true
		}
		if !visit(no, off, line, r, later) {
			return false
		}
		if r.Message.Role == "user" || r.Message.Role == "assistant" {
			later = true
		}
		return true
	})
}

// output は ref の行を読み直して本文を返す。
func (l *sessionLog) output(ref resultRef) (string, error) {
	buf := make([]byte, ref.n)
	if err := readFull(l.f, buf, ref.off); err != nil {
		return "", err
	}
	r, ok := parseRecord(buf)
	if !ok {
		return "", io.ErrUnexpectedEOF
	}
	return r.text(), nil
}

// List は path の記録（空なら空のページ）の、行番号が before より小さい（before が 0 なら全部）ツール呼び出しのうち新しいほうの最大 limit 件を古い順で返す。
// 同じ行の並列の呼び出しは分けず、1 つの行だけで limit を超えるときはその行の呼び出しを全部返す。
func List(path string, limit, before int) (agent.ToolCallPage, error) {
	if path == "" {
		return agent.ToolCallPage{}, nil
	}
	l, err := openLog(path)
	if err != nil {
		return agent.ToolCallPage{}, err
	}
	defer func() { _ = l.f.Close() }()
	results := map[string]resultRef{}
	var groups []group // 新しい順
	total, more := 0, false
	err = l.walk(func(no int, off int64, line []byte, r record, later bool) bool {
		switch r.Message.Role {
		case "toolResult":
			if _, dup := results[r.Message.ToolCallID]; !dup && r.Message.ToolCallID != "" {
				results[r.Message.ToolCallID] = resultRef{line: no, at: r.at(), isErr: r.Message.IsError, off: off, n: len(line)}
			}
		case "assistant":
			calls := r.calls()
			if len(calls) == 0 || (before > 0 && no >= before) {
				return true
			}
			if total > 0 && total+len(calls) > limit {
				more = true
				return false
			}
			groups = append(groups, group{line: no, at: r.at(), stop: r.Message.StopReason, later: later, calls: calls})
			total += len(calls)
		}
		return true
	})
	if err != nil {
		return agent.ToolCallPage{}, err
	}
	page := agent.ToolCallPage{LogID: l.id, Calls: make([]agent.ToolCall, 0, total)}
	for i := len(groups) - 1; i >= 0; i-- {
		for _, c := range groups[i].calls {
			tc, err := l.toolCall(groups[i], c, results)
			if err != nil {
				return agent.ToolCallPage{}, err
			}
			page.Calls = append(page.Calls, tc)
		}
	}
	if more {
		page.NextBefore = groups[len(groups)-1].line
	}
	return page, nil
}

// Output は path の記録から id の呼び出しを探す。無ければ（path が空のときも）ok=false。logID は記録の識別子。
func Output(path, id string) (tc agent.ToolCall, logID string, ok bool, err error) {
	if path == "" {
		return agent.ToolCall{}, "", false, nil
	}
	l, err := openLog(path)
	if err != nil {
		return agent.ToolCall{}, "", false, err
	}
	defer func() { _ = l.f.Close() }()
	idb := []byte(id)
	results := map[string]resultRef{}
	var found *group
	var which call
	err = l.walk(func(no int, off int64, line []byte, r record, later bool) bool {
		if !bytes.Contains(line, idb) {
			return true
		}
		switch r.Message.Role {
		case "toolResult":
			if r.Message.ToolCallID == id {
				results[id] = resultRef{line: no, at: r.at(), isErr: r.Message.IsError, off: off, n: len(line)}
			}
		case "assistant":
			for _, c := range r.calls() {
				if c.id == id {
					found, which = &group{line: no, at: r.at(), stop: r.Message.StopReason, later: later}, c
					return false
				}
			}
		}
		return true
	})
	if err != nil || found == nil {
		return agent.ToolCall{}, "", false, err
	}
	tc, err = l.toolCall(*found, which, results)
	return tc, l.id, err == nil, err
}

// toolCall は呼び出し c（g の行）と、あれば結果から ToolCall を作る。
// 結果が無いとき、応答が toolUse で終わり、そのあと会話が進んでいなければ実行中。そうでなければ結果が無いまま止まった。
func (l *sessionLog) toolCall(g group, c call, results map[string]resultRef) (agent.ToolCall, error) {
	tc := agent.ToolCall{ID: c.id, Tool: c.tool, StartedAt: g.at, InputSummary: c.input, CallLine: g.line}
	res, ok := results[c.id]
	switch {
	case ok:
		out, err := l.output(res)
		if err != nil {
			return agent.ToolCall{}, err
		}
		tc.Output, tc.FinishedAt, tc.ResultLine = out, res.at, res.line
		tc.State = agent.ToolCallDone
		if res.isErr {
			tc.State = agent.ToolCallError
		}
	case g.stop == "toolUse" && !g.later:
		tc.State = agent.ToolCallRunning
	default:
		tc.State, tc.Interrupted = agent.ToolCallError, true
	}
	return tc, nil
}
