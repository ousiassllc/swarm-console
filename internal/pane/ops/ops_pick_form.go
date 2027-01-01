package ops

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/askcard"
)

// PickAnswers は質問フォームの質問に、先頭から順に answers で答えて Submit まで進める（Issue #185）。
// 答えの数はフォームの質問の数に合わせる（フォームの全問を会話の記録から読めたとき。読めないときは画面の質問の数まで）。
// 答えを送る前（スクロールしている画面の Home を除く）に、答えが質問の選択肢の範囲・「その他」の可否に合うか確かめる。送ったあと画面が想定と合わなければ、次の Enter は送らずに止める。
//   - 普通の画面：質問ごとに画面を読み直し、質問が合っているか・カーソルが合ったかを確かめて答える（PickAsk と同じ）。最後は Submit の Enter まで。
//   - tern の画面（TSP）：画面にカーソルも質問の進みも映らないので、最初の位置（recommended、無ければ 1 番）からの差分のキーを質問ごとにまとめて送る。「その他」への自由入力は断る。
//     確定したあと、会話の記録に書かれた答えと照らし合わせ、違えば ok=false で記録の答えを返す。
func (o *Operator) PickAnswers(ctx context.Context, ref pane.Ref, answers []pane.PickAnswer) (pane.PickResult, error) {
	if len(answers) == 0 {
		return pane.PickResult{}, apperr.New(apperr.InvalidArgs, "field", "answers")
	}
	answers, err := askcard.NormalizeAnswers(answers)
	if err != nil {
		return pane.PickResult{}, err
	}
	for _, a := range answers {
		if a.Text != "" {
			if err := o.checkText(a.Text); err != nil {
				return pane.PickResult{}, err
			}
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
	back := len(form) // Submit の段からは 1 問目へ戻る（先頭の質問の Shift+Tab は動かない）
	if back == 0 {
		back = len(answers)
	}
	card, rd, _, err := o.openCard(ctx, p.ID, ad, back) // 質問の順は answersOnScreen が 1 問目から確かめる
	if err != nil {
		return pane.PickResult{}, err
	}
	if rd.Native {
		form = rd.Form
	}
	if len(form) > 0 {
		if err := askcard.CheckAnswers(form, answers); err != nil {
			return pane.PickResult{}, err
		}
	}
	if rd.Native {
		return o.answersNative(ctx, p, ad, rd, form, answers)
	}
	if err := askcard.CheckInlineForm(*card, form, answers); err != nil {
		return pane.PickResult{}, err
	}
	return o.answersOnScreen(ctx, p, ad, *card, form, answers)
}

// answersNative は tern の画面のペインで answers を送る。質問ごとに、カーソルを最初の位置から n へ動かす Up/Down → （複数選択なら Space）→ Enter を
// 1 回の send-keys で送り、画面が描き直されるのを待って次の質問へ進む。最後の質問のあとはカーソルが Submit に移るので、まだ質問のままなら Enter を 1 回送って確定する。
// 画面からは質問の進みもカーソルも読めない。そのため、フォームの全問を読めないとき・「その他」への自由入力・
// recommended を持つ複数選択（最初からチェックが付いているか画面から分からない）は、キーを 1 つも送らずに断る。
// フォーカスが質問の枠に無い（人や 1 回だけの Esc で入力欄へ移った）・人がカーソルを動かしたあとは、キーが答えのとおりに効かない。
// そのため確定したあとに、会話の記録に rd.AskID の結果として書かれた答えを読み、送った答えと 1 つでも違う（読めないときも）なら ok=false にする。
// 確定したときに返す answers は、記録に書かれた答え（読めなければ無し）。
func (o *Operator) answersNative(ctx context.Context, p pane.PaneState, ad agent.Adapter, rd pane.Reading, form []agent.FormQuestion, answers []pane.PickAnswer) (pane.PickResult, error) {
	if len(form) == 0 {
		return pane.PickResult{}, apperr.New(apperr.CursorMismatch, "reason", "native_form", "questions", 0)
	}
	steps := make([][]string, len(answers))
	got := make([]pane.PickedAnswer, len(answers))
	for i, a := range answers {
		if a.Text != "" {
			return pane.PickResult{}, apperr.New(apperr.CustomNotAllowed, "reason", "native", "question", i+1)
		}
		q := form[i]
		start := 1
		for _, opt := range q.Options {
			if opt.Recommended {
				start = opt.N
				if q.Multi {
					return pane.PickResult{}, apperr.New(apperr.CursorMismatch, "reason", "native_multi_recommended", "question", i+1)
				}
				break
			}
		}
		targets := a.Ns
		if len(targets) == 0 {
			targets = []int{a.N}
		}
		var keys []string
		cur := start
		for _, n := range targets {
			move, err := agent.ArrowKeys(cur, n)
			if err != nil {
				return pane.PickResult{}, apperr.As(err)
			}
			keys = append(keys, askcard.KeyNames(move)...)
			if q.Multi {
				keys = append(keys, "Space")
			}
			cur = n
		}
		steps[i] = append(keys, "Enter")
		got[i] = askcard.Answer(i+1, askcard.OptionsOf(q, targets))
	}
	for _, keys := range steps {
		if err := o.sendKeys(ctx, p.ID, keys...); err != nil {
			return pane.PickResult{}, err
		}
		if err := o.sleep(ctx, nativeSubmitSettle); err != nil {
			return pane.PickResult{}, err
		}
	}
	if st, _ := o.look(ctx, p.ID, ad); st == agent.StateAsking {
		if err := o.sendKeys(ctx, p.ID, "Enter"); err != nil {
			return pane.PickResult{}, err
		}
	}
	closed, err := o.waitFor(ctx, o.deps.Cfg.AcceptTimeout, pollStep, func(ctx context.Context) bool {
		st, _ := o.look(ctx, p.ID, ad)
		return st != agent.StateAsking && st != agent.StateUnknown
	})
	if err != nil {
		return pane.PickResult{}, err
	}
	if !closed {
		return pane.PickResult{OK: false, State: o.stateOf(ctx, p.ID), Answers: got}, nil
	}
	actual, ok := o.recordedAnswers(ad, rd, form)
	match := ok && sameAnswers(answers, actual)
	if !match {
		o.deps.Logger.Warn("tern の画面で送った答えと、会話の記録に確定した答えが違いました", "pane", p.ID, "recorded", ok)
	}
	return pane.PickResult{OK: match, State: o.stateOf(ctx, p.ID), CardClosed: true, Answers: actual}, nil
}

// recordedAnswers は会話の記録に rd.AskID の結果として書かれた答えを、質問ごとの PickedAnswer にする（選択肢は form のもの）。読めなければ ok=false。
func (o *Operator) recordedAnswers(ad agent.Adapter, rd pane.Reading, form []agent.FormQuestion) ([]pane.PickedAnswer, bool) {
	aa, ok := ad.(agent.AskAnswers)
	if !ok || rd.AskID == "" {
		return nil, false
	}
	rec, ok := aa.AskAnswers(rd.PID, rd.AskID, form)
	if !ok {
		return nil, false
	}
	out := make([]pane.PickedAnswer, len(rec))
	for i, a := range rec {
		out[i] = askcard.Answer(i+1, askcard.OptionsOf(form[i], a.Picks))
		out[i].Custom = a.Custom
	}
	return out, true
}

// sameAnswers は記録の答え actual が、送った answers（番号だけ。Ns は小さい順）と質問の数・各問の選択肢まで同じか。
func sameAnswers(answers []pane.PickAnswer, actual []pane.PickedAnswer) bool {
	if len(actual) != len(answers) {
		return false
	}
	for i, a := range answers {
		r := actual[i]
		want := a.Ns
		if len(want) == 0 {
			want = []int{a.N}
		}
		var got []int
		if r.Picked != nil {
			got = []int{r.Picked.N}
		}
		for _, o := range r.Picks {
			got = append(got, o.N)
		}
		if r.Custom || !slices.Equal(got, want) {
			return false
		}
	}
	return true
}

// answersOnScreen は普通の画面のペインで answers を順に答える。2 つ目からは、前の答えのあとに次の質問が開いたのを確かめてから答える。
// form が分かるときは、画面の質問が答えようとしている質問か（ほかの質問の文なら cursor_mismatch）を確かめる。
// 次の質問が開かずに Submit の行やフォームの終わりになったときは、残りの答えは送らずに cursor_mismatch（reason: form_ended）で止める。
func (o *Operator) answersOnScreen(ctx context.Context, p pane.PaneState, ad agent.Adapter, card agent.Card, form []agent.FormQuestion, answers []pane.PickAnswer) (pane.PickResult, error) {
	got := make([]pane.PickedAnswer, 0, len(answers))
	j := askcard.Journal{Inline: card.Inline != nil}
	fail := func(err error) (pane.PickResult, error) {
		return pane.PickResult{}, o.nav(p.ID, ad).Restore(ctx, &j, err)
	}
	for i, a := range answers {
		j.At = i
		if i > 0 {
			next, err := o.awaitNextQuestion(ctx, p.ID, ad, card.Question)
			if err != nil {
				return fail(withQuestion(err, i+1))
			}
			card = next
		}
		if len(form) > 0 && !askcard.QuestionOpen(form, i, card) {
			return fail(apperr.New(apperr.CursorMismatch, "reason", "question_mismatch", "question", i+1))
		}
		var ans pane.PickedAnswer
		if len(a.Ns) > 0 {
			picks, err := o.answerChecks(ctx, p.ID, ad, card, a.Ns, a.Text, &j)
			if err != nil {
				return fail(withQuestion(err, i+1))
			}
			ans = askcard.Answer(i+1, picks)
			ans.Custom = a.Text != ""
		} else {
			picked, err := o.answerCard(ctx, p.ID, ad, card, a, &j)
			if err != nil {
				return fail(withQuestion(err, i+1))
			}
			ans = pane.PickedAnswer{Question: i + 1, Picked: picked, Custom: a.Text != ""}
		}
		got = append(got, ans)
		j.At = i + 1 // Enter で次の質問（最後の質問のあとは Submit の行）へ進んだ
	}
	closed, err := o.awaitCardClosed(ctx, p.ID, ad, card.Question)
	if err != nil {
		return pane.PickResult{}, err
	}
	return pane.PickResult{OK: closed, State: o.stateOf(ctx, p.ID), CardClosed: closed, Answers: got}, nil
}

// awaitNextQuestion は、答えの Enter のあとに次の質問のカード（question と別の質問）が開くまで待つ（上限 accept_timeout）。
// Submit の行に移った・フォームが閉じた・上限までに開かなかったときは cursor_mismatch（reason: form_ended）。
func (o *Operator) awaitNextQuestion(ctx context.Context, id string, ad agent.Adapter, question string) (agent.Card, error) {
	sub, _ := ad.(agent.Submitter)
	var next agent.Card
	var last []string
	ended := false
	opened, err := o.waitFor(ctx, o.deps.Cfg.AcceptTimeout, pollStep, func(ctx context.Context) bool {
		st, rd := o.look(ctx, id, ad)
		last = rd.Lines
		if st != agent.StateAsking {
			ended = st != agent.StateUnknown
			return ended
		}
		screen := agent.NewScreen(rd.Lines)
		if sub != nil && sub.SubmitFocused(screen) {
			ended = true
			return true
		}
		if c, ok := ad.ParseCard(screen); ok && c.Question != question {
			next = c
			return true
		}
		return false
	})
	if err != nil {
		return agent.Card{}, err
	}
	if !opened && askcard.TailView(ad, last) { // 次の質問の選択肢の続きの文だけでは決まらない
		head, err := o.nav(id, ad).RevealHead(ctx)
		if err != nil || head.Question != question {
			return head, err
		}
	}
	if !opened && cardview.OffscreenCard(ad, last) != nil {
		return agent.Card{}, askcard.OffscreenError()
	}
	if !opened || ended {
		return agent.Card{}, apperr.New(apperr.CursorMismatch, "reason", "form_ended")
	}
	return next, nil
}

// withQuestion は err が *apperr.Error なら details.question を足して返す（すでにあれば変えない）。
func withQuestion(err error, n int) error {
	e := apperr.As(err)
	if _, ok := e.Details["question"]; ok {
		return e
	}
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details["question"] = n
	return e
}
