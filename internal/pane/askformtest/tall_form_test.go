package askformtest

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// Issue #246: 本文が長く、選択肢の続きや Submit がスクロールで隠れる html フォーム（ask-form-tall*.txt は匿名のダミー文面の実画面）。

// tallForm は ask-form-tall・tall-offscreen・tall-down2・tall-draft の 1 問のフォーム。
func tallForm(t *testing.T) []agent.FormQuestion {
	t.Helper()
	labels := make([]string, 6)
	for i := range labels {
		labels[i] = "Dummy choice " + string(rune('1'+i)) + " keeps a placeholder note long enough to wrap onto a second row of the narrow sample card"
	}
	return askForm(t, fieldset("Which wrapped placeholder choice fits?", "radio", labels...))
}

// hugeForm は ask-form-tall-huge.txt の 1 問のフォーム（1 つの選択肢がカードより長い）。
func hugeForm(t *testing.T) []agent.FormQuestion {
	t.Helper()
	body := strings.Repeat("rearranges the placeholder blocks so that every dummy panel stays readable in narrow views ", 16)
	return askForm(t, fieldset("Which long placeholder option fits?", "radio", "Option A "+body+"end of A", "Option B "+body+"end of B", "Option C "+body+"end of C"))
}

// tallMultiForm は ask-form-tall-multi-*.txt の 3 問のフォーム。
func tallMultiForm(t *testing.T) []agent.FormQuestion {
	t.Helper()
	return askForm(t,
		fieldset("Pick the sample size", "radio", "Small sample", "Large sample"),
		fieldset("Pick the sample color", "radio", "Red sample", "Blue sample", "Green sample"),
		fieldset("Pick the sample speed", "radio", "Slow sample", "Fast sample"),
	)
}

// keyScreens は、送られたキーの並び（keys の 1 回分を空白でつないだもの）が want[i] のとき screens[i] を出す。順番が違えば画面を変えない。
func keyScreens(t *testing.T, f *fixture, want, screens []string) {
	t.Helper()
	i := 0
	f.env.Tmux.OnOp(func(o panetest.Op) {
		if i < len(want) && strings.Join(o.Keys, " ") == want[i] {
			f.env.Tmux.SetScreen("%0", screenOf(t, screens[i]))
			i++
		}
	})
}

func TestTallAskCard(t *testing.T) {
	for _, tc := range []struct {
		file      string
		form      func(*testing.T) []agent.FormQuestion
		offscreen bool
		question  string
		options   int
		cursor    int
	}{
		{file: "ask-form-tall.txt", form: tallForm, question: "Which wrapped placeholder choice fits?", options: 6, cursor: 1},
		{file: "ask-form-tall-down2.txt", form: tallForm, question: "Which wrapped placeholder choice fits?", options: 6, cursor: 3},
		// 下書きがあると、カードの下に注意の行が付き、カーソルは入力欄にある。
		{file: "ask-form-tall-draft.txt", form: tallForm, question: "Which wrapped placeholder choice fits?", options: 6, cursor: 0},
		{file: "ask-form-tall-offscreen.txt", form: tallForm, offscreen: true, question: "Which wrapped placeholder choice fits?", options: 6},
		// 1 つの選択肢がカードより長い画面は、映っている終わりの文でカーソルを決める。
		{file: "ask-form-tall-huge.txt", form: hugeForm, question: "Which long placeholder option fits?", options: 3, cursor: 1},
		// 複数の質問は、どれが開いているか画面から分からないので、質問と選択肢は付けない。
		{file: "ask-form-tall-multi-offscreen.txt", form: tallMultiForm, offscreen: true},
	} {
		t.Run(tc.file, func(t *testing.T) {
			f, ref := inlineFixture(t, tc.form(t), screenOf(t, tc.file))
			c, err := f.reg.Card(context.Background(), ref)
			if err != nil || c == nil {
				t.Fatalf("card = %+v err = %v", c, err)
			}
			if c.Question != tc.question || len(c.Options) != tc.options || c.Cursor != tc.cursor || c.Inline.Offscreen != tc.offscreen {
				t.Errorf("question = %q options = %d cursor = %d offscreen = %v", c.Question, len(c.Options), c.Cursor, c.Inline.Offscreen)
			}
			for i, o := range c.Options {
				if o.N != i+1 || strings.ContainsAny(o.Label, "│█") {
					t.Errorf("options[%d] = %+v", i, o)
				}
			}
			if tc.file == "ask-form-tall-multi-offscreen.txt" && (len(c.Form) != 3 || c.Current != 0) {
				t.Errorf("form = %+v current = %d", c.Form, c.Current)
			}
			if got := opStrings(f); len(got) != 0 {
				t.Errorf("ask_card がキーを送った: %v", got)
			}
		})
	}
}

