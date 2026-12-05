package nativetest

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// Issue #185: 質問が 4 つのフォーム（testdata/native/omp/ask-form-4.jsonl。実機の記録の形：ask の html に fieldset が 4 つ、radio・checkbox、checked がおすすめ）。
// 記録の 1〜4 行目まで書くと、4 問を聞いている最中（5・6 行目は、取り消された結果と中断）。
const askFormLines = 4

func newFormRig(t *testing.T) *rig {
	t.Helper()
	return newRigFrom(t, "ask-form-4.jsonl", askFormLines, nil, nil, nil)
}

// 4 問すべてを返す。1 問目だけが画面に映るので、いま開いている質問の番号は決められない（current なし）。
func TestAskCardReturnsEveryQuestionOfFormOnTernScreen(t *testing.T) {
	g := newFormRig(t)
	card, err := g.reg.Card(context.Background(), g.nativeRef())
	if err != nil {
		t.Fatal(err)
	}
	if card == nil || len(card.Form) != 4 || card.Current != 0 {
		t.Fatalf("card = %+v", card)
	}
	if !strings.HasPrefix(card.Question, "1. 入力の検証") || card.Cursor != 2 {
		t.Errorf("画面のカードは 1 問目のはず: question=%q cursor=%d", card.Question, card.Cursor)
	}
	type want struct {
		prefix string
		opts   int
		multi  bool
		rec    int // おすすめの選択肢の番号（0 は無し）
	}
	for i, w := range []want{{"1. 入力の検証", 3, false, 2}, {"2. 時刻の入れ方", 2, false, 1}, {"3. 対応する範囲", 3, true, 0}, {"4. claim の型", 2, false, 1}} {
		q := card.Form[i]
		rec := 0
		for _, o := range q.Options {
			if o.Recommended {
				rec = o.N
			}
		}
		if !strings.HasPrefix(q.Question, w.prefix) || len(q.Options) != w.opts || q.Multi != w.multi || rec != w.rec || !q.AllowsCustom {
			t.Errorf("Form[%d] = %+v, want %+v", i, q, w)
		}
	}
	if got := card.Form[0].Options[1].Label; got != "任意にする（おすすめ）" {
		t.Errorf("選択肢の文言 = %q", got)
	}
}

