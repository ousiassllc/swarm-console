package askformtest

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	"github.com/ousiassllc/swarm-console/internal/agent/omp/transcript"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// Issue #242: omp v19.8 の html フォーム（`◉`/`○`・`☑`/`☐` と Submit）を、実画面（ask-form-*.txt）で読んで答える。

// inlineAdapter は omp のアダプタに、会話の記録から読んだ全問（agent.AskForm）を足したもの。束縛（agent.FormBinder）は本物に任せる。
type inlineAdapter struct {
	agent.Adapter
	form []agent.FormQuestion
}

func (a inlineAdapter) AskForm(int) ([]agent.FormQuestion, bool) { return a.form, true }

func (a inlineAdapter) BindForm(f []agent.FormQuestion) agent.Adapter {
	return a.Adapter.(agent.FormBinder).BindForm(f)
}

// askForm は ask の html を、実機と同じ読み方で全問にする。
func askForm(t *testing.T, fieldsets ...string) []agent.FormQuestion {
	t.Helper()
	args, err := json.Marshal(map[string]string{"html": "<form>" + strings.Join(fieldsets, "") + "</form>"})
	if err != nil {
		t.Fatal(err)
	}
	return transcript.Form(transcript.ParseAsk(args))
}

func fieldset(legend, kind string, labels ...string) string {
	var b strings.Builder
	b.WriteString("<fieldset><legend>" + legend + "</legend>")
	for _, l := range labels {
		checked := ""
		if rest, ok := strings.CutPrefix(l, "*"); ok {
			l, checked = rest, " checked"
		}
		b.WriteString(`<label><input type="` + kind + `" name="` + legend + `"` + checked + `> ` + l + `</label>`)
	}
	return b.String() + "</fieldset>"
}

func wtestForm(t *testing.T) []agent.FormQuestion {
	t.Helper()
	return askForm(t,
		fieldset("main の wtest 3 件", "radio", "*(a) この sweep で直す（…おすすめ）", "(b) 別 Issue にして、この sweep はフックの扱いを別途決める", "(c) 止めておく"),
		fieldset("#1287 のモーダル", "radio", "*(d2) ガラスの意匠はそのままで、文字の下だけ不透明にする（おすすめ）", "(d1) 不透明のままにする"),
	)
}

func inlineFixture(t *testing.T, form []agent.FormQuestion, screen string) (*fixture, pane.Ref) {
	t.Helper()
	f := newFixture(t)
	f.env.Adapters["omp"] = inlineAdapter{Adapter: agenttest.New(t, "omp"), form: form}
	return f, f.single(screen, []string{"omp"})
}

// script は、キー（1 つずつ）と貼り付けのたびに次の画面を出す。
func script(t *testing.T, f *fixture, files ...string) {
	t.Helper()
	i := 0
	f.env.Tmux.OnOp(func(o panetest.Op) {
		steps := max(len(o.Keys), 1)
		i = min(i+steps, len(files))
		f.env.Tmux.SetScreen("%0", screenOf(t, files[i-1]))
	})
}

func TestInlineAskCard(t *testing.T) {
	f, ref := inlineFixture(t, wtestForm(t), screenOf(t, "ask-form-1.txt"))
	c, err := f.reg.Card(context.Background(), ref)
	if err != nil || c == nil {
		t.Fatalf("card = %+v err = %v", c, err)
	}
	if c.Question != "main の wtest 3 件" || c.Cursor != 1 || !c.AllowsCustom || c.Current != 1 || len(c.Options) != 3 || !c.Options[0].Recommended || c.Options[1].Recommended {
		t.Errorf("card = %+v", c)
	}
	if len(c.Form) != 2 || c.Form[1].Question != "#1287 のモーダル" || len(c.Form[1].Options) != 2 || !c.Form[1].Options[0].Recommended {
		t.Fatalf("form = %+v", c.Form)
	}
	for i, q := range c.Form {
		if q.Answered == nil || !*q.Answered {
			t.Errorf("form[%d].Answered = %v, want true", i, q.Answered)
		}
	}
}

// 質問が 1 つの html フォームは、これまでの 1 問のカードと同じく questions・current を付けない。
func TestInlineAskCardSingleQuestion(t *testing.T) {
	f, ref := inlineFixture(t, askForm(t, fieldset("Which fruit do you like?", "radio", "*Apple", "Banana")), screenOf(t, "ask-form-single.txt"))
	c, err := f.reg.Card(context.Background(), ref)
	if err != nil || c == nil {
		t.Fatalf("card = %+v err = %v", c, err)
	}
	if c.Current != 0 || c.Form != nil || c.Cursor != 1 || len(c.Options) != 2 || !c.Options[0].Recommended {
		t.Errorf("card = %+v", c)
	}
}

