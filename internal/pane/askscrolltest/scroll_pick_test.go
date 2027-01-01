package askscrolltest

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Issue #257: 選択肢がカードより長い・質問が画面に収まらない html フォームを、擬似端末（ompForm）で読んで答える。

// longOptions は 1 つが 7 行前後になる選択肢。tail で終わりを区別する。
func longOptions(prefix string) []string {
	body := strings.Repeat("rearranges the placeholder blocks so that every dummy panel stays readable ", 6)
	return []string{prefix + " A " + body + "end of " + prefix + " A", prefix + " B " + body + "end of " + prefix + " B", prefix + " C " + body + "end of " + prefix + " C"}
}

func longForm(t *testing.T) []agent.FormQuestion {
	t.Helper()
	return askForm(t, fieldset("Which long option fits?", "radio", longOptions("Option")...))
}

func mixedLongForm(t *testing.T) []agent.FormQuestion {
	t.Helper()
	return askForm(t,
		fieldset("Pick the size", "radio", "Small sample", "Large sample"),
		fieldset("Pick the extras", "checkbox", longOptions("Extra")...),
		fieldset("Pick the speed", "radio", "Slow sample", "Fast sample"),
	)
}

// answers は質問ごとのチェックされた番号（1 始まり。昇順）。
func (s *ompForm) answers() [][]int {
	out := make([][]int, len(s.fields))
	for i, c := range s.checked {
		for j := range c {
			out[i] = append(out[i], j+1)
		}
		slices.Sort(out[i])
	}
	return out
}

func simFixture(t *testing.T, height int, form []agent.FormQuestion) (*fixture, pane.Ref, *ompForm) {
	t.Helper()
	f, ref := inlineFixture(t, form, "")
	s := newOmpForm(t, f, height, form)
	s.start()
	return f, ref, s
}

func pickAsk(t *testing.T, f *fixture, ref pane.Ref, n int, text string) (pane.PickResult, error) {
	t.Helper()
	return run(t, f.env.Clock, func() (pane.PickResult, error) { return f.op.PickAsk(context.Background(), ref, n, text) })
}

func pickAnswers(t *testing.T, f *fixture, ref pane.Ref, answers ...pane.PickAnswer) (pane.PickResult, error) {
	t.Helper()
	return run(t, f.env.Clock, func() (pane.PickResult, error) { return f.op.PickAnswers(context.Background(), ref, answers) })
}

// 終わりしか映らない長い選択肢でも、質問文と全選択肢・カーソルを返し、キーは送らない。
func TestScrolledAskCardReturnsEverything(t *testing.T) {
	for name, form := range map[string]func(*testing.T) []agent.FormQuestion{"1 問": longForm, "複数の質問": mixedLongForm} {
		t.Run(name, func(t *testing.T) {
			f, ref, s := simFixture(t, 6, form(t))
			if name == "複数の質問" {
				s.enter(1)
				s.draw()
			}
			c, err := f.reg.Card(context.Background(), ref)
			if err != nil || c == nil {
				t.Fatalf("card = %+v err = %v", c, err)
			}
			want := s.fields[s.active]
			if c.Question != want.Question || len(c.Options) != 3 || c.Options[2].Label != want.Options[2].Label || c.Cursor != 1 {
				t.Errorf("card = %+v", c)
			}
			if got := opStrings(f); len(got) != 0 {
				t.Errorf("ask_card がキーを送った: %v", got)
			}
		})
	}
}

// 番号でも文章でも、選んだとおりの答えが入る。
func TestScrolledPickAsk(t *testing.T) {
	for _, n := range []int{1, 2, 3} {
		f, ref, s := simFixture(t, 6, longForm(t))
		res, err := pickAsk(t, f, ref, n, "")
		if err != nil || !res.OK || res.Picked.N != n {
			t.Fatalf("n=%d res = %+v err = %v ops = %v", n, res, err, opStrings(f))
		}
		if !s.submitted || !slices.Equal(s.answers()[0], []int{n}) {
			t.Errorf("n=%d submitted = %v answers = %v", n, s.submitted, s.answers())
		}
	}
	f, ref, s := simFixture(t, 6, longForm(t))
	res, err := pickAsk(t, f, ref, 0, "free text answer")
	if err != nil || !res.OK || !s.submitted || s.other[0] != "free text answer" || len(s.answers()[0]) != 0 {
		t.Fatalf("res = %+v err = %v other = %q ops = %v", res, err, s.other, opStrings(f))
	}
}