// answers でまとめて答える：質問ごとに、最初の位置（recommended、無ければ 1 番）からの Up/Down・（複数選択なら Space）・Enter を送り、最後に Submit の Enter。
// Submit の Enter で回答が記録され、作業に戻ったことを返す。記録された答え（details.answers）が送った答えと同じなので ok: true。
func TestAskPickAnswersSubmitsWholeFormOnTernScreen(t *testing.T) {
	g := newFormRig(t)
	g.onEnter(func(n int) {
		if n == 5 { // 4 問の Enter のあとの Submit の Enter で、回答が記録される
			g.write(askResult("必須にする", "入れない", "管理", "文字列"))
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {N: 3}, {N: 1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.CardClosed || res.State != agent.StateWorking || len(res.Answers) != 4 {
		t.Fatalf("res = %+v", res)
	}
	labels := []string{"必須にする", "入れない", "管理", "文字列"}
	for i, a := range res.Answers {
		if a.Question != i+1 || a.Custom || a.Picked == nil || a.Picked.Label != labels[i] {
			t.Errorf("Answers[%d] = %+v", i, a)
		}
	}
	got := strings.Join(g.env.Tmux.OpStrings(), " | ")
	want := "keys %0 Up Enter | keys %0 Down Enter | keys %0 Down Down Space Enter | keys %0 Enter | keys %0 Enter"
	if got != want {
		t.Errorf("送ったキー\n got=%s\nwant=%s", got, want)
	}
}

// askResult は ask-form-4.jsonl の ask の呼び出し（toolu_form4）に、answers が答えとして確定した記録の行（omp v19 の toolResult の形）。
func askResult(answers ...string) string {
	var b strings.Builder
	for i, a := range answers {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"name":"q%d","question":"q","answer":%q}`, i+1, a)
	}
	return `{"type":"message","id":"r","timestamp":"2026-12-05T14:02:00.000Z","message":{"role":"toolResult","toolCallId":"toolu_form4","toolName":"ask",` +
		`"content":[{"type":"text","text":"User answers: ..."}],"details":{"answers":[` + b.String() + `]}}}`
}

// 入力欄にフォーカスがある（Esc を 1 回だけ送ったあと）など、キーが答えのとおりに効かずに別の答えで確定したとき（実機で再現：1 問目が recommended のまま）。
// 記録された答えが送った答えと違うので ok: false にし、answers には送るつもりだった答えではなく、記録された実際の答えを返す。
func TestAskPickAnswersReturnsRecordedAnswersWhenTheyDiffer(t *testing.T) {
	g := newFormRig(t)
	g.onEnter(func(n int) {
		if n == 4 { // 最後の質問の Enter で確定した（Submit の Enter は送らない）
			g.write(askResult("任意にする（おすすめ）", "入れない", "読み取り", "数値"))
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {N: 1}, {N: 2}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !res.CardClosed || res.State != agent.StateWorking || len(res.Answers) != 4 {
		t.Fatalf("res = %+v", res)
	}
	want := []agent.Option{{N: 2, Label: "任意にする（おすすめ）", Recommended: true}, {N: 2, Label: "入れない"}, {N: 1, Label: "読み取り"}, {N: 2, Label: "数値"}}
	for i, a := range res.Answers {
		if a.Question != i+1 || a.Custom || a.Picks != nil || a.Picked == nil || *a.Picked != want[i] {
			t.Errorf("Answers[%d] = %+v, want picked %+v", i, a, want[i])
		}
	}
}

// 記録の答えの読み方：「その他」（Other: <文字>）は custom だけ、複数選択で 2 つ以上のチェックは picks に全部、空の答えは question だけ。どれも送った答えと違うので ok: false。
func TestAskPickAnswersReadsCustomAndSeveralChecksFromRecord(t *testing.T) {
	g := newFormRig(t)
	g.onEnter(func(n int) {
		if n == 5 {
			g.write(askResult("必須にする", "Other: 自由な, 答え", "読み取り, 管理", ""))
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {N: 3}, {N: 1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !res.CardClosed || len(res.Answers) != 4 {
		t.Fatalf("res = %+v", res)
	}
	a := res.Answers
	if a[0].Picked == nil || a[0].Picked.N != 1 || a[0].Custom || a[0].Picks != nil {
		t.Errorf("1 問目 = %+v", a[0])
	}
	if !a[1].Custom || a[1].Picked != nil || a[1].Picks != nil {
		t.Errorf("2 問目（その他）= %+v", a[1])
	}
	if a[2].Picked != nil || len(a[2].Picks) != 2 || a[2].Picks[0].Label != "読み取り" || a[2].Picks[1].Label != "管理" {
		t.Errorf("3 問目（2 つのチェック）= %+v", a[2])
	}
	if a[3].Question != 4 || a[3].Picked != nil || a[3].Picks != nil || a[3].Custom {
		t.Errorf("4 問目（答えなし）= %+v", a[3])
	}
}

// 送ったキーで取り消しになった（記録の結果に答えが無い）ときは、閉じても ok: false で、answers は付けない。
func TestAskPickAnswersNotOKWhenFormWasCancelled(t *testing.T) {
	g := newFormRig(t)
	g.onEnter(func(n int) {
		if n == 1 {
			g.appendFixture(6) // 取り消された ask の結果と中断
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {N: 3}, {N: 1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !res.CardClosed || res.State != agent.StateIdle || len(res.Answers) != 0 {
		t.Fatalf("res = %+v", res)
	}
}

// 送る前に合わない答えは、キーを 1 つも送らずに断る（数が質問と違う・範囲外・tern の画面では確かめられない「その他」への入力）。
func TestAskPickAnswersRefusedBeforeAnyKeyOnTernScreen(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers []pane.PickAnswer
		code    apperr.Code
	}{
		{"答えが足りない", []pane.PickAnswer{{N: 1}, {N: 1}}, apperr.InvalidArgs},
		{"範囲外", []pane.PickAnswer{{N: 1}, {N: 3}, {N: 1}, {N: 1}}, apperr.OptionOutOfRange},
		{"その他への入力", []pane.PickAnswer{{N: 1}, {N: 1}, {N: 1}, {Text: "自由"}}, apperr.CustomNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newFormRig(t)
			_, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
				return g.op.PickAnswers(context.Background(), g.nativeRef(), tc.answers)
			})
			if apperr.As(err).Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if ops := g.env.Tmux.OpStrings(); len(ops) != 0 {
				t.Errorf("キーを送った: %v", ops)
			}
		})
	}
}

// 質問が複数のフォームに n（1 問ぶん）だけ答えるのは、今まで通りキーを送らずに断る。
func TestAskPickSingleAnswerStillRefusesFormOnTernScreen(t *testing.T) {
	g := newFormRig(t)
	_, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAsk(context.Background(), g.nativeRef(), 1, "")
	})
	e := apperr.As(err)
	if e.Code != apperr.CursorMismatch || e.Details["reason"] != "native_form" || e.Details["questions"] != 4 {
		t.Fatalf("err = %v (%v)", err, e.Details)
	}
	if ops := g.env.Tmux.OpStrings(); len(ops) != 0 {
		t.Errorf("キーを送った: %v", ops)
	}
}

// send_escape：質問の枠にフォーカスがある限り、質問中の 1 回目の Esc は入力欄へフォーカスを移すだけで質問は開いたまま（omp v19）。
// 質問のままなら Esc をもう 1 回送る。2 回目で取り消され（記録に取り消しの結果と中断）、中断できたと返す。
func TestEscapeOnAskingTernScreenSendsSecondEscape(t *testing.T) {
	g := newFormRig(t)
	g.env.Tmux.OnOp(func(o panetest.Op) {
		if o.Kind == "keys" && o.Keys[0] == "Escape" && g.env.Tmux.CountKeys("Escape") == 2 {
			g.appendFixture(6)
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.EscapeResult, error) { return g.op.Escape(context.Background(), g.nativeRef()) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.Interrupted || res.State != agent.StateIdle {
		t.Fatalf("res = %+v", res)
	}
	if got := strings.Join(g.env.Tmux.OpStrings(), " | "); got != "keys %0 Escape | keys %0 Escape" {
		t.Errorf("送ったキー: %s", got)
	}
}

// AskForm（omp アダプタ）：答え待ちの間は全問を読み、取り消し・回答のあと（記録の最後が ask の呼び出しでない）は読めない。
// 記録を読むだけなので、tern の画面でない普通の画面のペインでも同じ。
func TestAskFormReadsPendingQuestionsOnly(t *testing.T) {
	g := newFormRig(t)
	af := g.env.Adapters["omp"].(agent.AskForm)
	form, ok := af.AskForm(os.Getpid())
	if !ok || len(form) != 4 {
		t.Fatalf("AskForm = %+v, %v", form, ok)
	}
	g.appendFixture(6)
	if form, ok := af.AskForm(os.Getpid()); ok {
		t.Fatalf("取り消しのあとは読めないはず: %+v", form)
	}
}

// 文言の " (recommended)" は外して Recommended に移し、checked の選択肢も Recommended にする。
func TestAskFormStripsRecommendedSuffix(t *testing.T) {
	g := newRig(t, 0, nil, nil, nil)
	g.write(`{"type":"message","id":"a","timestamp":"2026-12-05T14:00:00.000Z","message":{"role":"assistant","stopReason":"toolUse","content":[{"type":"toolCall","id":"t","name":"ask","arguments":{"questions":[` +
		`{"question":"Pick","options":["A (recommended)","B"]},{"question":"Size","options":["S","L"],"recommended":1}]}}]}}`)
	form, ok := g.env.Adapters["omp"].(agent.AskForm).AskForm(os.Getpid())
	if !ok || len(form) != 2 {
		t.Fatalf("AskForm = %+v, %v", form, ok)
	}
	if o := form[0].Options; o[0].Label != "A" || !o[0].Recommended || o[1].Recommended {
		t.Errorf("1 問目 = %+v", o)
	}
	if o := form[1].Options; o[0].Recommended || !o[1].Recommended {
		t.Errorf("2 問目 = %+v", o)
	}
}
