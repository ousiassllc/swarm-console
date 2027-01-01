// Package htmlform は omp の html フォーム（omp v19.8 の `ask`。Issue #242）の画面を読む。
//
// 枠の中身は、開いている質問の文と選択肢の行（`❯ ◉ ラベル`・`  ○ ラベル`・`☑`・`☐`、折り返しは 4 字下げ）、閉じた質問（`✓ 文`・`○ 文` と次の行の選択肢の並び）、`Submit` の行。
// 枠に収まらないときは中身がスクロールし、各行の右端にスクロールバー（`│`・`█`）が付く。
// 入力欄に下書きがあると、中身の下にスクロールバーの付かない注意の行（`… skips these questions …`）が付く。
package htmlform

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// RecommendedRE は選択肢の文言の末尾の ` (recommended)`。
var RecommendedRE = regexp.MustCompile(`(?i)\s*\(recommended\)\s*$`)

// JoinWrapped は折り返された行をつなぐ。折り返しの境目の両側が ASCII のときだけ空白を入れる（日本語は空白なしでつながる）。
func JoinWrapped(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		if b.Len() > 0 {
			last, _ := utf8.DecodeLastRuneInString(b.String())
			first, _ := utf8.DecodeRuneInString(p)
			if last < utf8.RuneSelf && first < utf8.RuneSelf {
				b.WriteByte(' ')
			}
		}
		b.WriteString(p)
	}
	return b.String()
}

var (
	inlineOptionRE = regexp.MustCompile(`^(❯ |  )([◉○☑☐]) (.*)$`)
	inlineFoldedRE = regexp.MustCompile(`^([✓○!]) (.*)$`)
	progressRE     = regexp.MustCompile(` · \d+ of (\d+) answered`)
)

// skipNotice は、入力欄の下書きを送ると質問を飛ばすときの注意の行の文言（omp の ASK_SKIP_NOTICE の一部。折り返されても残る部分）。
const skipNotice = "skips these"

const (
	inlineSubmit      = "❯ Submit"
	otherPrompt       = "Other:"
	otherPlaceholder  = "type your own"
	continuationSpace = "    " // 選択肢の折り返し・自由入力の続きの行の字下げ
)

// Card は質問カードの枠（title は上枠の行、body は上枠と下枠のあいだの行）を読む。html フォームでなければ isForm=false。
// form（会話の記録の全問。無ければ nil）があれば、開いている質問を突き合わせて記録の選択肢にする。
// 開いている質問の選択肢が見えない（Submit の行・文字の入力欄）ときは ok=false。
func Card(title string, body []string, form []agent.FormQuestion) (card agent.Card, ok, isForm bool) {
	rows, scrolled := inlineRows(body)
	if !isInline(rows) {
		card, ok = tailCard(title, rows, scrolled, form)
		return card, ok, ok
	}
	q, ok := parseInline(title, rows, scrolled)
	if !ok {
		return agent.Card{}, false, true
	}
	card, ok = bindInline(q, form)
	return card, ok, true
}

// SubmitFocused は html フォームのカーソルが Submit の行にあるか。行の右には `N flagged` が付くことがある。
func SubmitFocused(body []string) bool {
	rows, _ := inlineRows(body)
	return slices.ContainsFunc(rows, func(r string) bool { return r == inlineSubmit || strings.HasPrefix(r, inlineSubmit+"  ") })
}

