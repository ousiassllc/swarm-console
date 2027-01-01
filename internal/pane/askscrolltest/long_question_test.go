package askscrolltest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// 最終レビューの指摘（Issue #257）：選択肢が同じで質問文が画面に入らないフォーム、届いたのにエラーを返した Enter、文が同じ次の質問。

// sameOptions は選択肢が同じで、質問文が長く末尾まで同じ質問を names の数だけ並べたフォーム。
func sameOptions(t *testing.T, kind string, names ...string) []agent.FormQuestion {
	t.Helper()
	var sets []string
	for _, n := range names {
		sets = append(sets, fieldset(n+" "+strings.TrimSpace(strings.Repeat("rearranges the placeholder blocks so that every panel stays readable ", 11)), kind, "*Yes", "No"))
	}
	return askForm(t, sets...)
}

// 質問文の全文が画面に入らなくても、下に映る次の質問・Submit と、上の閉じた質問で何問目かを決めて読み、答える。
func TestSameOptionsWithLongQuestions(t *testing.T) {
	for height := 6; height <= 16; height++ {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			form := sameOptions(t, "radio", "First", "Second", "Third")
			for i, q := range form {
				for row := range 3 { // 2 は「その他」の行
					f, ref, s := simFixture(t, height, form)
					s.enter(i)
					s.row = row
					s.draw()
					c, err := f.reg.Card(context.Background(), ref)
					if err != nil || c == nil || c.Question != q.Question || c.Current != i+1 || len(c.Options) != 2 || c.Cursor != row+1 {
						t.Fatalf("質問 %d 行 %d: card = %+v err = %v", i+1, row, c, err)
					}
				}
				f, ref, s := simFixture(t, height, form)
				s.enter(i)
				s.draw()
				if _, err := pickAsk(t, f, ref, 2, ""); err != nil || !slices.Equal(s.answers()[i], []int{2}) {
					t.Errorf("質問 %d: err = %v answers = %v ops = %v", i+1, err, s.answers(), opStrings(f))
				}
			}
			f, ref, s := simFixture(t, height, form)
			res, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{N: 1}, pane.PickAnswer{N: 2})
			if want := [][]int{{2}, {1}, {2}}; err != nil || !res.OK || !s.submitted || !reflect.DeepEqual(s.answers(), want) {
				t.Errorf("res = %+v err = %v answers = %v ops = %v", res, err, s.answers(), opStrings(f))
			}
		})
	}
}

// failEnter は nth 回目（1 始まり）の Enter を、届くのに送信はエラーを返すようにする。late なら、次のキーが届いたときに処理される。
func (s *ompForm) failEnter(nth int, late bool) {
	seen, held, failing := 0, false, false
	s.f.env.Tmux.OnOp(func(o panetest.Op) {
		if held {
			held = false
			s.key("Enter")
			s.draw()
		}
		if slices.Equal(o.Keys, []string{"Enter"}) {
			seen++
			failing = seen == nth
			if held = failing && late; held {
				return
			}
		}
		s.apply(o)
	})
	s.f.env.Tmux.FailKeys(func([]string) error {
		if !failing {
			return nil
		}
		failing = false
		return errors.New("send-keys: 時間切れ")
	})
}

// 最初から選ばれている番号の Enter が、届いたのにエラーになっても、答え始めた質問へ戻して restored を返す。
func TestRestoreAfterDeliveredEnterError(t *testing.T) {
	radios := func(t *testing.T) []agent.FormQuestion { return threeRadios(t)[:2] }
	checks := func(t *testing.T) []agent.FormQuestion {
		return askForm(t, fieldset("Pick the extras", "checkbox", "*Cheese", "Basil"), fieldset("Pick the sides", "checkbox", "*Fries", "Salad"))
	}
	pick, check := pane.PickAnswer{N: 1}, pane.PickAnswer{Ns: []int{1}}
	for _, tc := range []struct {
		name   string
		form   func(*testing.T) []agent.FormQuestion
		answer pane.PickAnswer
		nth    int
		height int
	}{
		{"単一選択", radios, pick, 1, 20},
		{"単一選択・最後の質問", radios, pick, 2, 20},
		{"複数選択", checks, check, 1, 20},
		{"複数選択・最後の質問", checks, check, 2, 20},
		{"複数選択・スクロール", checks, check, 1, 5},
	} {
		for how, late := range map[string]bool{"届いた": false, "次のキーと一緒に届いた": true} {
			t.Run(tc.name+"・"+how, func(t *testing.T) {
				form := tc.form(t)
				f, ref, s := simFixture(t, tc.height, form)
				s.failEnter(tc.nth, late)
				_, err := pickAnswers(t, f, ref, tc.answer, tc.answer)
				e := apperr.As(err)
				if e.Code != apperr.TmuxError || e.Details["restored"] != true || e.Details["left"] != nil {
					t.Errorf("err = %v details = %v ops = %v", err, e.Details, opStrings(f))
				}
				if s.active != 0 || s.submitted || !reflect.DeepEqual(s.answers(), [][]int{{1}, {1}}) {
					t.Errorf("active = %d submitted = %v answers = %v ops = %v", s.active, s.submitted, s.answers(), opStrings(f))
				}
			})
		}
	}
}

