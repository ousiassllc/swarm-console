package askcard

import (
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
)

// Target は目標のカーソル番号と、選んだ選択肢（text のときは nil）を決める。
// 「その他」は Options に含まれず、カーソルは len(Options)+1 になる（agent.ParseCard の約束）。
func Target(c *agent.Card, n int, text string) (target int, picked *agent.Option, err error) {
	if text != "" {
		if !c.AllowsCustom {
			return 0, nil, apperr.New(apperr.CustomNotAllowed)
		}
		return len(c.Options) + 1, nil, nil
	}
	if n < 1 || n > len(c.Options) {
		return 0, nil, apperr.New(apperr.OptionOutOfRange, "n", n, "options", len(c.Options))
	}
	opt := c.Options[n-1]
	return n, &opt, nil
}

// CheckInline は omp の html フォームのカード（card.Inline。Issue #242）が、キーを送ってよい状態か確かめる。text は「その他」に入力するか。ほかの形式は何も確かめない。
//   - カーソルがどの選択肢にも無い（Esc で入力欄へ移った）と、Enter や貼り付けが入力欄に入る。
//   - 「その他」に文字が入っていると、貼り付けは後ろに足される。複数選択では、文章を渡さなくてもその文章が答えに入る。
func CheckInline(card agent.Card, text bool) error {
	in := card.Inline
	switch {
	case in == nil:
		return nil
	case card.Cursor == 0:
		return apperr.New(apperr.CursorMismatch, "reason", "not_focused")
	case in.CustomFilled && (text || (in.Multi && in.CustomChosen)):
		return apperr.New(apperr.CursorMismatch, "reason", "custom_filled")
	}
	return nil
}

// CheckInlineForm は html フォームに answers で答える前に、画面の欄の数が、記録から読めた質問の数（読めなければ答えの数）と同じか確かめる。
// 文字の入力欄・select などの、ここから答えられない欄があると、答えがずれたり途中で止まったりするので、何も送らずに断る。
func CheckInlineForm(card agent.Card, form []agent.FormQuestion, answers []pane.PickAnswer) error {
	if card.Inline == nil {
		return nil
	}
	if slices.ContainsFunc(form, func(q agent.FormQuestion) bool { return q.Dropdown }) {
		return apperr.New(apperr.CursorMismatch, "reason", "unsupported_field")
	}
	want := len(form)
	if want == 0 {
		want = len(answers)
	}
	if card.Inline.Fields != want {
		return apperr.New(apperr.CursorMismatch, "reason", "unsupported_field", "fields", card.Inline.Fields, "questions", want)
	}
	return nil
}

// QuestionOpen は画面のカードが form の i 番目（0 始まり）の質問か。
// html フォームは、開いている質問を記録と突き合わせられた番号（card.Current）が同じときだけ。突き合わせられない画面は、番号がずれうるので偽。
func QuestionOpen(form []agent.FormQuestion, i int, card agent.Card) bool {
	if card.Inline != nil {
		return card.Current == i+1
	}
	return cardview.FormMatches(form, i, card.Question)
}

// NormalizeAnswers は answers の 1 つ 1 つが N・Ns・Text のどれか 1 つだけ（Ns と Text は一緒でもよい）で、Ns が 1 以上の重ならない番号か確かめ、Ns を小さい順にした写しを返す。
// 元の answers は変えない。
func NormalizeAnswers(answers []pane.PickAnswer) ([]pane.PickAnswer, error) {
	out := make([]pane.PickAnswer, len(answers))
	for i, a := range answers {
		hasN, hasNs, hasText := a.N != 0, len(a.Ns) > 0, a.Text != ""
		if a.N < 0 || (!hasN && !hasNs && !hasText) || (hasN && (hasNs || hasText)) {
			return nil, apperr.New(apperr.InvalidArgs, "field", "answers")
		}
		out[i] = a
		if len(a.Ns) == 0 {
			continue
		}
		ns := slices.Clone(a.Ns)
		slices.Sort(ns)
		if ns[0] < 1 || len(slices.Compact(slices.Clone(ns))) != len(ns) {
			return nil, apperr.New(apperr.InvalidArgs, "field", "answers", "question", i+1)
		}
		out[i].Ns = ns
	}
	return out, nil
}

// CheckAnswers は answers が form の質問と 1 対 1 で、各答えが選択肢の範囲・「その他」の可否・複数選択の可否に合うか確かめる。何も送らずに返す。
func CheckAnswers(form []agent.FormQuestion, answers []pane.PickAnswer) error {
	if len(answers) != len(form) {
		return apperr.New(apperr.InvalidArgs, "field", "answers", "questions", len(form))
	}
	for i, a := range answers {
		q := form[i]
		switch {
		case a.Text != "" && !q.AllowsCustom:
			return apperr.New(apperr.CustomNotAllowed, "question", i+1)
		case len(a.Ns) > 0 && !q.Multi:
			return apperr.New(apperr.InvalidArgs, "field", "answers", "question", i+1, "reason", "not_multi")
		case len(a.Ns) > 0 && a.Ns[len(a.Ns)-1] > len(q.Options):
			return apperr.New(apperr.OptionOutOfRange, "question", i+1, "n", a.Ns[len(a.Ns)-1], "options", len(q.Options))
		case a.N != 0 && a.N > len(q.Options):
			return apperr.New(apperr.OptionOutOfRange, "question", i+1, "n", a.N, "options", len(q.Options))
		}
	}
	return nil
}

// OptionsOf は form の質問 q の、番号 ns の選択肢（ns の順）。ns は範囲内であること。
func OptionsOf(q agent.FormQuestion, ns []int) []agent.Option {
	opts := make([]agent.Option, len(ns))
	for i, n := range ns {
		opts[i] = q.Options[n-1]
	}
	return opts
}

// Answer は質問 question の、選んだ選択肢 opts の結果。1 つなら Picked、2 つ以上なら Picks（recordedAnswers と同じ形）。
func Answer(question int, opts []agent.Option) pane.PickedAnswer {
	out := pane.PickedAnswer{Question: question}
	switch len(opts) {
	case 0:
	case 1:
		out.Picked = &opts[0]
	default:
		out.Picks = opts
	}
	return out
}