// inlineRows は枠の中身の行（枠の罫線・余白・スクロールバーを除く）。scrolled は中身が枠に収まらずスクロールしているか。
// スクロールしている枠では、下の注意の行（下書きの送信で質問を飛ばすときの警告）は中身に含めない。
func inlineRows(body []string) (rows []string, scrolled bool) {
	for _, l := range body {
		inner, boxed := agent.BoxInner(l)
		if !boxed {
			continue
		}
		rows = append(rows, strings.TrimRightFunc(strings.TrimPrefix(inner, " "), unicode.IsSpace))
	}
	// 中身は先頭から続くスクロールバー付きの行。そのあとに残るのが注意の行だけなら、スクロールしている。
	n, thumb := 0, false
	for ; n < len(rows) && (strings.HasSuffix(rows[n], "█") || strings.HasSuffix(rows[n], "│")); n++ {
		thumb = thumb || strings.HasSuffix(rows[n], "█")
	}
	if !thumb || (n < len(rows) && !strings.Contains(strings.Join(rows[n:], " "), skipNotice)) {
		return rows, false
	}
	rows = rows[:n]
	for i, r := range rows {
		rows[i] = strings.TrimRightFunc(strings.TrimSuffix(strings.TrimSuffix(r, "█"), "│"), unicode.IsSpace)
	}
	return rows, true
}

// isInline は枠が html フォームか（選択肢の行か、カーソルのある Submit の行がある）。
func isInline(rows []string) bool {
	return slices.ContainsFunc(rows, func(r string) bool {
		return inlineOptionRE.MatchString(r) || strings.HasPrefix(r, inlineSubmit)
	})
}

// inlineSpan は選択肢の行の並び rows[start:end]。
type inlineSpan struct {
	start, end int
	cursor     bool
	other      bool
}

// openOptions は開いている質問の選択肢の並びを返す。カーソルのある並び、無ければ「その他」のある並び、それも無ければ最初の並び。
// カーソルが選択肢でない行（文字の入力欄の見出し・Submit）にあるときは ok=false。
func openOptions(rows []string) (inlineSpan, bool) {
	var spans []inlineSpan
	for i := 0; i < len(rows); i++ {
		if !inlineOptionRE.MatchString(rows[i]) {
			continue
		}
		s := inlineSpan{start: i}
		for ; i < len(rows); i++ {
			if m := inlineOptionRE.FindStringSubmatch(rows[i]); m != nil {
				s.cursor = s.cursor || m[1] != "  "
				s.other = strings.HasPrefix(m[3], otherPrompt)
			} else if !isContinuation(rows[i]) {
				break
			}
		}
		s.end = i
		spans = append(spans, s)
	}
	for _, s := range spans {
		if s.cursor {
			return s, true
		}
	}
	if len(spans) == 0 || slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, "❯ ") }) {
		return inlineSpan{}, false
	}
	if i := slices.IndexFunc(spans, func(s inlineSpan) bool { return s.other }); i >= 0 {
		return spans[i], true
	}
	return spans[0], true
}

func isContinuation(row string) bool {
	return strings.HasPrefix(row, continuationSpace) && strings.TrimSpace(row) != ""
}

// inlineQuestion は開いている質問の、画面の読み取り。
type inlineQuestion struct {
	card agent.Card
	// head は選択肢の並びより上の行をつないだもの（質問文の突き合わせ用）。
	head string
	// above は選択肢の並びのすぐ上に続く字下げの行（1 行目が画面の外にある、前の選択肢の続き）。
	above string
	// next は選択肢の並びより下の最初の閉じた質問の行。last は閉じた質問が無く Submit の行が映っていること。
	next string
	last bool
	// clippedTop・clippedBottom は、スクロールで選択肢の上・下が隠れているかもしれないこと。
	clippedTop, clippedBottom bool
}