// 1 問目を Down・Enter、2 問目が開いたら「その他」へ Down・Down して貼り付けて Enter、Submit の行で Enter を 1 回。
func TestInlinePickAnswersSubmits(t *testing.T) {
	f, ref := inlineFixture(t, wtestForm(t), screenOf(t, "ask-form-1.txt"))
	script(t, f, "ask-form-1-down.txt", "ask-form-2.txt", "ask-form-2.txt", "ask-form-2-other.txt", "ask-form-2-typed.txt", "ask-form-submit.txt", "idle-after-ask-v19.txt")
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{N: 2}, {Text: "別の案で進めてください"}})
	})
	if err != nil {
		t.Fatalf("err = %v ops=%v", err, opStrings(f))
	}
	if !res.OK || !res.CardClosed || len(res.Answers) != 2 || res.Answers[0].Picked.N != 2 || !res.Answers[1].Custom {
		t.Fatalf("res = %+v ops=%v", res, opStrings(f))
	}
	want := []string{"keys %0 Down", "keys %0 Enter", "keys %0 Down Down", `paste %0 "別の案で進めてください"`, "keys %0 Enter", "keys %0 Enter"}
	if got := opStrings(f); !slices.Equal(got, want) {
		t.Errorf("ops = %v, want %v", got, want)
	}
}

// 次の欄が文字の入力欄でも、「その他」に入れた文章をそこへ貼り直さない。
func TestInlinePickTextDoesNotPasteIntoNextField(t *testing.T) {
	f, ref := inlineFixture(t, askForm(t, fieldset("Deploy?", "radio", "*Yes", "No")), screenOf(t, "ask-form-mixed.txt"))
	script(t, f, "ask-form-mixed.txt", "ask-form-mixed-other.txt", "ask-form-mixed-typed.txt", "ask-form-mixed-text.txt")
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, 0, "later")
	})
	if err != nil {
		t.Fatalf("err = %v ops=%v", err, opStrings(f))
	}
	want := []string{"keys %0 Down Down", `paste %0 "later"`, "keys %0 Enter"}
	if got := opStrings(f); res.CardClosed || !slices.Equal(got, want) {
		t.Errorf("res = %+v ops = %v, want %v", res, got, want)
	}
}

// 安全に答えられない画面には、キーも貼り付けも送らない。
func TestInlineRefusals(t *testing.T) {
	deploy := []string{fieldset("Deploy?", "radio", "*Yes", "No")}
	toppings := []string{fieldset("Pick toppings", "checkbox", "*Cheese", "Ham", "Olives"), fieldset("Pick a size", "radio", "Small", "*Large")}
	many := []string{fieldset("Pick many", "checkbox", "*One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight")}
	same := func(s string) string { return s }
	unfocused := func(s string) string { return strings.Replace(s, "│ ❯ ☑", "│   ☑", 1) }
	for _, tc := range []struct {
		name      string
		fieldsets []string
		file      string
		edit      func(string) string
		answers   []pane.PickAnswer // nil なら PickAsk(n, text)
		n         int
		text      string
		reason    string
	}{
		{name: "入力欄にフォーカス", fieldsets: toppings, file: "ask-form-multi.txt", edit: unfocused, answers: []pane.PickAnswer{{Ns: []int{1}}, {N: 1}}, reason: "not_focused"},
		{name: "その他に文字がある", fieldsets: deploy, file: "ask-form-mixed-typed.txt", edit: same, text: "zzz", reason: "custom_filled"},
		{name: "文字の入力欄があるフォーム", fieldsets: deploy, file: "ask-form-mixed.txt", edit: same, answers: []pane.PickAnswer{{N: 2}}, reason: "unsupported_field"},
		{name: "隠れた複数選択", fieldsets: many, file: "ask-form-multi-clipped.txt", edit: same, n: 2, reason: "clipped"},
		{name: "記録と画面の選択肢が違う", fieldsets: []string{fieldset("Deploy?", "radio", "Never", "Yes", "No"), fieldset("Notes", "radio", "A", "B")}, file: "ask-form-mixed.txt", edit: same, answers: []pane.PickAnswer{{N: 2}, {N: 1}}, reason: "question_mismatch"},
		{name: "select があるフォーム", fieldsets: []string{deploy[0], "<fieldset><legend>Notes</legend><select name=n><option>a</option><option>b</option></select></fieldset>"}, file: "ask-form-mixed.txt", edit: same, answers: []pane.PickAnswer{{N: 2}, {N: 1}}, reason: "unsupported_field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, ref := inlineFixture(t, askForm(t, tc.fieldsets...), tc.edit(screenOf(t, tc.file)))
			_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
				if tc.answers != nil {
					return f.op.PickAnswers(context.Background(), ref, tc.answers)
				}
				return f.op.PickAsk(context.Background(), ref, tc.n, tc.text)
			})
			if e := apperr.As(err); e.Code != apperr.CursorMismatch || e.Details["reason"] != tc.reason {
				t.Fatalf("err = %v, want cursor_mismatch %s", err, tc.reason)
			}
			if got := opStrings(f); len(got) != 0 {
				t.Errorf("キーを送った: %v", got)
			}
		})
	}
}

