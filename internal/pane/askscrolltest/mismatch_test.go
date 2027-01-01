package askscrolltest

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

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
