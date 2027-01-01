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
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// ask_pick が途中で断ったときに、元の答えに戻すこと・戻せなければ応答で分かることを確かめる（Issue #257 のレビュー）。

// drop は、key の nth 回目（1 始まり）を、送られても効かないようにする。
func (s *ompForm) drop(key string, nth int) {
	seen := 0
	s.f.env.Tmux.OnOp(func(o panetest.Op) {
		o.Keys = slices.DeleteFunc(slices.Clone(o.Keys), func(k string) bool {
			if k == key {
				seen++
			}
			return k == key && seen == nth
		})
		s.apply(o)
	})
}

// wantRefusal は err が cursor_mismatch の reason で、details の restored・left が合うか確かめる。
func wantRefusal(t *testing.T, f *fixture, err error, reason string, restored any, left []int) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil ops = %v", opStrings(f))
	}
	e := apperr.As(err)
	got, _ := e.Details["left"].([]int)
	if e.Code != apperr.CursorMismatch || e.Details["reason"] != reason || e.Details["restored"] != restored || !slices.Equal(got, left) {
		t.Errorf("err = %v details = %v, want reason %s restored %v left %v\nops = %v", err, e.Details, reason, restored, left, opStrings(f))
	}
}

func threeRadios(t *testing.T) []agent.FormQuestion {
	t.Helper()
	return askForm(t,
		fieldset("Pick the size", "radio", "*Small", "Large"),
		fieldset("Pick the color", "radio", "*Red", "Blue"),
		fieldset("Pick the speed", "radio", "Slow", "*Fast"))
}

// 画面の外にある「その他」に文字が残っていたら、つないだ答えにせず、貼り付けずに断る。
func TestScrolledTextRefusesFilledOther(t *testing.T) {
	for name, tc := range map[string]struct {
		submit bool
		many   bool
	}{"質問から": {}, "Submit の段から": {submit: true}, "answers の 2 問目": {many: true}} {
		t.Run(name, func(t *testing.T) {
			form, at := longForm(t), 0
			if tc.many {
				form, at = askForm(t, fieldset("Pick the size", "radio", "*Small", "Large"), fieldset("Which long option fits?", "radio", longOptions("Option")...)), 1
			}
			f, ref, s := simFixture(t, 6, form)
			s.other[at] = "OLD "
			if tc.submit {
				s.active = len(s.fields)
			}
			s.draw()
			if tc.many {
				_, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{Text: "NEW"})
				wantRefusal(t, f, err, "custom_filled", true, nil)
			} else {
				_, err := pickAsk(t, f, ref, 0, "NEW")
				wantRefusal(t, f, err, "custom_filled", nil, nil)
			}
			if s.other[at] != "OLD " || s.submitted {
				t.Errorf("other = %q submitted = %v ops = %v", s.other[at], s.submitted, opStrings(f))
			}
		})
	}
}

// 答えの Enter が効かず次の質問が開かなかったときも、開いている質問を確かめてから戻す（前の質問まで戻りすぎない）。
func TestRestoreAfterLostEnter(t *testing.T) {
	f, ref, s := simFixture(t, 20, askForm(t,
		fieldset("Pick the extras", "checkbox", "Cheese", "Basil"),
		fieldset("Pick the size", "radio", "*Small", "Large"),
		fieldset("Pick the speed", "radio", "Slow", "Fast")))
	s.drop("Enter", 2)
	_, err := pickAnswers(t, f, ref, pane.PickAnswer{Ns: []int{1}}, pane.PickAnswer{N: 2}, pane.PickAnswer{N: 1})
	wantRefusal(t, f, err, "form_ended", true, nil)
	if want := [][]int{nil, {1}, nil}; s.active != 0 || !reflect.DeepEqual(s.answers(), want) {
		t.Errorf("active = %d answers = %v, want %v", s.active, s.answers(), want)
	}
}