// 選択肢が画面の外にあるとき、Home で表示を戻してから、隠れている番号へ動かして確定する。
func TestTallPickAskRestoresView(t *testing.T) {
	f, ref := inlineFixture(t, tallForm(t), screenOf(t, "ask-form-tall-offscreen.txt"))
	keyScreens(t, f, []string{"Home", "Down Down", "Enter"}, []string{"ask-form-tall.txt", "ask-form-tall-down2.txt", "idle-after-ask-v19.txt"})
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, 3, "")
	})
	if err != nil {
		t.Fatalf("err = %v ops=%v", err, opStrings(f))
	}
	want := []string{"keys %0 Home", "keys %0 Down Down", "keys %0 Enter"}
	if got := opStrings(f); !res.OK || res.Picked.N != 3 || !slices.Equal(got, want) {
		t.Errorf("res = %+v ops = %v, want %v", res, got, want)
	}
}

// 複数の質問で表示が本文だけでも、answers は表示を戻して 1 問目から確かめながら Submit まで進める。
func TestTallPickAnswersRestoresView(t *testing.T) {
	f, ref := inlineFixture(t, tallMultiForm(t), screenOf(t, "ask-form-tall-multi-offscreen.txt"))
	keys := []string{"Home", "Down", "Enter", "Down Down", "Enter", "Enter", "Enter"}
	keyScreens(t, f, keys, []string{
		"ask-form-tall-multi-1.txt", "ask-form-tall-multi-1-down.txt", "ask-form-tall-multi-2.txt", "ask-form-tall-multi-2-down2.txt",
		"ask-form-tall-multi-3.txt", "ask-form-tall-multi-submit.txt", "idle-after-ask-v19.txt",
	})
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{N: 2}, {N: 3}, {N: 1}})
	})
	if err != nil {
		t.Fatalf("err = %v ops=%v", err, opStrings(f))
	}
	want := make([]string, len(keys))
	for i, k := range keys {
		want[i] = "keys %0 " + k
	}
	if got := opStrings(f); !res.OK || len(res.Answers) != 3 || !slices.Equal(got, want) {
		t.Errorf("res = %+v ops = %v, want %v", res, got, want)
	}
}

// 安全に送れないときは、理由を返し、Home のほかには何も（選ぶ Enter は）送らない。
func TestTallPickRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		form   func(*testing.T) []agent.FormQuestion
		file   string
		reason string
	}{
		{name: "下書きがあってカーソルが入力欄", form: tallForm, file: "ask-form-tall-draft.txt", reason: "not_focused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, ref := inlineFixture(t, tc.form(t), screenOf(t, tc.file))
			_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
				return f.op.PickAsk(context.Background(), ref, 2, "")
			})
			if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != tc.reason {
				t.Fatalf("err = %v, want cursor_mismatch %s", err, tc.reason)
			}
			if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Home"}) {
				t.Errorf("ops = %v", got)
			}
		})
	}
}

// 複数の質問で ask_card がどの質問か返せなかった画面には、n で答えない。表示は戻すので、次の ask_card は読める。
func TestTallPickAskUnidentifiedQuestion(t *testing.T) {
	f, ref := inlineFixture(t, tallMultiForm(t), screenOf(t, "ask-form-tall-multi-offscreen.txt"))
	keyScreens(t, f, []string{"Home"}, []string{"ask-form-tall-multi-1.txt"})
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, 2, "")
	})
	if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "offscreen" {
		t.Fatalf("err = %v, want cursor_mismatch offscreen", err)
	}
	if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Home"}) {
		t.Errorf("ops = %v", got)
	}
	c, err := f.reg.Card(context.Background(), ref)
	if err != nil || c == nil || c.Current != 1 || c.Question != "Pick the sample size" {
		t.Errorf("card = %+v err = %v", c, err)
	}
}

