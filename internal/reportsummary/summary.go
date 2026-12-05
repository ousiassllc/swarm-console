// Package reportsummary は最終報告の先頭にある「## 要点」ブロックを読み取って、構造化した要点（summary）にする
// （FR-R4・FR-STATE-3。Issue #176）。report_read と pane.idle_report の本文が同じ summary を持つ。
//
// 読むのは `## 要点` だけで、報告の残りは読まない・返さない。値は報告に書かれたまま（切り詰めるだけ）で、
// 書かれていない値・壊れた値を補わない。GitHub などへは問い合わせない。
package reportsummary

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	// WindowRunes は読み取る窓（report_read の text の上限と同じ 20,000 字）。ブロックはこの窓の中になければならない。
	WindowRunes = 20000
	// WindowBytes は窓ぶんを読むのに足りるバイト数。1 字は UTF-8 で最大 4 バイトで、上限字数ぶん＋1 字で切り詰めの判定ができる。
	WindowBytes = (WindowRunes + 1) * utf8.UTFMax
	// ValueRunes は 1 つの値の上限字数。超えたら切って Truncated を true にする。
	ValueRunes = 1000
)

// Heading は要点ブロックの見出し行。
const Heading = "## 要点"

// 要点のキー（Markdown 上の名前）。
const (
	KeyStatus   = "状態"
	KeyWhatDone = "やったこと"
	KeyResult   = "結果"
	KeyAsk      = "悠太さんに聞きたいこと"
	KeyNext     = "次の一手"
)

// Keys は要点の 4 つの必須キーとそのキーの JSON 名（summary のキー）。状態（KeyStatus）は任意で、ここには含めない。
var Keys = []struct{ Markdown, JSON string }{
	{KeyWhatDone, "what_done"},
	{KeyResult, "result"},
	{KeyAsk, "ask"},
	{KeyNext, "next"},
}

// 状態行（`- 状態: …`）の固定の値（Issue #180）。自動クローズが閉じるのは StatusDone のときだけで、ほかの値・無いときは閉じない。
// 「結果」などの自由文は読まない。
const (
	StatusDone    = "完了"
	StatusPending = "判断待ち"
	StatusFailed  = "失敗"
)

// Error はパースできなかった理由の固定語彙（summary.error）。
const (
	ErrMissingBlock   = "missing_block"   // 窓の中に `## 要点` の見出しが無い（ブロック無し・窓の外を含む）
	ErrTruncatedBlock = "truncated_block" // ブロックが窓の終わりまで続いていて、終わりが読めない
	ErrMissingKey     = "missing_key"     // 4 つのキーのどれかが無い
	ErrMalformedKey   = "malformed_key"   // 未知のキー・重複・`- キー: 値` の形でない行・空の値
	ErrUnreadable     = "unreadable"      // 報告ファイルを読めなかった（件を作る時だけ。report_read では exists:false）
)

// Summary は要点。OK が false のときは Error だけを持ち、値は 1 つも持たない。
type Summary struct {
	OK bool
	// Status は状態行の値（書かれたまま。切り詰めるだけ）。状態行が無ければ ""。固定の 3 つ以外の値もそのまま持つ（Done で見分ける）。
	Status    string
	WhatDone  string
	Result    string
	Ask       string
	Next      string
	Truncated bool   // いずれかの値を ValueRunes で切った
	Error     string // OK が false のときの理由（Err… の固定語彙）
}

// Done は要点が読めて、状態行がちょうど「完了」か。
func (s Summary) Done() bool { return s.OK && s.Status == StatusDone }

// Failed は読めなかったときの Summary。
func Failed(reason string) Summary { return Summary{Error: reason} }

// MarshalJSON は成功なら ok・status・what_done・result・ask・next・truncated、失敗なら ok・error だけを、この順で出す。
func (s Summary) MarshalJSON() ([]byte, error) {
	if !s.OK {
		return json.Marshal(struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}{false, s.Error})
	}
	return json.Marshal(struct {
		OK        bool   `json:"ok"`
		Status    string `json:"status"`
		WhatDone  string `json:"what_done"`
		Result    string `json:"result"`
		Ask       string `json:"ask"`
		Next      string `json:"next"`
		Truncated bool   `json:"truncated"`
	}{true, s.Status, s.WhatDone, s.Result, s.Ask, s.Next, s.Truncated})
}