// チェックが一度に映らない複数選択も、指定した番号だけ（と文章）にして、ほかの質問と合わせて確定する。
func TestScrolledPickAnswersMulti(t *testing.T) {
	f, ref, s := simFixture(t, 6, mixedLongForm(t))
	s.checked[1][1] = true // 最初から付いているチェックは外れる
	res, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{Ns: []int{1, 3}, Text: "and more"}, pane.PickAnswer{N: 1})
	if err != nil || !res.OK {
		t.Fatalf("res = %+v err = %v ops = %v", res, err, opStrings(f))
	}
	if want := [][]int{{2}, {1, 3}, {1}}; !s.submitted || !reflect.DeepEqual(s.answers(), want) || s.other[1] != "and more" {
		t.Errorf("submitted = %v answers = %v other = %q", s.submitted, s.answers(), s.other)
	}
}

// Submit の段（印が残った状態）からでも、not_asking にせず答え直せる。
func TestPickFromSubmitRow(t *testing.T) {
	t.Run("1 問", func(t *testing.T) {
		form := askForm(t, fieldset("Toppings?", "checkbox", "Cheese", "Basil"))
		f, ref, s := simFixture(t, 20, form)
		s.checked[0][0], s.active = true, 1
		s.draw()
		res, err := pickAsk(t, f, ref, 2, "")
		if err != nil || !res.OK || !slices.Equal(s.answers()[0], []int{2}) || !s.submitted {
			t.Fatalf("res = %+v err = %v answers = %v ops = %v", res, err, s.answers(), opStrings(f))
		}
	})
	t.Run("複数の質問の answers", func(t *testing.T) {
		f, ref, s := simFixture(t, 6, mixedLongForm(t))
		s.active = 3
		s.draw()
		res, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 1}, pane.PickAnswer{Ns: []int{2}}, pane.PickAnswer{N: 2})
		if want := [][]int{{1}, {2}, {2}}; err != nil || !res.OK || !reflect.DeepEqual(s.answers(), want) {
			t.Fatalf("res = %+v err = %v answers = %v ops = %v", res, err, s.answers(), opStrings(f))
		}
	})
	t.Run("複数の質問の n は決まらない", func(t *testing.T) {
		f, ref, s := simFixture(t, 20, mixedLongForm(t))
		s.active = 3
		s.draw()
		_, err := pickAsk(t, f, ref, 1, "")
		if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "at_submit" || len(opStrings(f)) != 0 {
			t.Fatalf("err = %v ops = %v", err, opStrings(f))
		}
	})
}

// 入力欄へフォーカスが移った画面では、Enter も Space も送らずに断る。
func TestScrolledPickRefusesWhenUnfocused(t *testing.T) {
	f, ref, s := simFixture(t, 6, longForm(t))
	s.unfocused = true
	s.draw()
	_, err := pickAsk(t, f, ref, 2, "")
	if e := apperr.As(err); e.Code != apperr.CursorMismatch {
		t.Fatalf("err = %v, want cursor_mismatch", err)
	}
	if got := strings.Join(opStrings(f), ";"); strings.Contains(got, "Enter") || strings.Contains(got, "Space") {
		t.Errorf("ops = %v", got)
	}
}

// 途中で断ったら、付けた印を元に戻し、最初の質問に戻す（Submit の段に残さない）。
func TestPickAnswersRestoresAfterRefusal(t *testing.T) {
	form := func(t *testing.T, first ...string) []agent.FormQuestion {
		return askForm(t,
			fieldset("Pick the size", "radio", first...),
			fieldset("Pick the extras", "checkbox", "Cheese", "Basil"),
			fieldset("Pick the speed", "radio", "Slow sample", "Fast sample"))
	}
	answers := []pane.PickAnswer{{N: 2}, {Ns: []int{1}}, {Text: "x"}}
	for _, tc := range []struct {
		name     string
		first    []string
		restored bool
		left     []int
		want     [][]int
	}{
		{name: "元の選択があれば全部戻る", first: []string{"*Small", "Large"}, restored: true, want: [][]int{{1}, nil, nil}},
		{name: "未選択だった単一選択は戻せないと伝える", first: []string{"Small", "Large"}, left: []int{1}, want: [][]int{{2}, nil, nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, ref, s := simFixture(t, 20, form(t, tc.first...))
			s.other[2] = "typed by hand" // 3 問目は custom_filled で断る
			_, err := pickAnswers(t, f, ref, answers...)
			e := apperr.As(err)
			if e.Code != apperr.CursorMismatch || e.Details["reason"] != "custom_filled" || e.Details["restored"] != tc.restored {
				t.Fatalf("err = %v details = %v ops = %v", err, e.Details, opStrings(f))
			}
			if left, _ := e.Details["left"].([]int); !slices.Equal(left, tc.left) {
				t.Errorf("left = %v, want %v", left, tc.left)
			}
			if s.submitted || s.active != 0 || !reflect.DeepEqual(s.answers(), tc.want) {
				t.Errorf("submitted = %v active = %d answers = %v", s.submitted, s.active, s.answers())
			}
		})
	}
}
