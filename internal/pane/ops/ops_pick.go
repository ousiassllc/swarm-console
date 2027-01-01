package ops

import (
	"context"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/askcard"
)

// PickAsk は質問カードの n 番を選ぶ（text なら「その他」に text を入れる）。カーソルが合わないまま Enter は送らない。
func (o *Operator) PickAsk(ctx context.Context, ref pane.Ref, n int, text string) (pane.PickResult, error) {
	if (n == 0) == (text == "") {
		return pane.PickResult{}, apperr.New(apperr.InvalidArgs, "field", "n|text")
	}
	if text != "" {
		if err := o.checkText(text); err != nil {
			return pane.PickResult{}, err
		}
	}
	unlock, p, err := o.begin(ctx, ref, true)
	if err != nil {
		return pane.PickResult{}, err
	}
	defer unlock()
	if p.State != agent.StateAsking {
		return pane.PickResult{}, apperr.New(apperr.NotAsking, "pane", p.Pos, "state", string(p.State))
	}
	ad, err := o.adapterFor(p)
	if err != nil {
		return pane.PickResult{}, err
	}
	form := pane.ReadForm(ad, pane.Reading{}, p.AgentPID)
	ad = cardview.BindForm(ad, form)
	// Submit の段には開いている質問が無い。1 問のフォームならその質問へ戻り、複数のフォームはどの質問に答えるか決まらないので断る。
	back := 0
	if len(form) == 1 {
		back = 1
	}
	card, rd, identified, err := o.openCard(ctx, p.ID, ad, back)
	if err != nil {
		return pane.PickResult{}, err
	}
	if !identified || cardview.Undetermined(*card, form) { // 呼ぶ側はどの質問に答えるか分からない。表示は戻したので、ask_card を読み直せる。
		return pane.PickResult{}, askcard.OffscreenError()
	}
	if rd.Native {
		return o.pickNative(ctx, p, ad, *card, rd, n, text)
	}
	var j askcard.Journal
	j.Open(*card)
	picked, err := o.answerCard(ctx, p.ID, ad, *card, pane.PickAnswer{N: n, Text: text}, &j)
	if err != nil {
		return pane.PickResult{}, o.nav(p.ID, ad).Restore(ctx, &j, err)
	}
	closed, err := o.awaitCardClosed(ctx, p.ID, ad, *card, &j)
	if err != nil {
		return pane.PickResult{}, o.nav(p.ID, ad).Restore(ctx, &j, err)
	}
	return pane.PickResult{OK: closed, State: o.stateOf(ctx, p.ID), Picked: picked, CardClosed: closed}, nil
}

// answerCard は画面のカード card の質問に a で答える（カーソル合わせ → 複数選択ならチェック → Enter、または「その他」への貼り付けと Enter）。
// カーソルが合わないまま Enter は送らない。選んだ選択肢（text のときは nil）を返す。次の画面（閉じた・次の質問・Submit）を待つのは呼び出し側。
func (o *Operator) answerCard(ctx context.Context, id string, ad agent.Adapter, card agent.Card, a pane.PickAnswer, j *askcard.Journal) (*agent.Option, error) {
	target, picked, err := askcard.Target(&card, a.N, a.Text)
	if err != nil {
		return nil, err
	}
	if err := askcard.CheckInline(card, a.Text != ""); err != nil {
		return nil, err
	}
	if card.Inline != nil && card.Inline.Multi {
		return o.answerInlineMulti(ctx, id, ad, card, a, picked, j)
	}
	cur, err := o.nav(id, ad).Reach(ctx, card, target, a.Text != "")
	if err != nil {
		return nil, err
	}
	if a.Text == "" {
		if err := o.checkOption(ctx, id, ad, a.N, j); err != nil {
			return nil, err
		}
		j.Picked(card, cur, a.N)
		return picked, o.enter(ctx, id, j)
	}
	// スクロールしていると、答え始めのカードには「その他」の行が映っていないことがある。貼り付けは後ろに足されるので、着いた行で確かめ直す。
	if err := askcard.CheckInline(cur, true); err != nil {
		return nil, err
	}
	j.Typed()
	return nil, o.submitCustom(ctx, id, ad, a.Text, cur, j)
}

// enter は質問を確定する Enter を送る。送信がエラーでも届いていることがあるので、送る前に j へ記録する。
func (o *Operator) enter(ctx context.Context, id string, j *askcard.Journal) error {
	j.Enter()
	err := o.sendKeys(ctx, id, "Enter")
	if err != nil {
		j.SendFailed(false)
	}
	return err
}