// 前の質問へ戻れなかったら、いま開いている別の質問には Space を送らず、残った質問を返す。
func TestRestoreStopsWhenQuestionDoesNotMove(t *testing.T) {
	f, ref, s := simFixture(t, 20, threeRadios(t))
	s.other[2] = "typed by hand"
	s.drop("BTab", 1)
	_, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{N: 2}, pane.PickAnswer{Text: "x"})
	wantRefusal(t, f, err, "custom_filled", false, []int{1, 2})
	if want := [][]int{{2}, {2}, {2}}; !reflect.DeepEqual(s.answers(), want) || f.env.Tmux.CountKeys("Space") != 0 {
		t.Errorf("answers = %v, want %v ops = %v", s.answers(), want, opStrings(f))
	}
}

// 会話の記録が無く、同じ文の質問が並ぶフォームは、どちらが開いているか決まらないので、印を触らずに残ったと返す。
func TestRestoreRefusesIndistinguishableQuestions(t *testing.T) {
	f, ref := inlineFixture(t, nil, "")
	s := newOmpForm(t, f, 20, askForm(t, fieldset("Pick one", "checkbox", "Cheese", "Basil"), fieldset("Pick one", "checkbox", "*Cheese", "Basil")))
	s.start()
	_, err := pickAnswers(t, f, ref, pane.PickAnswer{Ns: []int{1}}, pane.PickAnswer{Ns: []int{2}})
	wantRefusal(t, f, err, "form_ended", false, []int{1})
	if want := [][]int{{1}, {1}}; !reflect.DeepEqual(s.answers(), want) {
		t.Errorf("answers = %v, want %v ops = %v", s.answers(), want, opStrings(f))
	}
}

// Space が効かなかった・遅れて効いたときは、今の印を読んで、元と違うときだけ戻す。
func TestRestoreAfterLostOrLateSpace(t *testing.T) {
	for _, height := range []int{6, 30} {
		for _, late := range []bool{false, true} {
			f, ref, s := simFixture(t, height, askForm(t, fieldset("Pick the extras", "checkbox", longOptions("Extra")...)))
			s.drop("Space", 1)
			held := false
			flush := func() {
				if held {
					held = false
					s.key("Space")
				}
			}
			if late { // 最初の Space は、次のキーが届いたときにまとめて処理される
				f.env.Tmux.OnOp(func(o panetest.Op) {
					if !held && f.env.Tmux.CountKeys("Space") == 1 && slices.Equal(o.Keys, []string{"Space"}) {
						held = true
						return
					}
					flush()
					s.apply(o)
				})
			}
			_, err := pickAnswers(t, f, ref, pane.PickAnswer{Ns: []int{2}})
			flush()
			if late && err == nil { // 1 行目を読み直すキーで Space が届けば、付いたのを確かめて答えられる
				if height != 6 || !s.submitted || !reflect.DeepEqual(s.answers(), [][]int{{2}}) {
					t.Errorf("height=%d answers = %v ops = %v", height, s.answers(), opStrings(f))
				}
				continue
			}
			wantRefusal(t, f, err, "not_checked", true, nil)
			if len(s.answers()[0]) != 0 || s.submitted {
				t.Errorf("height=%d late=%v answers = %v ops = %v", height, late, s.answers(), opStrings(f))
			}
		}
	}
}

// 途中でフォームが閉じた・入力欄へフォーカスが移ったら、Shift+Tab を送らない（omp の通常の画面では別の設定のキー）。
func TestRestoreSendsNothingOutsideForm(t *testing.T) {
	for name, tc := range map[string]struct {
		lose   func(*ompForm)
		reason string
		left   []int
		closed any
	}{
		"閉じた":     {lose: func(s *ompForm) { s.submitted = true }, reason: "form_ended", closed: true},
		"入力欄へ移った": {lose: func(s *ompForm) { s.unfocused = true }, reason: "not_focused", left: []int{1}},
	} {
		t.Run(name, func(t *testing.T) {
			f, ref, s := simFixture(t, 20, threeRadios(t)[:2])
			f.env.Tmux.OnOp(func(o panetest.Op) {
				s.apply(o)
				if slices.Contains(o.Keys, "Enter") {
					tc.lose(s)
					s.draw()
				}
			})
			_, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{N: 2})
			wantRefusal(t, f, err, tc.reason, false, tc.left)
			if got := apperr.As(err).Details["form_closed"]; got != tc.closed {
				t.Errorf("form_closed = %v, want %v", got, tc.closed)
			}
			if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Down", "keys %0 Enter"}) {
				t.Errorf("ops = %v", got)
			}
		})
	}
}

