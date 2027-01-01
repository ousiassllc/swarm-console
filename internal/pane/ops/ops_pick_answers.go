package ops

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/askcard"
)

// answerChecks は画面のカード card（複数選択の質問）で、ns の選択肢だけにチェックが付いた状態にして Enter を送る（Issue #235）。
// text があれば、Enter の代わりに「その他」へカーソルを動かして text を貼り付け、Enter を送る（チェックと「その他」の文章を 1 問の答えにする。Issue #237）。
// 「その他」が無いカードは、チェックのキーも送らずに custom_not_allowed で止める。
// 選択肢を 1 番から順に見て、チェックの状態が答えと違うものだけ、カーソルを合わせて Space で付け外しする（最初からチェックが付いている選択肢も、ns に無ければ外す）。
// 付け外しが画面に映らない・最後にチェックの状態が ns と違う・単一選択のカードのときは、Enter を送らずに止める。選んだ選択肢（ns の順）を返す。
func (o *Operator) answerChecks(ctx context.Context, id string, ad agent.Adapter, card agent.Card, ns []int, text string, j *askcard.Journal) ([]agent.Option, error) {
	if text != "" && !card.AllowsCustom {
		return nil, apperr.New(apperr.CustomNotAllowed)
	}
	if err := askcard.CheckInline(card, text != ""); err != nil {
		return nil, err
	}
	picks := make([]agent.Option, len(ns))
	want := make([]bool, len(card.Options))
	for i, n := range ns {
		_, opt, err := askcard.Target(&card, n, "")
		if err != nil {
			return nil, err
		}
		picks[i] = *opt
		want[n-1] = true
	}
	if card.Inline != nil && card.Inline.Scrolled {
		return picks, o.answerScrolledChecks(ctx, id, ad, card, want, text, j)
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
		cur, _, err := o.nav(id, ad).ReadCard(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := o.nav(id, ad).Reach(ctx, *cur, i+1, false); err != nil {
			return nil, err
		}
		// html フォームは、カーソルを動かすとスクロールして選択肢が隠れることがある。確かめられない Space は送らない。
		// 押し直せば戻せるように、送る前に記録する。
		if _, ok := checkedNow(ctx); !ok && card.Inline != nil {
			return nil, apperr.New(apperr.CursorMismatch, "target", i+1, "reason", "clipped")
		}
		if err := o.sendKeys(ctx, id, "Space"); err != nil {
			return nil, err
		}
		if card.Inline != nil {
			j.Toggled(i + 1)
		}
		toggled, err := o.waitFor(ctx, askcard.Settle, askcard.Step, func(ctx context.Context) bool {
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
	if text == "" {
		return picks, o.sendKeys(ctx, id, "Enter")
	}
	cur, _, err := o.nav(id, ad).ReadCard(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := o.nav(id, ad).Reach(ctx, *cur, len(cur.Options)+1, true); err != nil {
		return nil, err
	}
	j.Typed(*cur)
	return picks, o.submitCustom(ctx, id, ad, text, *cur)
}

// answerScrolledChecks はスクロールしている html フォームの複数選択に答える（Issue #257）。全部のチェックは一度に映らないので、
// 選択肢を 1 つずつカーソルを合わせて読み、want と違うものだけ Space で付け外しする。「その他」に文字があるかは、何も付け外しする前に確かめる。
func (o *Operator) answerScrolledChecks(ctx context.Context, id string, ad agent.Adapter, card agent.Card, want []bool, text string, j *askcard.Journal) error {
	other := len(card.Options) + 1
	cur := card
	var err error
	if card.AllowsCustom {
		if cur, err = o.nav(id, ad).Reach(ctx, cur, other, true); err != nil {
			return err
		}
		if err := askcard.CheckInline(cur, text != ""); err != nil {
			return err
		}
	}
	for n := len(want); n >= 1; n-- {
		if cur, err = o.nav(id, ad).Reach(ctx, cur, n, false); err != nil {
			return err
		}
		if slices.Contains(cur.Inline.Selected, n) == want[n-1] {
			continue
		}
		if cur, err = o.nav(id, ad).Space(ctx, cur, n, j); err != nil {
			return err
		}
	}
	if text == "" {
		return o.sendKeys(ctx, id, "Enter")
	}
	if cur, err = o.nav(id, ad).Reach(ctx, cur, other, true); err != nil {
		return err
	}
	j.Typed(cur)
	return o.submitCustom(ctx, id, ad, text, cur)
}
