package htmlform

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Offscreen は、html フォームの中身がスクロールして開いている質問の選択肢が読めない枠を、読めないカード（Inline.Offscreen）にする（Issue #246）。
// Card が読めなかった枠に使う。`❯` が選択肢でない行（Submit・文字の入力欄・select）にある画面は、スクロールのせいではないので ok=false。
// 開いている質問は、form が 1 問で欄も 1 つのときだけ決まる（ほかは、質問文も選択肢も付けない）。
func Offscreen(title string, body []string, form []agent.FormQuestion) (agent.Card, bool) {
	rows, scrolled := inlineRows(body)
	if !scrolled || slices.ContainsFunc(rows, func(r string) bool {
		return strings.HasPrefix(r, "❯ ") && !inlineOptionRE.MatchString(r)
	}) {
		return agent.Card{}, false
	}
	info := &agent.InlineCard{Fields: fields(title), Scrolled: true, Offscreen: true, Folded: foldedQuestions(rows, inlineSpan{})}
	card := agent.Card{Inline: info}
	if len(form) == 1 && info.Fields == 1 {
		f := form[0]
		card.Question, card.AllowsCustom, card.Current, info.Multi = f.Question, f.AllowsCustom, 1, f.Multi
		card.Options = slices.Clone(f.Options)
		for i, o := range card.Options {
			card.Options[i].Recommended = o.Recommended || agent.MarkedRecommended(o.Label)
		}
	}
	return card, true
}

// fields は上枠の見出しの `N of M answered` の M（無ければ 1）。
func fields(title string) int {
	if m := progressRE.FindStringSubmatch(title); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 1
}
