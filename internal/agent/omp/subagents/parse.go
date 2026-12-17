package subagents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// subSummary はサブエージェント 1 件の記録を最後まで読んだ結果（時刻に依存しない部分）。
type subSummary struct {
	start, last time.Time // session の記録の時刻、最後の行の時刻
	parentStem  string    // 親の記録のファイル名（`.jsonl` なし）
	exited      bool      // session_exit が書かれている（omp が正常に片付けた）
	role, stop  string    // 最後のやり取り（user・toolResult・assistant）と assistant の stopReason。まだ無ければ空
	stage       string
	pct         *int
	ctx         int
	cost        float64
}

// subRecord は記録の行のうち、読む項目。
type subRecord struct {
	Type          string    `json:"type"`
	CustomType    string    `json:"customType"`
	Timestamp     string    `json:"timestamp"`
	ParentSession string    `json:"parentSession"`
	Purpose       string    `json:"purpose"`
	Usage         *subUsage `json:"usage"`
	Completion    *struct {
		Reply string `json:"reply"`
	} `json:"completion"`
	Message *struct {
		Role       string    `json:"role"`
		StopReason string    `json:"stopReason"`
		Usage      *subUsage `json:"usage"`
	} `json:"message"`
}

type subUsage struct {
	TotalTokens int `json:"totalTokens"`
	Cost        struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

// parseSub は path を最後まで読む。先頭の 3 行までに親のある session の行が無ければ、サブエージェントの記録ではない（ok=false）。
// 末尾の書きかけの行・読めない行は飛ばす。
func parseSub(path string) (subSummary, bool) {
	f, err := os.Open(path) //nolint:gosec // 名前は /proc/<pid>/fd が指す、~/.omp/agent/sessions の下のセッションのフォルダの中だけ
	if err != nil {
		return subSummary{}, false
	}
	defer func() { _ = f.Close() }()
	var sum subSummary
	sawSession := false
	r := bufio.NewReaderSize(f, 64<<10)
	for n := 0; ; n++ {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			sawSession = sum.apply(line, sawSession)
			if !sawSession && n >= 2 {
				return subSummary{}, false
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return subSummary{}, false
			}
			break
		}
	}
	return sum, sawSession
}

// apply は記録の 1 行を反映する。session の行（親のあるもの）を読んだら true を返す（読む前から true なら true のまま）。
func (s *subSummary) apply(line []byte, sawSession bool) bool {
	var rec subRecord
	switch {
	case bytes.HasPrefix(line, []byte(`{"type":"session"`)),
		bytes.HasPrefix(line, []byte(`{"type":"message"`)),
		bytes.HasPrefix(line, []byte(`{"type":"model_usage"`)),
		bytes.HasPrefix(line, []byte(`{"type":"custom"`)) && bytes.Contains(line, []byte(`"session_exit"`)):
	default:
		return sawSession
	}
	if json.Unmarshal(line, &rec) != nil {
		return sawSession
	}
	at, _ := time.Parse(time.RFC3339Nano, rec.Timestamp)
	switch rec.Type {
	case "session":
		if rec.ParentSession == "" {
			return sawSession
		}
		s.parentStem = strings.TrimSuffix(filepath.Base(rec.ParentSession), ".jsonl")
		s.start = at
		return true
	case "message":
		if rec.Message == nil {
			return sawSession
		}
		if u := rec.Message.Usage; u != nil {
			s.cost += u.Cost.Total
			if rec.Message.Role == "assistant" {
				s.ctx = u.TotalTokens
			}
		}
		switch rec.Message.Role {
		case "user", "toolResult", "assistant":
			s.role, s.stop = rec.Message.Role, rec.Message.StopReason
		default:
			return sawSession
		}
	case "model_usage":
		if rec.Usage != nil {
			s.cost += rec.Usage.Cost.Total
		}
		if rec.Purpose == "task-completion-probe" && rec.Completion != nil {
			s.setProgress(rec.Completion.Reply)
		}
		return sawSession
	case "custom":
		if rec.CustomType != "session_exit" {
			return sawSession
		}
		// 片付けの記録は、サブエージェントの仕事の時刻ではない（omp は終わってからだいぶ後に書くことがある）。last・経過・残す時間の起点にしない。
		s.exited = true
		return sawSession
	}
	if at.After(s.last) {
		s.last = at
	}
	return sawSession
}

// setProgress はサブエージェントの進捗の報告（task-completion-probe の応答。`{"pct": 70, "stage": "...", ...}`）を反映する。読めなければ前の値のまま。
func (s *subSummary) setProgress(reply string) {
	i, j := strings.IndexByte(reply, '{'), strings.LastIndexByte(reply, '}')
	if i < 0 || j < i {
		return
	}
	var p struct {
		Pct   *float64 `json:"pct"`
		Stage string   `json:"stage"`
	}
	if json.Unmarshal([]byte(reply[i:j+1]), &p) != nil || (p.Pct == nil && p.Stage == "") {
		return
	}
	s.stage, s.pct = p.Stage, nil
	if p.Pct != nil && !math.IsNaN(*p.Pct) {
		v := int(math.Round(min(max(*p.Pct, 0), 100)))
		s.pct = &v
	}
}

// recentFiles は changes.jsonl（omp の書き換えの記録）の末尾から、書き換えた主体（agent）ごとの最後のファイルのパスを返す。読めなければ空。
func recentFiles(path string) map[string]string {
	f, err := os.Open(path) //nolint:gosec // 名前は /proc/<pid>/fd が指すセッションのフォルダの中だけ
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	trimmed := false
	if st, err := f.Stat(); err == nil && st.Size() > changesTailBytes {
		if _, err := f.Seek(-changesTailBytes, io.SeekEnd); err != nil {
			return nil
		}
		trimmed = true
	}
	r := bufio.NewReaderSize(f, 64<<10)
	if trimmed {
		_, _ = r.ReadBytes('\n') // 読み始めで切れた行
	}
	out := map[string]string{}
	for {
		line, err := r.ReadBytes('\n')
		var c struct {
			Agent string `json:"agent"`
			Path  string `json:"path"`
		}
		if json.Unmarshal(line, &c) == nil && c.Agent != "" && c.Path != "" {
			out[c.Agent] = c.Path
		}
		if err != nil {
			return out
		}
	}
}