// checkOption は複数選択の質問（agent.Toggler）で、カーソルがある n 番にチェックを付ける（Space）。付いたのを画面で確かめる。
// 送る前に j へ記録する。単一選択・チェック済みでは何も送らない。付かなければ cursor_mismatch（Enter は送らない）。
func (o *Operator) checkOption(ctx context.Context, id string, ad agent.Adapter, n int, j *askcard.Journal) error {
	tg, ok := ad.(agent.Toggler)
	if !ok {
		return nil
	}
	toggle := func(ctx context.Context) ([]agent.Key, bool) {
		text, err := o.deps.Tmux.Capture(ctx, id, pane.CaptureLines)
		if err != nil {
			return nil, false
		}
		return tg.ToggleKeys(agent.NewScreen(pane.SplitLines(text)), n), true
	}
	keys, ok := toggle(ctx)
	if !ok {
		return apperr.New(apperr.TmuxError)
	}
	if len(keys) == 0 {
		return nil
	}
	j.Toggled(n, false)
	if err := o.sendKeys(ctx, id, askcard.KeyNames(keys)...); err != nil {
		return err
	}
	checked, err := o.waitFor(ctx, askcard.Settle, askcard.Step, func(ctx context.Context) bool {
		keys, ok := toggle(ctx)
		return ok && len(keys) == 0
	})
	if err != nil {
		return err
	}
	if !checked {
		return apperr.New(apperr.CursorMismatch, "target", n, "reason", "not_checked")
	}
	return nil
}

// awaitCardClosed は、選んだ Enter のあとにカードが閉じるまで待つ（上限 accept_timeout）。閉じたら true。
//
// カードが閉じないまま、次の 2 つのどちらかになったら待ちを区切る。
//   - カーソルが Submit の行に移った（agent.Submitter。omp v19）。回答はまだ確定していないので、Enter を 1 回だけ送って確定する。
//   - 別の質問が開いた（質問が複数のフォーム）。選んだ分は済んでいて、次の質問は ask_card で読み直して選ぶ。閉じてはいない（false）。
//
// 上限まで待っても、Submit の行のまま（Submit の Enter が効かない）か html フォームの同じ質問のままなら、cursor_mismatch（reason: not_submitted）。
// 呼び出し側が Restore で付けた印を戻す。
func (o *Operator) awaitCardClosed(ctx context.Context, id string, ad agent.Adapter, card agent.Card, j *askcard.Journal) (bool, error) {
	sub, _ := ad.(agent.Submitter)
	submitted := false
	nextQuestion := false
	stuck := false // 最後に読んだ画面が、確定していない Submit の行か同じ質問
	var sendErr error
	closed, err := o.waitFor(ctx, o.deps.Cfg.AcceptTimeout, pollStep, func(ctx context.Context) bool {
		st, rd := o.look(ctx, id, ad)
		stuck = false
		if st != agent.StateAsking {
			return st != agent.StateUnknown
		}
		screen := agent.NewScreen(rd.Lines)
		if sub != nil && sub.SubmitFocused(screen) {
			stuck = true
			if submitted {
				return false
			}
			submitted = true
			if sendErr = o.sendKeys(ctx, id, "Enter"); sendErr != nil {
				j.SendFailed(true)
			}
			return sendErr != nil
		}
		c, ok := ad.ParseCard(screen)
		nextQuestion = ok && askcard.NextQuestion(card, c)
		stuck = ok && askcard.SameQuestion(card, c)
		return nextQuestion
	})
	switch {
	case sendErr != nil:
		return false, sendErr
	case err != nil:
		return false, err
	case !closed && stuck:
		return false, apperr.New(apperr.CursorMismatch, "reason", "not_submitted")
	}
	return closed && !nextQuestion, nil
}

// nav はペイン id の質問カードの操作。
func (o *Operator) nav(id string, ad agent.Adapter) askcard.Nav {
	return askcard.Nav{ID: id, Ad: ad, Reg: o.reg, Tmux: o.deps.Tmux, Wait: o.waitFor}
}

// submitCustom は、カード card の「その他」を選んだ状態で text を貼り付けて Enter を送る。
// Enter のあとも質問のままでカードが読めない（自由入力欄が別に開いた）ときは、もう 1 度だけ貼り付けて Enter を送る。
// カーソルが Submit の行に移った（omp v19。入力はその行に入っている）、または別の質問が開いたときは、入力欄は開いていない。
// html フォーム（card.Inline）は入力欄が別に開かないので、貼り直さない（次の欄がカードとして読めなくても、そこへは貼らない）。
func (o *Operator) submitCustom(ctx context.Context, id string, ad agent.Adapter, text string, card agent.Card, j *askcard.Journal) error {
	enter := func() error {
		if err := o.deps.Tmux.Paste(ctx, id, text); err != nil {
			return pane.TmuxError(err)
		}
		return o.enter(ctx, id, j)
	}
	if err := enter(); err != nil {
		return err
	}
	sub, _ := ad.(agent.Submitter)
	inputOpen := false
	if _, err := o.waitFor(ctx, o.deps.Cfg.AcceptTimeout, pollStep, func(ctx context.Context) bool {
		st, rd := o.look(ctx, id, ad)
		if st != agent.StateAsking {
			return true
		}
		screen := agent.NewScreen(rd.Lines)
		if sub != nil && sub.SubmitFocused(screen) {
			return true
		}
		c, ok := ad.ParseCard(screen)
		inputOpen = !ok && card.Inline == nil
		return !ok || askcard.NextQuestion(card, c)
	}); err != nil {
		return err
	}
	if inputOpen {
		return enter()
	}
	return nil
}
