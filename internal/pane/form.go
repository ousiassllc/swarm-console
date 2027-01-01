package pane

import (
	"slices"
	"strings"
	"unicode"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// formMax は ask_card が返すフォームの質問の数の上限。超えた分は切って Truncated にする。
const formMax = 20

// ReadForm は質問カードが出ているペインの、質問フォームの全問を返す（Issue #185）。読めなければ nil。
// tern の画面（rd.Native）は組み立てたときに読んだ rd.Form、普通の画面は ad が agent.AskForm なら pid（エージェントのプロセス）の会話の記録から読む。
func ReadForm(ad agent.Adapter, rd Reading, pid int) []agent.FormQuestion {
	if rd.Native {
		return rd.Form
	}
	if af, ok := ad.(agent.AskForm); ok && pid != 0 {
		if qs, ok := af.AskForm(pid); ok {
			return qs
		}
	}
	return nil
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

// withForm は質問が 2 つ以上のフォームのカードに、全問と開いている質問の番号を付ける。1 問だけのフォームは付けない（カードそのまま）。
// 番号は画面のカードの質問文で決める。tern の画面は最初の 1 問だけを映すので決めない（0）。
func withForm(c agent.Card, form []agent.FormQuestion, native bool) agent.Card {
	if len(form) < 2 {
		c.Current = 0 // html フォームは突き合わせで番号が入るが、1 問だけのフォームには付けない
		return c
	}
	c.Form = form
	if !native && c.Current == 0 && c.Question != "" {
		c.Current = FormIndex(form, c.Question) + 1
	}
	if c.Inline != nil {
		c.Form = markForm(c, form)
	}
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
		q.Question, t = TruncateRunes(q.Question, qMax)
		truncated = truncated || t
		opts := q.Options
		if len(opts) > cardOptMax {
			opts, truncated = opts[:cardOptMax], true
		}
		q.Options = make([]agent.Option, len(opts))
		for j, o := range opts {
			o.Label, t = TruncateRunes(o.Label, labelMax)
			truncated = truncated || t
			q.Options[j] = o
		}
		out[i] = q
	}
	return out, truncated
}
