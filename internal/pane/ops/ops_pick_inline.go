package ops

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
)

// checkInline は omp の html フォームのカード（card.Inline。Issue #242）が、キーを送ってよい状態か確かめる。text は「その他」に入力するか。ほかの形式は何も確かめない。
//   - カーソルがどの選択肢にも無い（Esc で入力欄へ移った）と、Enter や貼り付けが入力欄に入る。
//   - 複数選択は、全部の選択肢のチェックが見えないと、答えのとおりにできない。
//   - 「その他」に文字が入っていると、貼り付けは後ろに足される。複数選択では、文章を渡さなくてもその文章が答えに入る。
func checkInline(card agent.Card, text bool) error {
	in := card.Inline
	switch {
	case in == nil:
		return nil
	case card.Cursor == 0:
		return apperr.New(apperr.CursorMismatch, "reason", "not_focused")
	case in.Multi && len(card.Checked) != len(card.Options):
		return apperr.New(apperr.CursorMismatch, "reason", "clipped")
	case in.CustomFilled && (text || (in.Multi && in.CustomChosen)):
		return apperr.New(apperr.CursorMismatch, "reason", "custom_filled")
	}
	return nil
}

// checkInlineForm は html フォームに answers で答える前に、画面の欄の数が、記録から読めた質問の数（読めなければ答えの数）と同じか確かめる。
// 文字の入力欄・select などの、ここから答えられない欄があると、答えがずれたり途中で止まったりするので、何も送らずに断る。
func checkInlineForm(card agent.Card, form []agent.FormQuestion, answers []pane.PickAnswer) error {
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

// answerInlineMulti は html フォームの複数選択の n・text を、全部の選択肢のチェックを画面で確かめる answerChecks で答える。
// カーソルを動かすとスクロールして選択肢が隠れることがあり、その画面では 1 つ分のチェック（checkOption）が確かめられないため。
// n は ns: [n] と同じで、最初から付いているチェックは外す（呼ぶ側が指定していない選択肢を答えに混ぜない）。「その他」だけの答え（text）は、チェックを全部外してから入れる。
func (o *Operator) answerInlineMulti(ctx context.Context, id string, ad agent.Adapter, card agent.Card, a pane.PickAnswer, picked *agent.Option) (*agent.Option, error) {
	var ns []int
	if a.Text == "" {
		ns = []int{a.N}
	}
	if _, err := o.answerChecks(ctx, id, ad, card, ns, a.Text); err != nil {
		return nil, err
	}
	return picked, nil
}

// questionOpen は画面のカードが form の i 番目（0 始まり）の質問か。
// html フォームは、開いている質問を記録と突き合わせられた番号（card.Current）が同じときだけ。突き合わせられない画面は、番号がずれうるので偽。
func questionOpen(form []agent.FormQuestion, i int, card agent.Card) bool {
	if card.Inline != nil {
		return card.Current == i+1
	}
	return cardview.FormMatches(form, i, card.Question)
}