// 質問文が同じで選択肢が違う質問が続いても、次の質問が開いたと読んで answers で答える。
func TestPickAnswersWhenNextQuestionHasSameText(t *testing.T) {
	for _, height := range []int{6, 8, 40} {
		f, ref, s := simFixture(t, height, askForm(t, fieldset("Pick one", "radio", "*Small", "Large"), fieldset("Pick one", "radio", "*Red", "Blue")))
		res, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{N: 2})
		if want := [][]int{{2}, {2}}; err != nil || !res.OK || !s.submitted || !reflect.DeepEqual(s.answers(), want) {
			t.Errorf("height=%d res = %+v err = %v answers = %v ops = %v", height, res, err, s.answers(), opStrings(f))
		}
	}
}

// フォームが閉じうる Enter（1 問のフォーム・Submit の行）の送信がエラーなら、戻すキーを 1 つも送らない。
// 遅れて届くと、キーはフォームを閉じて動き出した画面へ届く。
func TestNoKeysAfterFailedClosingEnter(t *testing.T) {
	for _, tc := range []struct {
		name      string
		questions int
		nth       int
	}{
		{"1 問のフォーム", 1, 1},
		{"Submit の行", 2, 3},
	} {
		for how, late := range map[string]bool{"届いた": false, "あとで届く": true} {
			t.Run(tc.name+"・"+how, func(t *testing.T) {
				f, ref, s := simFixture(t, 20, threeRadios(t)[:tc.questions])
				s.failEnter(tc.nth, late)
				answers := slices.Repeat([]pane.PickAnswer{{N: 2}}, tc.questions)
				_, err := pickAnswers(t, f, ref, answers...)
				e := apperr.As(err)
				closed := e.Details["form_closed"] == true
				if e.Code != apperr.TmuxError || e.Details["restored"] != false || closed == late {
					t.Errorf("err = %v details = %v ops = %v", err, e.Details, opStrings(f))
				}
				if ops := f.env.Tmux.Ops(); !slices.Equal(ops[len(ops)-1].Keys, []string{"Enter"}) {
					t.Errorf("Enter のあとにキーを送っています: %v", opStrings(f))
				}
			})
		}
	}
}

// 短い質問文が、長い質問文の終わりと同じで選択肢も同じでも、上が隠れた長い質問を短い質問と取り違えない。
func TestShortQuestionIsNotTakenForTailOfLongOne(t *testing.T) {
	long := strings.Repeat("rearranges the placeholder blocks so that every panel stays readable ", 11) + "Proceed?"
	for _, height := range []int{6, 7, 9, 30} {
		f, ref, s := simFixture(t, height, askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset(long, "radio", "*Yes", "No")))
		s.enter(1)
		s.draw()
		card, err := f.reg.Card(context.Background(), ref)
		if err != nil || card == nil {
			t.Fatalf("height=%d card = %v err = %v", height, card, err)
		}
		if card.Current == 1 {
			t.Errorf("height=%d: 開いていない 1 問目と読んでいます: %+v", height, card)
		}
	}
}