// toppingsScreen は ask-form-multi.txt の 1 問目の選択肢の行を、カーソル・チェック・「その他」の文字に合わせて書き換える。
func toppingsScreen(t *testing.T, cursor int, checked [3]bool, typed string) string {
	t.Helper()
	lines := strings.Split(screenOf(t, "ask-form-multi.txt"), "\n")
	labels := []string{"Cheese", "Ham", "Olives", "Other: type your own"}
	for i, l := range lines {
		for row, label := range labels {
			if !strings.HasSuffix(l, "│") || !strings.Contains(l, " "+label) || strings.Contains(l, "   "+label+"   ") {
				continue
			}
			mark, box, text := " ", "☐", label
			if row+1 == cursor {
				mark = "❯"
			}
			if row < 3 && checked[row] || row == 3 && typed != "" {
				box = "☑"
			}
			if row == 3 && typed != "" {
				text = "Other: " + typed
			}
			lines[i] = "│ " + mark + " " + box + " " + text + " │"
		}
	}
	return strings.Join(lines, "\n")
}

// 複数選択に n か「その他」の文章だけを渡すと、最初から付いているチェックを外し、指定した答えだけにする。
func TestInlineMultiUnchecksPreselected(t *testing.T) {
	for _, tc := range []struct {
		name    string
		n       int
		text    string
		checked [3]bool
	}{
		{name: "n", n: 2, checked: [3]bool{false, true, false}},
		{name: "text", text: "具はおまかせ"},
	} {
		t.Run(tc.name, func(t *testing.T) { inlineMultiPick(t, tc.n, tc.text, tc.checked) })
	}
}

// inlineMultiPick は Cheese が最初からチェック済みの複数選択に n か text で答え、確定時のチェックが want になるのを確かめる。
func inlineMultiPick(t *testing.T, n int, text string, want [3]bool) {
	t.Helper()
	cursor, checked, typed, enters := 1, [3]bool{true, false, false}, "", 0
	f, ref := inlineFixture(t, askForm(t, fieldset("Pick toppings", "checkbox", "*Cheese", "Ham", "Olives"), fieldset("Pick a size", "radio", "Small", "*Large")),
		toppingsScreen(t, cursor, checked, typed))
	f.env.Tmux.OnOp(func(o panetest.Op) {
		if o.Kind == "paste" {
			typed = o.Text
		}
		for _, k := range o.Keys {
			switch {
			case k == "Down":
				cursor = min(cursor+1, 4)
			case k == "Up":
				cursor = max(cursor-1, 1)
			case k == "Space" && cursor <= 3:
				checked[cursor-1] = !checked[cursor-1]
			case k == "Enter":
				enters++
			}
		}
		if enters == 0 {
			f.env.Tmux.SetScreen("%0", toppingsScreen(t, cursor, checked, typed))
			return
		}
		f.env.Tmux.SetScreen("%0", screenOf(t, "idle-after-ask-v19.txt"))
	})
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, n, text)
	})
	if err != nil {
		t.Fatalf("err = %v ops=%v", err, opStrings(f))
	}
	if !res.OK || checked != want || typed != text {
		t.Errorf("res = %+v checked = %v typed = %q ops=%v", res, checked, typed, opStrings(f))
	}
}

// 複数選択の n は、カーソルを動かした先で選択肢が隠れてチェックが確かめられなくなったら、Enter を送らずに止める。
func TestInlineMultiStopsWhenOptionsScrollAway(t *testing.T) {
	f, ref := inlineFixture(t, askForm(t, fieldset("Pick toppings", "checkbox", "*Cheese", "Ham", "Olives"), fieldset("Pick a size", "radio", "Small", "*Large")),
		toppingsScreen(t, 1, [3]bool{}, ""))
	// Down のあとは、上の選択肢がスクロールで隠れた画面になる。
	scrolled := []string{"╭─ Ask · 2 of 2 answered ───╮", "│ ❯ ☐ Ham              █ │", "│   ☐ Olives           █ │", "│   ☐ Other: type your own │ │", "╰───────────────╯"}
	lines := strings.Split(toppingsScreen(t, 2, [3]bool{}, ""), "\n")
	top := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "╭─ Ask") })
	bottom := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "╰──") })
	clipped := strings.Join(slices.Concat(lines[:top], scrolled, lines[bottom+1:]), "\n")
	f.env.Tmux.OnOp(func(panetest.Op) { f.env.Tmux.SetScreen("%0", clipped) })
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAsk(context.Background(), ref, 2, "")
	})
	if apperr.As(err).Code != apperr.CursorMismatch {
		t.Fatalf("err = %v, want cursor_mismatch", err)
	}
	if got := opStrings(f); slices.Contains(got, "keys %0 Enter") || slices.Contains(got, "keys %0 Space") {
		t.Errorf("ops = %v", got)
	}
}
