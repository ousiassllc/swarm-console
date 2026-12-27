// Package taskflag は dispatch_task の comment（追加条件の文）の先頭に並べた旗を読む、文字列だけの部品を持つ。
package taskflag

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLeading は Leading が取り出す旗の上限。
const MaxLeading = 8

var (
	flagRE = regexp.MustCompile(`^\s*(--[a-z][a-z0-9-]*)`)
	// flagWordRE は語の全体が値なしの旗 1 つ。
	flagWordRE = regexp.MustCompile(`^--[a-z][a-z0-9-]*$`)
	// baseFlagRE は単語として現れる --base / --base=（前後が英数字・_・- でない。--baseline や --base-dir には当たらない）。
	baseFlagRE = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])--base(?:$|[^A-Za-z0-9_-])`)
	// valueFlagRE は pr-batch の値つきの旗（--review fix|ai・--max-fix <数>）1 つ。直後は空白か末尾だけ。
	valueFlagRE = regexp.MustCompile(`^\s*(--review\s+(?:fix|ai)|--max-fix\s+[0-9]{1,3})(?:\s|$)`)
	// badValueFlagRE は値の形に合わない先頭の --review・--max-fix（--review x・--max-fix abc・--review=fix・値なし）。
	badValueFlagRE = regexp.MustCompile(`^\s*--(?:review|max-fix)(?:[\s=]|$)`)
)

// HasBase は comment のどこかに --base（--base=）があるか。ベースは base 引数だけで渡す（command に付く --base と二重にならない）。
func HasBase(comment string) bool { return baseFlagRE.MatchString(comment) }

// Leading は comment の先頭に並んだ値なしのフラグ（--single-pr など）を、MaxLeading 個まで取り出す。
// フラグは「--」＋小文字英数字とハイフンで、直後が行末・空白・ASCII 以外の字のときだけ（--a=b や --a_b は止まる）。
// 取り出したフラグも comment 全文も、そのまま末尾の条件に残る。
func Leading(comment string) []string {
	var flags []string
	rest := comment
	for len(flags) < MaxLeading {
		m := flagRE.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		end := m[3]
		if r, _ := utf8.DecodeRuneInString(rest[end:]); end < len(rest) && !unicode.IsSpace(r) && r < utf8.RuneSelf {
			break
		}
		flags = append(flags, rest[m[2]:end])
		rest = rest[end:]
	}
	return flags
}

// HasText は comment に、値なしの旗でない語があるか（空白・全角空白・改行だけ、旗だけは false）。
func HasText(comment string) bool {
	for word := range strings.FieldsSeq(comment) {
		if !flagWordRE.MatchString(word) {
			return true
		}
	}
	return false
}

// PR フローの旗。この順で command に並べる。
const (
	FlagFix          = "--fix"
	FlagPostComments = "--post-comments"
	FlagMerge        = "--merge"
)

var prFlowFlags = []string{FlagFix, FlagPostComments, FlagMerge}

// HeadRE は PR の head（40 桁の小文字 hex の完全 SHA）の形。
var HeadRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// PRFlow は comment の 1 行目が旗だけでできているときに、その旗（--fix・--post-comments・--merge）を、この順・重複なしで返す。
// 1 行目は半角スペース・タブだけで区切った語（全角スペース U+3000 などは区切りにしない。それを含む語は旗でないので、旗を 1 つも読まない）で、すべてが --fix・--post-comments・--merge のどれか、または --head <40 桁の小文字 hex>（1 回まで）でなければならない。
// 1 語でも違えば（旗のあとに文が続く・知らない旗・--merge=true・--merge。・--head の値が SHA でない）、1 行目は文として扱い、旗を 1 つも読まない
// （--merge でマージが許されるので、旗に見える語を拾わない）。2 行目以降は見ない。--head の値は head 引数と照らすために head で返す（command に写すのは head 引数）。
func PRFlow(comment string) (flags []string, head string) {
	first, _, _ := strings.Cut(comment, "\n")
	words := strings.FieldsFunc(first, func(r rune) bool { return r == ' ' || r == '\t' })
	var seen []string
	for i := 0; i < len(words); i++ {
		switch w := words[i]; {
		case slices.Contains(prFlowFlags, w):
			seen = append(seen, w)
		case w == "--head" && head == "" && i+1 < len(words) && HeadRE.MatchString(words[i+1]):
			i++
			head = words[i]
		default:
			return nil, ""
		}
	}
	for _, f := range prFlowFlags {
		if slices.Contains(seen, f) {
			flags = append(flags, f)
		}
	}
	return flags, head
}

// PRBatch は comment の先頭から --review <fix|ai>・--max-fix <0〜999> を、書いた順に取り出す（それぞれ 1 回まで）。
// ほかの旗・文に当たったらそこで止める（残りは末尾の条件になるだけ）。同じ旗が 2 回ある・値の形が不正なら ok は false。
func PRBatch(comment string) (flags []string, ok bool) {
	rest := comment
	seen := map[string]bool{}
	for {
		m := valueFlagRE.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		flag := strings.Join(strings.Fields(rest[m[2]:m[3]]), " ")
		name, _, _ := strings.Cut(flag, " ")
		if seen[name] {
			return nil, false
		}
		seen[name] = true
		flags = append(flags, flag)
		rest = rest[m[3]:]
	}
	if badValueFlagRE.MatchString(rest) {
		return nil, false
	}
	return flags, true
}