// 開いている質問が決まらないとき、映っている終わりの文を短い質問として返さず、ask_pick は何も送らずに断る。
func TestUndeterminedQuestionIsBlockedAndNotAnswered(t *testing.T) {
	long := strings.Repeat("rearranges the placeholder blocks so that every panel stays readable ", 11) + strings.Repeat("x", 68) + " Proceed?"
	form := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset(long, "radio", "*Yes", "No"), fieldset("Last", "radio", "*Yes", "No"))
	f, ref, s := simFixture(t, 5, form)
	s.enter(1)
	s.row, s.other[1] = 2, strings.Repeat("dummy words ", 9)
	s.draw()
	card, err := f.reg.Card(context.Background(), ref)
	if err != nil || card == nil || card.Question != "" || len(card.Options) != 0 || card.Current != 0 || !card.Inline.Offscreen {
		t.Fatalf("card = %+v err = %v", card, err)
	}
	for name, in := range map[string]struct {
		n    int
		text string
	}{"番号": {n: 2}, "文章": {text: "dummy"}} {
		_, err := pickAsk(t, f, ref, in.n, in.text)
		if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "offscreen" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if ops := f.env.Tmux.Ops(); len(ops) != 0 || !reflect.DeepEqual(s.answers(), [][]int{{1}, {1}, {1}}) {
		t.Errorf("ops = %v answers = %v", opStrings(f), s.answers())
	}
}

// screenForm の画面と、record の記録が違う（disabled の選択肢が画面に出ないなど）擬似端末。
func mismatched(t *testing.T, height int, record, screen []agent.FormQuestion) (*fixture, pane.Ref, *ompForm) {
	t.Helper()
	f, ref := inlineFixture(t, record, "")
	s := newOmpForm(t, f, height, screen)
	s.start()
	return f, ref, s
}

// 開いている質問の選択肢が記録と違い、残った並びが別の質問と同じでも、別の質問の番号と文を付けない。
func TestSingleOptionMatchThatContradictsQuestionIsNotBound(t *testing.T) {
	record := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset("Delete the files?", "radio", "*Yes", "No", "Gone"), fieldset("Last", "radio", "*Up", "Down"))
	screen := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset("Delete the files?", "radio", "*Yes", "No"), fieldset("Last", "radio", "*Up", "Down"))
	for _, height := range []int{6, 40} {
		f, ref, s := mismatched(t, height, record, screen)
		s.enter(1)
		s.draw()
		card, err := f.reg.Card(context.Background(), ref)
		if err != nil || card == nil || card.Question == "Proceed?" || card.Current == 1 {
			t.Errorf("height=%d card = %+v err = %v", height, card, err)
		}
	}
}

// 記録と突き合わせられなくても、質問文の全部が映っていて取り違えようがなければ、番号で答えられる。
func TestFullyShownUnmatchedQuestionIsAnswerable(t *testing.T) {
	record := askForm(t, fieldset("Pick A", "radio", "*Red", "Gone", "Blue"), fieldset("Pick B", "radio", "*Cat", "Gone", "Dog"), fieldset("Pick C", "radio", "*Up", "Gone", "Down"))
	screen := askForm(t, fieldset("Pick A", "radio", "*Red", "Blue"), fieldset("Pick B", "radio", "*Cat", "Dog"), fieldset("Pick C", "radio", "*Up", "Down"))
	for _, height := range []int{6, 8} {
		f, ref, s := mismatched(t, height, record, screen)
		card, err := f.reg.Card(context.Background(), ref)
		if err != nil || card == nil || card.Question != "Pick A" || card.Current != 1 {
			t.Fatalf("height=%d card = %+v err = %v", height, card, err)
		}
		if _, err := pickAsk(t, f, ref, 2, ""); err != nil || !reflect.DeepEqual(s.answers()[0], []int{2}) {
			t.Errorf("height=%d err = %v answers = %v ops = %v", height, err, s.answers(), opStrings(f))
		}
	}
}