// Submit の Enter が効かなければ、正常に次の質問が開いたときと区別できるエラーにし、印を戻して Submit の段に残さない。
func TestRestoreAfterLostSubmit(t *testing.T) {
	t.Run("answers", func(t *testing.T) {
		f, ref, s := simFixture(t, 20, askForm(t, fieldset("Pick the size", "radio", "*Small", "Large"), fieldset("Pick the color", "radio", "*Red", "Blue")))
		s.drop("Enter", 3)
		_, err := pickAnswers(t, f, ref, pane.PickAnswer{N: 2}, pane.PickAnswer{N: 2})
		wantRefusal(t, f, err, "not_submitted", true, nil)
		if want := [][]int{{1}, {1}}; s.submitted || s.active != 0 || !reflect.DeepEqual(s.answers(), want) {
			t.Errorf("active = %d answers = %v ops = %v", s.active, s.answers(), opStrings(f))
		}
	})
	t.Run("n", func(t *testing.T) {
		f, ref, s := simFixture(t, 20, threeRadios(t))
		s.enter(2)
		s.draw()
		s.drop("Enter", 2)
		_, err := pickAsk(t, f, ref, 1, "")
		wantRefusal(t, f, err, "not_submitted", true, nil)
		if s.active != 2 || !slices.Equal(s.answers()[2], []int{2}) {
			t.Errorf("active = %d answers = %v ops = %v", s.active, s.answers(), opStrings(f))
		}
	})
}

// Space のあと、チェックより先に別の行だけが描き直されても、チェックが映るまで待つ。
func TestScrolledCheckWaitsForMark(t *testing.T) {
	labels := []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf", "Hotel", "India", "Juliet"}
	f, ref, s := simFixture(t, 6, askForm(t, fieldset("Pick the extras", "checkbox", labels...)))
	screen := func() string {
		text, err := f.env.Tmux.Capture(context.Background(), "%0", 0)
		if err != nil {
			t.Error(err)
		}
		return text
	}
	stale, painted := 0, ""
	f.env.Tmux.OnCapture(func() {
		if stale--; stale == 0 {
			f.env.Tmux.SetScreen("%0", painted)
		}
	})
	f.env.Tmux.OnOp(func(o panetest.Op) {
		before := screen()
		s.apply(o)
		if slices.Contains(o.Keys, "Space") {
			painted = screen()
			f.env.Tmux.SetScreen("%0", strings.TrimRight(before, "\n ")+" *\n")
			stale = 5
		}
	})
	res, err := pickAnswers(t, f, ref, pane.PickAnswer{Ns: []int{2}})
	if err != nil || !res.OK || !reflect.DeepEqual(s.answers(), [][]int{{2}}) {
		t.Errorf("res = %+v err = %v answers = %v ops = %v", res, err, s.answers(), opStrings(f))
	}
}

// 同じ文の質問が続いても、次の質問が開いたのを Submit の Enter が効かなかったのと取り違えず、入った答えを取り消さない。
func TestPickAskKeepsAnswerWhenNextQuestionHasSameText(t *testing.T) {
	form := askForm(t, fieldset("Pick one", "radio", "*Small", "Large"), fieldset("Pick one", "radio", "*Red", "Blue"))
	for name, record := range map[string][]agent.FormQuestion{"記録あり": form, "記録なし": nil} {
		t.Run(name, func(t *testing.T) {
			f, ref := inlineFixture(t, record, "")
			s := newOmpForm(t, f, 20, form)
			s.start()
			res, err := pickAsk(t, f, ref, 2, "")
			if err != nil || res.OK || res.CardClosed {
				t.Errorf("res = %+v err = %v ops = %v", res, err, opStrings(f))
			}
			if want := [][]int{{2}, {1}}; s.active != 1 || !reflect.DeepEqual(s.answers(), want) {
				t.Errorf("active = %d answers = %v, want %v ops = %v", s.active, s.answers(), want, opStrings(f))
			}
		})
	}
}
