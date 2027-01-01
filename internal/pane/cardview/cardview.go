// Package cardview は質問カードと質問フォームを、アダプタの読み取りから返せる形にする（ask_card・ask_pick が使う）。
package cardview

import (
	"slices"
	"strings"
	"unicode"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// カードとフォームの上限（API 仕様 §7）。超えた分は切って Truncated にする。
const (
	formMax      = 20 // ask_card が返すフォームの質問の数
	cardOptMax   = 20
	cardQMax     = 1000
	cardLabelMax = 300
	// 画面に収まらずスクロールしているカードは、画面で読み直せないので、質問文と文言をここまで返す（Issue #257）。
	cardQFull     = 8000
	cardLabelFull = 4000
)

// OffscreenCard は画面が質問カードで、選択肢が画面の外にあって読めないときのカードを返す（agent.OffscreenReader。Issue #246）。そうでなければ nil。
func OffscreenCard(ad agent.Adapter, lines []string) *agent.Card {
	or, ok := ad.(agent.OffscreenReader)
	if !ok {
		return nil
	}
	c, ok := or.OffscreenCard(agent.NewScreen(lines))
	if !ok {
		return nil
	}
	return &c
}

// RawCard は画面が質問カードなら切らないカードを返す（キー列の計算用）。そうでなければ nil。
func RawCard(ad agent.Adapter, lines []string) *agent.Card {
	screen := agent.NewScreen(lines)
	if ad.Detect(screen).State != agent.StateAsking {
		return nil
	}
	c, ok := ad.ParseCard(screen)
	if !ok {
		return nil
	}
	return &c
}

// Limit はカードを上限（選択肢 20 個・question 1000 字・label 300 字）で切る。切ったら Truncated。
func Limit(c agent.Card) *agent.Card {
	qMax, labelMax := cardQMax, cardLabelMax
	if c.Inline != nil && c.Inline.Scrolled {
		qMax, labelMax = cardQFull, cardLabelFull
	}
	var t bool
	c.Question, t = agent.TruncateRunes(c.Question, qMax)
	c.Truncated = c.Truncated || t
	if c.Form != nil {
		c.Form, t = limitForm(c.Form, qMax, labelMax)
		c.Truncated = c.Truncated || t
	}
	opts := c.Options
	if len(opts) > cardOptMax {
		opts, c.Truncated = opts[:cardOptMax], true
	}
	c.Options = make([]agent.Option, len(opts))
	for i, o := range opts {
		o.Label, t = agent.TruncateRunes(o.Label, labelMax)
		c.Truncated = c.Truncated || t
		c.Options[i] = o
	}
	return &c
}

// BindForm は ad が agent.FormBinder で form があれば、カードを form と突き合わせて読むアダプタにする。そうでなければ ad のまま（Issue #242）。
func BindForm(ad agent.Adapter, form []agent.FormQuestion) agent.Adapter {
	if b, ok := ad.(agent.FormBinder); ok && len(form) > 0 {
		return b.BindForm(form)
	}
	return ad
}

// markForm は html フォーム（c.Inline）の全問に、かっこ書きのおすすめと、画面で分かる回答済みの印を付けた写しを返す。form は変えない。
// 閉じた質問の行は、行の先頭に当たる質問文のうち最も長いものに割り当てる（`対象` と `対象の環境` を取り違えない）。
func markForm(c agent.Card, form []agent.FormQuestion) []agent.FormQuestion {
	out := slices.Clone(form)
	for i := range out {
		out[i].Options = slices.Clone(out[i].Options)
		for j, o := range out[i].Options {
			out[i].Options[j].Recommended = o.Recommended || agent.MarkedRecommended(o.Label)
		}
	}
	for _, f := range c.Inline.Folded {
		text, best, length := squash(f.Text), -1, 0
		for i := range out {
			if want := squash(out[i].Question); len(want) > length && strings.HasPrefix(text, want) {
				best, length = i, len(want)
			}
		}
		if best >= 0 {
			answered := f.Answered
			out[best].Answered = &answered
		}
	}
	// 開いている質問は、選択肢の行で決める。一部が隠れていて選んだ印が見えないときは分からない。
	if i := c.Current - 1; i >= 0 && i < len(out) {
		answered := len(c.Inline.Selected) > 0 || c.Inline.CustomChosen
		out[i].Answered = &answered
		if !answered && c.Inline.Partial {
			out[i].Answered = nil
		}
	}
	return out
}

// WithForm は質問が 2 つ以上のフォームのカードに、全問と開いている質問の番号を付ける。1 問だけのフォームは付けない（カードそのまま）。
// 番号は画面のカードの質問文で決める。tern の画面は最初の 1 問だけを映すので決めない（0）。
func WithForm(c agent.Card, form []agent.FormQuestion, native bool) agent.Card {
	if len(form) < 2 {
		c.Current = 0 // html フォームは突き合わせで番号が入るが、1 問だけのフォームには付けない
		return c
	}
	c.Form = form
	// 質問文が途中から映っているかもしれない html フォームは、画面の突き合わせ（htmlform）が決めなかった番号を文だけでは付けない。
	if !native && c.Current == 0 && c.Question != "" && (c.Inline == nil || !c.Inline.HeadCut || onlyQuestion(form, c.Question)) {
		c.Current = FormIndex(form, c.Question) + 1
	}
	if c.Inline != nil {
		c.Form = markForm(c, form)
	}
	return c
}

// Undetermined は、複数の質問の html フォームで質問文が途中から映っているかもしれず、開いている質問が決まらないカードか。
// 映っている終わりの文は別の短い質問と同じことがあるので、その文と選択肢を開いている質問として扱わない（Issue #257）。
func Undetermined(c agent.Card, form []agent.FormQuestion) bool {
	return len(form) > 1 && c.Current == 0 && c.Inline != nil && c.Inline.HeadCut && !onlyQuestion(form, c.Question)
}

// onlyQuestion は、映っている文 shown がちょうど 1 つの質問の全文で、ほかの質問の終わりではないか（途中から映った別の質問ではない）。
func onlyQuestion(form []agent.FormQuestion, shown string) bool {
	want, ending, whole := squash(shown), 0, false
	for _, q := range form {
		full := squash(q.Question)
		if want != "" && strings.HasSuffix(full, want) {
			ending++
			whole = whole || full == want
		}
	}
	return ending == 1 && whole
}

// Blocked は Undetermined のカードを、質問文も選択肢も返さない offscreen のカードにする。
func Blocked(c agent.Card) agent.Card {
	info := *c.Inline
	info.Offscreen = true
	c.Question, c.Options, c.Cursor, c.AllowsCustom, c.Inline = "", []agent.Option{}, 0, false, &info
	return c
}

// FormMatches は画面のカードの質問文 question が、form の i 番目（0 始まり）の質問として読めるか。
// i 番目の文と一致すれば真。どの質問とも一致しないとき（画面の整形で文面が変わった）は、位置を信じて真。
// i 番目以外の質問の文と一致するときだけ偽（別の質問が開いている）。
func FormMatches(form []agent.FormQuestion, i int, question string) bool {
	want := squash(question)
	if i < len(form) && squash(form[i].Question) == want {
		return true
	}
	return FormIndex(form, question) < 0
}

// FormIndex は form のうち question（画面のカードの質問文）の質問の添字。見つからなければ -1。
// 画面の折り返しや空白の違いを吸収するため、空白を除いて比べる。
func FormIndex(form []agent.FormQuestion, question string) int {
	want := squash(question)
	for i, q := range form {
		if squash(q.Question) == want {
			return i
		}
	}
	return -1
}

func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// limitForm は form を上限（質問 20・選択肢 20・question qMax 字・label labelMax 字）で切る。切ったら truncated。
func limitForm(form []agent.FormQuestion, qMax, labelMax int) (out []agent.FormQuestion, truncated bool) {
	if len(form) > formMax {
		form, truncated = form[:formMax], true
	}
	out = make([]agent.FormQuestion, len(form))
	for i, q := range form {
		var t bool
		q.Question, t = agent.TruncateRunes(q.Question, qMax)
		truncated = truncated || t
		opts := q.Options
		if len(opts) > cardOptMax {
			opts, truncated = opts[:cardOptMax], true
		}
		q.Options = make([]agent.Option, len(opts))
		for j, o := range opts {
			o.Label, t = agent.TruncateRunes(o.Label, labelMax)
			truncated = truncated || t
			q.Options[j] = o
		}
		out[i] = q
	}
	return out, truncated
}