// キーを送った先で選択肢が画面の外に出たら、古いカーソルから同じキーを重ねない。
func TestTallPickStopsWhenCursorScrollsAway(t *testing.T) {
	f, ref := inlineFixture(t, tallForm(t), screenOf(t, "ask-form-tall.txt"))
	keyScreens(t, f, []string{"Down Down"}, []string{"ask-form-tall-offscreen.txt"})
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, 3, "")
	})
	if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "offscreen" {
		t.Fatalf("err = %v, want cursor_mismatch offscreen", err)
	}
	if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Down Down"}) {
		t.Errorf("ops = %v", got)
	}
}

// answers の途中で次の質問の選択肢が画面の外に出たら、form_ended ではなく offscreen で止める。
// 付けた単一選択はもともと未選択で戻せないので、そのことを返し、前の質問へ戻る。
func TestTallPickAnswersStopsAtOffscreenQuestion(t *testing.T) {
	f, ref := inlineFixture(t, tallMultiForm(t), screenOf(t, "ask-form-tall-multi-1.txt"))
	keyScreens(t, f, []string{"Enter"}, []string{"ask-form-tall-multi-offscreen.txt"})
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{N: 1}, {N: 1}, {N: 1}})
	})
	if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != "offscreen" || e.Details["question"] != 2 {
		t.Fatalf("err = %v details = %v, want cursor_mismatch offscreen question 2", err, apperr.As(err).Details)
	}
	if e := apperr.As(err); e.Details["restored"] != false {
		t.Errorf("details = %v, want restored false", e.Details)
	}
	if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Enter", "keys %0 BTab"}) {
		t.Errorf("ops = %v", got)
	}
}

// 本文の字下げした `○` の行は選択肢ではない。記録があれば offscreen にし、無ければ Home で戻した画面と選択肢が違うので答えない。
func TestTallBodyMarksAreNotAnswered(t *testing.T) {
	screen := strings.Replace(screenOf(t, "ask-form-tall-offscreen.txt"), "Background note 3:", "  ○ Body mark:", 1)
	t.Run("記録あり", func(t *testing.T) {
		f, ref := inlineFixture(t, tallForm(t), screen)
		c, err := f.reg.Card(context.Background(), ref)
		if err != nil || c == nil || !c.Inline.Offscreen || len(c.Options) != 6 {
			t.Fatalf("card = %+v err = %v, want offscreen with 6 options", c, err)
		}
	})
	t.Run("記録なし", func(t *testing.T) {
		f, ref := inlineFixture(t, nil, screen)
		keyScreens(t, f, []string{"Home"}, []string{"ask-form-tall.txt"})
		_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
			return f.op.PickAsk(context.Background(), ref, 1, "")
		})
		if e := apperr.As(err); e == nil || e.Code != apperr.CursorMismatch || e.Details["reason"] != "offscreen" {
			t.Errorf("err = %v, want cursor_mismatch offscreen", err)
		}
		if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Home"}) {
			t.Errorf("ops = %v", got)
		}
	})
}

// 画面外のカードで記録の選択肢を返したあと、戻した画面の選択肢が記録と違えば（番号がずれうる）、答えない。
func TestTallPickRejectsChoicesThatDifferFromRecord(t *testing.T) {
	f, ref := inlineFixture(t, tallForm(t), screenOf(t, "ask-form-tall-offscreen.txt"))
	keyScreens(t, f, []string{"Home"}, []string{"ask-form-tall-multi-1.txt"}) // 記録に無い選択肢の画面
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, 1, "")
	})
	if e := apperr.As(err); e == nil || e.Code != apperr.CursorMismatch || e.Details["reason"] != "offscreen" {
		t.Errorf("err = %v, want cursor_mismatch offscreen", err)
	}
	if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Home"}) {
		t.Errorf("ops = %v", got)
	}
}
