package pane

import (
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

// withForm は質問が 2 つ以上のフォームのカードに、全問と開いている質問の番号を付ける。1 問だけのフォームは付けない（カードそのまま）。
// 番号は画面のカードの質問文で決める。tern の画面は最初の 1 問だけを映すので決めない（0）。
func withForm(c agent.Card, form []agent.FormQuestion, native bool) agent.Card {
	if len(form) < 2 {
		return c
	}
	c.Form = form
	if !native {
		c.Current = FormIndex(form, c.Question) + 1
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

// limitForm は form を上限（質問 20・選択肢 20・question 1000 字・label 300 字）で切る。切ったら truncated。
func limitForm(form []agent.FormQuestion) (out []agent.FormQuestion, truncated bool) {
	if len(form) > formMax {
		form, truncated = form[:formMax], true
	}
	out = make([]agent.FormQuestion, len(form))
	for i, q := range form {
		var t bool
		q.Question, t = TruncateRunes(q.Question, cardQMax)
		truncated = truncated || t
		opts := q.Options
		if len(opts) > cardOptMax {
			opts, truncated = opts[:cardOptMax], true
		}
		q.Options = make([]agent.Option, len(opts))
		for j, o := range opts {
			o.Label, t = TruncateRunes(o.Label, cardLabelMax)
			truncated = truncated || t
			q.Options[j] = o
		}
		out[i] = q
	}
	return out, truncated
}
