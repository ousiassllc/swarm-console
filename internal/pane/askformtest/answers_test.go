package askformtest

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// Issue #185: 普通の画面の質問フォーム（実画面 ask-v19-form-1.txt・form-2.txt：Pick toppings（複数選択）と Pick a size の 2 問）に answers で答える。

// formAdapter は omp のアダプタに、会話の記録から読んだ全問（agent.AskForm）を足したもの。実機では pid の記録から読む。
type formAdapter struct {
	agent.Adapter
	form []agent.FormQuestion
}

func (a formAdapter) AskForm(int) ([]agent.FormQuestion, bool) { return a.form, true }

// 埋め込みの interface は Toggler・Submitter を引き継がないので、委譲する。
func (a formAdapter) ToggleKeys(s agent.Screen, n int) []agent.Key {
	return a.Adapter.(agent.Toggler).ToggleKeys(s, n)
}

func (a formAdapter) SubmitFocused(s agent.Screen) bool {
	return a.Adapter.(agent.Submitter).SubmitFocused(s)
}

func opt(n int, label string) agent.Option { return agent.Option{N: n, Label: label} }

var toppingsAndSize = []agent.FormQuestion{
	{Question: "Pick toppings", Multi: true, AllowsCustom: true, Options: []agent.Option{opt(1, "Cheese"), opt(2, "Ham"), opt(3, "Olives")}},
	{Question: "Pick a size", AllowsCustom: true, Options: []agent.Option{opt(1, "Small"), opt(2, "Large")}},
}

func screenOf(t *testing.T, file string) string {
	t.Helper()
	return strings.Join(agent.SampleLines(agenttest.Text(t, "omp", file)), "\n")
}

// formFixture は 1 問目（form-1）を出した状態。form が nil なら、全問は読めない（画面の質問だけで進める）。
func formFixture(t *testing.T, form []agent.FormQuestion) (*fixture, pane.Ref) {
	t.Helper()
	f := newFixture(t)
	f.env.Adapters["omp"] = agenttest.New(t, "omp")
	if form != nil {
		f.env.Adapters["omp"] = formAdapter{Adapter: f.env.Adapters["omp"], form: form}
	}
	return f, f.single(screenOf(t, "ask-v19-form-1.txt"), []string{"omp"})
}

// 1 問目（複数選択）は Space・Enter、次の質問が開いたのを確かめてから 2 問目の Enter、Submit の行で Enter を 1 回。画面が閉じたところまで返す。
func TestPickAnswersWalksTheWholeForm(t *testing.T) {
	f, ref := formFixture(t, toppingsAndSize)
	enters := 0
	f.env.Tmux.OnOp(func(o panetest.Op) {
		switch {
		case o.Kind == "keys" && o.Keys[0] == "Space":
			f.env.Tmux.SetScreen("%0", screenOf(t, "ask-v19-form-1-checked.txt"))
		case o.Kind == "keys" && o.Keys[0] == "Enter":
			enters++
			f.env.Tmux.SetScreen("%0", screenOf(t, []string{"", "ask-v19-form-2.txt", "ask-v19-multi-submit.txt", "idle-after-ask-v19.txt"}[enters]))
		}
	})
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{N: 1}, {N: 1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.CardClosed || res.State != agent.StateIdle || len(res.Answers) != 2 {
		t.Fatalf("res = %+v ops=%v logs=%s", res, opStrings(f), f.logs)
	}
	if a := res.Answers[0]; a.Question != 1 || a.Picked == nil || a.Picked.Label != "Cheese" {
		t.Errorf("Answers[0] = %+v", a)
	}
	if a := res.Answers[1]; a.Question != 2 || a.Picked == nil || a.Picked.Label != "Small" {
		t.Errorf("Answers[1] = %+v", a)
	}
	if got, want := opStrings(f), []string{"keys %0 Space", "keys %0 Enter", "keys %0 Enter", "keys %0 Enter"}; !slices.Equal(got, want) {
		t.Fatalf("ops = %v, want %v", got, want)
	}
}

// ask_card：全問と、画面に開いている質問の番号（2 問目の画面なら 2）を返す。
func TestCardReturnsFormAndCurrentQuestion(t *testing.T) {
	f, ref := formFixture(t, toppingsAndSize)
	for file, current := range map[string]int{"ask-v19-form-1.txt": 1, "ask-v19-form-2.txt": 2} {
		f.env.Tmux.SetScreen("%0", screenOf(t, file))
		card, err := f.reg.Card(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		if card == nil || card.Current != current || len(card.Form) != 2 || !card.Form[0].Multi || card.Form[1].Options[1].Label != "Large" {
			t.Fatalf("%s: card = %+v", file, card)
		}
	}
}

// 画面の質問が、答えようとしている質問と違う（フォームの 2 問目が開いている）ときは、Enter もカーソルのキーも送らずに止める。
func TestPickAnswersStopsWhenScreenIsOnAnotherQuestion(t *testing.T) {
	f, ref := formFixture(t, toppingsAndSize)
	f.env.Tmux.SetScreen("%0", screenOf(t, "ask-v19-form-2.txt"))
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{N: 1}, {N: 1}})
	})
	if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "question_mismatch" || e.Details["question"] != 1 {
		t.Fatalf("err = %v", err)
	}
	if got := opStrings(f); len(got) != 0 {
		t.Fatalf("キーを送った: %v", got)
	}
}

// 次の質問が開かずに Submit の行へ移った（答えが質問より多い）ときは、Submit の Enter を送らずに止める。
func TestPickAnswersDoesNotSubmitWhenFormEndsEarly(t *testing.T) {
	f, ref := formFixture(t, nil)
	f.env.Tmux.OnOp(func(o panetest.Op) {
		switch {
		case o.Kind == "keys" && o.Keys[0] == "Space":
			f.env.Tmux.SetScreen("%0", screenOf(t, "ask-v19-form-1-checked.txt"))
		case o.Kind == "keys" && o.Keys[0] == "Enter":
			f.env.Tmux.SetScreen("%0", screenOf(t, "ask-v19-multi-submit.txt"))
		}
	})
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{N: 1}, {N: 1}})
	})
	if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "form_ended" || e.Details["question"] != 2 {
		t.Fatalf("err = %v", err)
	}
	if got, want := opStrings(f), []string{"keys %0 Space", "keys %0 Enter"}; !slices.Equal(got, want) {
		t.Fatalf("ops = %v, want %v（Submit の Enter を送ってはいけない）", got, want)
	}
}

// 質問の数と答えの数が違う・選択肢の範囲外のときは、何も送らない。
func TestPickAnswersRefusedBeforeAnyKey(t *testing.T) {
	for name, answers := range map[string][]pane.PickAnswer{
		"答えが足りない": {{N: 1}},
		"範囲外":     {{N: 1}, {N: 3}},
	} {
		t.Run(name, func(t *testing.T) {
			f, ref := formFixture(t, toppingsAndSize)
			_, err := run(t, f.env.Clock, func() (pane.PickResult, error) { return f.op.PickAnswers(context.Background(), ref, answers) })
			if code := apperr.As(err).Code; code != apperr.InvalidArgs && code != apperr.OptionOutOfRange {
				t.Fatalf("err = %v", err)
			}
			if got := opStrings(f); len(got) != 0 {
				t.Fatalf("キーを送った: %v", got)
			}
		})
	}
}