// 質問文が画面の上へ隠れて前の選択肢の続きの行だけが残るとき、その行に別の質問の見出しがあっても、並びで決まる質問を断らない。
func TestContinuationLinesDoNotContradictBoundQuestion(t *testing.T) {
	long := strings.Repeat("rearranges the placeholder blocks so that every panel stays readable ", 3)
	form := askForm(t, fieldset("Scope", "radio", "*Small", "Large"),
		fieldset("Which plan should we take?", "radio", "Plan A "+long+"and limits the Scope to one file", "Plan B "+long+"and widens the Scope", "Plan C stop here"),
		fieldset("Last", "radio", "*Up", "Down"))
	for height, n := range map[int]int{5: 2, 6: 2, 7: 2, 8: 3, 9: 3} {
		f, ref, s := simFixture(t, height, form)
		s.enter(1)
		s.draw()
		if _, err := pickAsk(t, f, ref, n, ""); err != nil || !reflect.DeepEqual(s.answers()[1], []int{n}) {
			t.Errorf("height=%d n=%d err = %v answers = %v ops = %v", height, n, err, s.answers(), opStrings(f))
		}
	}
}

// 並びだけで決まる短い質問の文が、画面に映るもっと長い質問文の終わりでも、短い質問に結び付けない。
func TestShortQuestionInsideLongerShownQuestionIsNotBound(t *testing.T) {
	record := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset("Delete all files. Proceed?", "radio", "*Yes", "No", "Gone"), fieldset("Last", "radio", "*Up", "Down"))
	screen := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset("Delete all files. Proceed?", "radio", "*Yes", "No"), fieldset("Last", "radio", "*Up", "Down"))
	for _, height := range []int{6, 40} {
		f, ref, s := mismatched(t, height, record, screen)
		s.enter(1)
		s.draw()
		card, err := f.reg.Card(context.Background(), ref)
		if err != nil || card == nil || card.Question != "Delete all files. Proceed?" || card.Current != 2 {
			t.Fatalf("height=%d card = %+v err = %v", height, card, err)
		}
		if _, err := pickAsk(t, f, ref, 2, ""); err != nil || !reflect.DeepEqual(s.answers()[1], []int{2}) {
			t.Errorf("height=%d err = %v answers = %v ops = %v", height, err, s.answers(), opStrings(f))
		}
	}
}

// 同じ最後の選択肢を持つ質問が複数あるときも、前の選択肢の続きの行にある別の質問の見出しで、開いている質問を断らない。
func TestContinuationLinesDoNotNarrowToAnotherQuestion(t *testing.T) {
	long := strings.Repeat("rearranges the placeholder blocks so that every panel stays readable ", 3)
	form := askForm(t, fieldset("Scope", "radio", "*Small", "Skip"),
		fieldset("Which plan should we take?", "radio", "Plan A "+long+"and limits the Scope to one file", "Skip"))
	for _, height := range []int{5, 6} {
		f, ref, s := simFixture(t, height, form)
		s.enter(1)
		s.row = 1
		s.draw()
		if _, err := pickAsk(t, f, ref, 2, ""); err != nil || !reflect.DeepEqual(s.answers()[1], []int{2}) {
			t.Errorf("height=%d err = %v answers = %v ops = %v", height, err, s.answers(), opStrings(f))
		}
	}
}

// 開いている質問の一部しか映らなくても、下や上の行から別の質問と分かる画面は、短い質問や並びだけが合う質問に結び付けない。
func TestOtherQuestionIsNotBoundFromPartialScreen(t *testing.T) {
	long := strings.Repeat("rearranges the placeholder blocks so that every panel stays readable ", 11)
	for name, second := range map[string]string{"終わりが短い質問と同じ": "Delete " + long + "and continue. Proceed?", "下に次の質問が映る": "Delete " + long + "and wipe the disk?"} {
		record := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset(second, "radio", "*Yes", "No", "Gone"), fieldset("Last", "radio", "*Up", "Down"))
		screen := askForm(t, fieldset("Proceed?", "radio", "*Yes", "No"), fieldset(second, "radio", "*Yes", "No"), fieldset("Last", "radio", "*Up", "Down"))
		for _, height := range []int{5, 6, 7, 8, 9, 10} {
			f, ref, s := mismatched(t, height, record, screen)
			s.enter(1)
			s.row = 2
			s.draw()
			card, err := f.reg.Card(context.Background(), ref)
			if err == nil && card != nil && (card.Current == 1 || card.Question == "Proceed?") {
				t.Errorf("%s height=%d: 1 問目に結び付けています: current = %d question = %q", name, height, card.Current, card.Question)
			}
		}
	}
}