// parseInline は html フォームの開いている質問を読む。開いている質問の選択肢が見えない（Submit の行・文字の入力欄）ときは ok=false。
func parseInline(title string, rows []string, scrolled bool) (inlineQuestion, bool) {
	span, ok := openOptions(rows)
	if !ok {
		return inlineQuestion{}, false
	}
	var labels []string
	var glyphs []string
	cursor := -1
	for _, r := range rows[span.start:span.end] {
		if m := inlineOptionRE.FindStringSubmatch(r); m != nil {
			if m[1] != "  " {
				cursor = len(labels)
			}
			glyphs = append(glyphs, m[2])
			labels = append(labels, m[3])
			continue
		}
		labels[len(labels)-1] = JoinWrapped(labels[len(labels)-1], strings.TrimSpace(r))
	}
	info := &agent.InlineCard{Multi: glyphs[0] == "☑" || glyphs[0] == "☐", Fields: fields(title), Scrolled: scrolled, Folded: foldedQuestions(rows, span)}
	q := inlineQuestion{
		card:       agent.Card{Question: paragraphAbove(rows, span.start), Inline: info},
		head:       strings.Join(rows[lastFolded(rows, span.start):span.start], " "),
		above:      continuationAbove(rows, span.start),
		clippedTop: scrolled && (span.start == 0 || isContinuation(rows[span.start-1])),
	}
	if after := foldedQuestions(rows[span.end:], inlineSpan{}); len(after) > 0 {
		q.next = after[0].Text
	} else {
		q.last = slices.ContainsFunc(rows[span.end:], func(r string) bool { return strings.TrimSpace(r) == "Submit" })
	}
	c := &q.card
	other := span.other
	q.clippedBottom = scrolled && !other && span.end == len(rows)
	if other {
		last := len(labels) - 1
		text := strings.TrimSpace(strings.TrimPrefix(labels[last], otherPrompt))
		c.AllowsCustom = true
		info.CustomFilled = text != "" && text != otherPlaceholder
		info.CustomChosen = info.CustomFilled && (glyphs[last] == "◉" || glyphs[last] == "☑")
		labels, glyphs = labels[:last], glyphs[:last]
		if cursor == last {
			c.Cursor = last + 1
		}
	}
	for i, l := range labels {
		marked := RecommendedRE.MatchString(l) || agent.MarkedRecommended(l)
		c.Options = append(c.Options, agent.Option{N: i + 1, Label: RecommendedRE.ReplaceAllString(l, ""), Recommended: marked})
		checked := glyphs[i] == "◉" || glyphs[i] == "☑"
		if checked {
			info.Selected = append(info.Selected, i+1)
		}
		if info.Multi {
			c.Checked = append(c.Checked, checked)
		}
		if i == cursor {
			c.Cursor = i + 1
		}
	}
	return q, true
}

// continuationAbove は at の行のすぐ上に続く字下げの行をつないだもの。
func continuationAbove(rows []string, at int) string {
	from := at
	for from > 0 && isContinuation(rows[from-1]) {
		from--
	}
	return strings.Join(rows[from:at], " ")
}

// lastFolded は at の行より上の、最後の閉じた質問の行の次の位置（無ければ 0）。
func lastFolded(rows []string, at int) int {
	for i := at - 1; i >= 0; i-- {
		if inlineFoldedRE.MatchString(rows[i]) {
			return i + 1
		}
	}
	return 0
}

// paragraphAbove は at の行の上の、直近の空行でない段落（質問文。見出しのすぐ下の説明も含む）。閉じた質問の行までは遡らない。
func paragraphAbove(rows []string, at int) string {
	var para []string
	for i := at - 1; i >= 0; i-- {
		t := strings.TrimSpace(rows[i])
		if t == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		if inlineFoldedRE.MatchString(rows[i]) {
			break
		}
		para = append(para, strings.TrimPrefix(t, "❯ "))
	}
	slices.Reverse(para)
	return JoinWrapped(para...)
}

// foldedQuestions は開いている質問の選択肢（open）の外にある、閉じた質問の行。
func foldedQuestions(rows []string, open inlineSpan) []agent.FoldedQuestion {
	var out []agent.FoldedQuestion
	for i := 0; i < len(rows); i++ {
		if i >= open.start && i < open.end {
			continue
		}
		m := inlineFoldedRE.FindStringSubmatch(rows[i])
		if m == nil {
			continue
		}
		text := []string{m[2]}
		for i+1 < len(rows) && strings.HasPrefix(rows[i+1], "  ") && strings.TrimSpace(rows[i+1]) != "" && !strings.HasPrefix(rows[i+1], "   ") {
			i++
			text = append(text, strings.TrimSpace(rows[i]))
		}
		out = append(out, agent.FoldedQuestion{Text: JoinWrapped(text...), Answered: m[1] == "✓"})
	}
	return out
}
