package ops

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// normalizeAnswers は answers の 1 つ 1 つが N・Ns・Text のどれか 1 つだけで、Ns が 1 以上の重ならない番号か確かめ、Ns を小さい順にした写しを返す。
// 元の answers は変えない。
func normalizeAnswers(answers []pane.PickAnswer) ([]pane.PickAnswer, error) {
	out := make([]pane.PickAnswer, len(answers))
	for i, a := range answers {
		set := 0
		for _, ok := range []bool{a.N != 0, len(a.Ns) > 0, a.Text != ""} {
			if ok {
				set++
			}
		}
		if set != 1 || a.N < 0 {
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

// checkAnswers は answers が form の質問と 1 対 1 で、各答えが選択肢の範囲・「その他」の可否・複数選択の可否に合うか確かめる。何も送らずに返す。
func checkAnswers(form []agent.FormQuestion, answers []pane.PickAnswer) error {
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

// optionsOf は form の質問 q の、番号 ns の選択肢（ns の順）。ns は範囲内であること。
func optionsOf(q agent.FormQuestion, ns []int) []agent.Option {
	opts := make([]agent.Option, len(ns))
	for i, n := range ns {
		opts[i] = q.Options[n-1]
	}
	return opts
}

// pickedAnswer は質問 question の、選んだ選択肢 opts の結果。1 つなら Picked、2 つ以上なら Picks（recordedAnswers と同じ形）。
func pickedAnswer(question int, opts []agent.Option) pane.PickedAnswer {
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

// answerChecks は画面のカード card（複数選択の質問）で、ns の選択肢だけにチェックが付いた状態にして Enter を送る（Issue #235）。
// 選択肢を 1 番から順に見て、チェックの状態が答えと違うものだけ、カーソルを合わせて Space で付け外しする（最初からチェックが付いている選択肢も、ns に無ければ外す）。
// 付け外しが画面に映らない・最後にチェックの状態が ns と違う・単一選択のカードのときは、Enter を送らずに止める。選んだ選択肢（ns の順）を返す。
func (o *Operator) answerChecks(ctx context.Context, id string, ad agent.Adapter, card agent.Card, ns []int) ([]agent.Option, error) {
	picks := make([]agent.Option, len(ns))
	want := make([]bool, len(card.Options))
	for i, n := range ns {
		_, opt, err := pickTarget(&card, n, "")
		if err != nil {
			return nil, err
		}
		picks[i] = *opt
		want[n-1] = true
	}
	checkedNow := func(ctx context.Context) ([]bool, bool) {
		text, err := o.deps.Tmux.Capture(ctx, id, pane.CaptureLines)
		if err != nil {
			return nil, false
		}
		c, ok := ad.ParseCard(agent.NewScreen(pane.SplitLines(text)))
		return c.Checked, ok && len(c.Checked) == len(want)
	}
	checked, ok := checkedNow(ctx)
	if !ok {
		return nil, apperr.New(apperr.InvalidArgs, "field", "answers", "reason", "not_multi")
	}
	for i := range want {
		if checked[i] == want[i] {
			continue
		}
		cur, _, err := o.readCardFresh(ctx, id, ad)
		if err != nil {
			return nil, err
		}
		if err := o.reachCursor(ctx, id, ad, *cur, i+1, false); err != nil {
			return nil, err
		}
		if err := o.sendKeys(ctx, id, "Space"); err != nil {
			return nil, err
		}
		toggled, err := o.waitFor(ctx, cursorSettle, cursorStep, func(ctx context.Context) bool {
			now, ok := checkedNow(ctx)
			return ok && now[i] == want[i]
		})
		if err != nil {
			return nil, err
		}
		if !toggled {
			return nil, apperr.New(apperr.CursorMismatch, "target", i+1, "reason", "not_checked")
		}
	}
	if final, ok := checkedNow(ctx); !ok || !slices.Equal(final, want) {
		return nil, apperr.New(apperr.CursorMismatch, "reason", "not_checked")
	}
	return picks, o.sendKeys(ctx, id, "Enter")
}