// UnmarshalJSON は MarshalJSON の出力を読み戻す（受け手・テスト用）。
func (s *Summary) UnmarshalJSON(b []byte) error {
	var v struct {
		OK        bool   `json:"ok"`
		Status    string `json:"status"`
		WhatDone  string `json:"what_done"`
		Result    string `json:"result"`
		Ask       string `json:"ask"`
		Next      string `json:"next"`
		Truncated bool   `json:"truncated"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = Summary(v)
	return nil
}

// FromBytes は報告ファイルの先頭のバイト列（WindowBytes まで）から Summary を作る。UTF-8 として壊れた部分は U+FFFD に置き換える。
func FromBytes(b []byte) Summary {
	return Parse(strings.ToValidUTF8(string(b), "\uFFFD"))
}

// Parse は報告の本文（先頭の WindowRunes 字だけを読む）から要点ブロックを読む。
//
// ブロックは `## 要点` の見出し行（行末の空白は無視）から、次の空行か次の見出し（`#` で始まる行）まで。
// コードブロック（```・~~~）の中の見出しは数えない。ブロックの中の行は `- キー: 値`（`*` でも、`:` は全角も可）で、
// キーは 4 つを 1 回ずつと、任意の「状態」を 1 回まで。値は 1 行で、空は不可（無いときは「なし」と書く）。
func Parse(text string) Summary {
	cut := false
	if utf8.RuneCountInString(text) > WindowRunes {
		text, cut = string([]rune(text)[:WindowRunes]), true
	}
	lines := strings.Split(text, "\n")
	start := headingIndex(lines)
	if start < 0 {
		return Failed(ErrMissingBlock)
	}
	vals := map[string]string{}
	truncated, ended := false, false
	for i := start + 1; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t\r")
		if line == "" {
			if len(vals) == 0 {
				continue // 見出しと最初の項目のあいだの空行は許す
			}
			ended = true
			break
		}
		if strings.HasPrefix(line, "#") {
			ended = true
			break
		}
		key, val, ok := splitItem(line)
		if _, dup := vals[key]; !ok || dup || val == "" {
			return Failed(ErrMalformedKey)
		}
		if utf8.RuneCountInString(val) > ValueRunes {
			val, truncated = string([]rune(val)[:ValueRunes]), true
		}
		vals[key] = val
	}
	if !ended && cut {
		return Failed(ErrTruncatedBlock)
	}
	for _, k := range Keys {
		if _, ok := vals[k.Markdown]; !ok {
			return Failed(ErrMissingKey)
		}
	}
	return Summary{
		OK: true, Status: vals[KeyStatus], WhatDone: vals[KeyWhatDone], Result: vals[KeyResult], Ask: vals[KeyAsk], Next: vals[KeyNext],
		Truncated: truncated,
	}
}

// headingIndex は最初の見出し行の位置（無ければ -1）。コードブロックの中は数えない。
func headingIndex(lines []string) int {
	fence := ""
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		switch {
		case strings.HasPrefix(t, "```"):
			fence = "```"
		case strings.HasPrefix(t, "~~~"):
			fence = "~~~"
		case strings.TrimRight(l, " \t\r") == Heading:
			return i
		}
	}
	return -1
}

// splitItem は `- キー: 値` を分ける。キーが 4 つと「状態」のどれでもなければ ok=false（ok のときキーは必ずそのどれか）。
// 「状態」の行だけは、箇条書きの記号の無い `状態: 完了` も受ける（Issue #180 の書き方）。
func splitItem(line string) (key, val string, ok bool) {
	rest, bullet := strings.CutPrefix(line, "- ")
	if !bullet {
		rest, bullet = strings.CutPrefix(line, "* ")
	}
	i := strings.IndexAny(rest, ":：")
	if i < 0 {
		return "", "", false
	}
	key = strings.TrimSpace(rest[:i])
	sep, _ := utf8.DecodeRuneInString(rest[i:])
	val = strings.TrimSpace(rest[i+utf8.RuneLen(sep):])
	if key == KeyStatus {
		return key, val, true
	}
	if !bullet {
		return "", "", false
	}
	for _, k := range Keys {
		if k.Markdown == key {
			return key, val, true
		}
	}
	return "", "", false
}
