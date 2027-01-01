// Package screencheck は pane の操作が使う、送る本文と送ったあとの画面（行の並び）の判定を持つ。状態は持たない。
package screencheck

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// inputAreaLines は入力欄とみなす画面の下側の非空行数（受理確認用）。
const inputAreaLines = 6

// promptSuffixes はシェルのプロンプトらしい行の末尾。❮ は tide（fish）の vi モード記号で、
// key bindings の設定によっては通常の入力待ちでもこの記号になる。
var promptSuffixes = []string{"$", "#", "%", ">", "❯", "❮", "➜", "»"}

// maxPromptLines は枠付きプロンプトとして認める最大の行数（fish・starship の 2〜3 行）。
const maxPromptLines = 3

// PromptOnly は画面が「エージェントが消え、シェルのプロンプトだけ」か。
// 非空行が 1 行以下で、あるならプロンプトらしい行（~ を含むか、$ # % > などで終わる）。
// 複数行は、枠付きプロンプト（framedPrompt）だけ認める。
func PromptOnly(lines []string, adapters map[string]agent.Adapter) bool {
	var nonBlank []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			nonBlank = append(nonBlank, t)
		}
	}
	if len(nonBlank) > 1 && !framedPrompt(nonBlank) {
		return false
	}
	scr := agent.NewScreen(lines)
	for _, ad := range adapters {
		if ad != nil && ad.MatchScreen(scr) {
			return false
		}
	}
	if len(nonBlank) == 0 {
		return true
	}
	if len(nonBlank) > 1 {
		return true
	}
	l := nonBlank[0]
	if strings.Contains(l, "~") {
		return true
	}
	for _, s := range promptSuffixes {
		if strings.HasSuffix(l, s) {
			return true
		}
	}
	return false
}

// framedPrompt は非空行（前後の空白は除去済み）が、1 つの枠付きプロンプトか。
// 先頭行が上枠（╭┌╔┏）で始まり ~ を含み、末尾行が下枠（╰└╚┗）で始まって promptSuffixes のどれかで終わる。
// 間の行は無いか、縦線（│├┃║）だけ。枠の中に出力があれば片付いていない。
// tide の右の枠（tide_right_prompt_frame_enabled）のように、先頭行が ╮┐╗┓、末尾行が ╯┘╝┛ で終わって
// 右端まで閉じていてもよい（両方そろったときだけ）。末尾行は閉じ括り（水平線・空白・╯┘╝┛）を除いた
// 残りがプロンプトの記号で終わること。出力や入力が残っていれば記号で終わらず、片付いていない。
func framedPrompt(nonBlank []string) bool {
	n := len(nonBlank)
	first, last := nonBlank[0], nonBlank[n-1]
	if n > maxPromptLines || !startsWithAny(first, "╭┌╔┏") || !startsWithAny(last, "╰└╚┗") || !strings.Contains(first, "~") {
		return false
	}
	closed := endsWithAny(first, "╮┐╗┓")
	if closed != endsWithAny(last, "╯┘╝┛") {
		return false
	}
	if closed {
		last = strings.TrimRight(strings.TrimRight(last, "╯┘╝┛"), " ─━═")
	}
	if !slices.ContainsFunc(promptSuffixes, func(s string) bool { return strings.HasSuffix(last, s) }) {
		return false
	}
	for _, l := range nonBlank[1 : n-1] {
		if strings.Trim(l, "│├┃║ ") != "" {
			return false
		}
	}
	return true
}

// endsWithAny は s が set のどれかの文字で終わるか。
func endsWithAny(s, set string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r != utf8.RuneError && strings.ContainsRune(set, r)
}

// startsWithAny は s が set のどれかの文字で始まるか。
func startsWithAny(s, set string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r != utf8.RuneError && strings.ContainsRune(set, r)
}

// OnScreen は text の最後の非空行の末尾（30 字）が画面の下側（入力欄）にまだ残っているか。
func OnScreen(lines []string, text string) bool {
	parts := strings.Split(strings.TrimRight(text, " \t\r\n"), "\n")
	tail := strings.TrimSpace(parts[len(parts)-1])
	if rs := []rune(tail); len(rs) > 30 {
		tail = string(rs[len(rs)-30:])
	}
	if tail == "" {
		return false
	}
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < inputAreaLines; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		seen++
		if strings.Contains(lines[i], tail) {
			return true
		}
	}
	return false
}

// InInput は、入力欄の文字 input に text が残っているか（折り返しを吸収するため空白を除いて比べる）。
// 末尾 30 字が input の末尾と一致すること。別の文にも含まれうる短い text（Distinctive でない）は、全体が一致すること。
func InInput(input, text string) bool {
	in, want := squash(input), squash(text)
	if !Distinctive(text) {
		return want != "" && in == want
	}
	if rs := []rune(want); len(rs) > 30 {
		want = string(rs[len(rs)-30:])
	}
	return strings.HasSuffix(in, want)
}

func squash(s string) string { return strings.Join(strings.Fields(s), "") }

// recordMinRunes は、会話の記録を受理の根拠にする本文の最小の長さ（空白を除いた文字数）。
// 記録との照合は部分一致なので、短い本文（"y" など）は別の指示にも含まれる。短い本文は画面だけで確かめる。
const recordMinRunes = 16

// Distinctive は text が、部分一致の照合で別の指示と取り違えにくい長さか。
func Distinctive(text string) bool {
	n := 0
	for _, r := range text {
		if !unicode.IsSpace(r) {
			if n++; n >= recordMinRunes {
				return true
			}
		}
	}
	return false
}

// SplitSlashCommand は text が /スキル名 で始まり、2 行目以降に本文があるとき、1 行目と、改行から後ろ（改行を含む）に分ける。
func SplitSlashCommand(text string) (first, rest string, ok bool) {
	first, body, found := strings.Cut(text, "\n")
	if !found || len(first) < 2 || first[0] != '/' || strings.TrimSpace(body) == "" {
		return "", "", false
	}
	return first, "\n" + body, true
}
