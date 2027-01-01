package screentest_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
)

// Issue #242: omp v19.8 の html フォーム（`◉`/`○`・`☑`/`☐`・閉じた質問の行・Submit）の実画面（ask-form-*.txt）。

const (
	fixNow   = "(a) この sweep で直す（…おすすめ）"
	fixIssue = "(b) 別 Issue にして、この sweep はフックの扱いを別途決める"
	fixStop  = "(c) 止めておく"
	glass    = "(d2) ガラスの意匠はそのままで、文字の下だけ不透明にする（おすすめ）"
	opaque   = "(d1) 不透明のままにする"
)

func options(recommended int, labels ...string) []agent.Option {
	out := make([]agent.Option, len(labels))
	for i, l := range labels {
		out[i] = agent.Option{N: i + 1, Label: l, Recommended: i+1 == recommended}
	}
	return out
}

func inlineRows() []agenttest.Row {
	card := func(question string, cursor int, opts []agent.Option) *agent.Card {
		return &agent.Card{Question: question, Cursor: cursor, Options: opts, AllowsCustom: true}
	}
	wtest := func(cursor int) *agent.Card {
		return card("main の wtest 3 件", cursor, options(1, fixNow, fixIssue, fixStop))
	}
	modal := func(cursor int) *agent.Card { return card("#1287 のモーダル", cursor, options(1, glass, opaque)) }
	deploy := func(cursor int) *agent.Card { return card("Deploy?", cursor, options(0, "Yes", "No")) }
	asking := func(file string, c *agent.Card) agenttest.Row {
		return agenttest.Row{File: file, State: agent.StateAsking, Activity: "Asking", Card: c}
	}
	return []agenttest.Row{
		asking("ask-form-1.txt", wtest(1)),
		asking("ask-form-1-down.txt", wtest(2)),
		asking("ask-form-2.txt", modal(1)),
		asking("ask-form-2-other.txt", modal(3)),
		asking("ask-form-2-typed.txt", modal(3)),
		asking("ask-form-single.txt", card("Which fruit do you like?", 1, options(0, "Apple", "Banana"))),
		asking("ask-form-multi.txt", card("Pick toppings", 1, options(0, "Cheese", "Ham", "Olives"))),
		asking("ask-form-mixed.txt", deploy(1)),
		asking("ask-form-mixed-other.txt", deploy(3)),
		asking("ask-form-mixed-typed.txt", deploy(3)),
		// Submit の行・文字の入力欄が開いている画面は、選ぶ対象がないのでカードは読めない。
		asking("ask-form-submit.txt", nil),
		asking("ask-form-mixed-text.txt", nil),
		// スクロールで選択肢が隠れた画面は、会話の記録と突き合わせないと番号が決まらないので読まない。
		asking("ask-form-clipped.txt", nil),
		asking("ask-form-multi-clipped.txt", nil),
		// Issue #246: 本文が長いカード。開いている欄の選択肢が全部映っていれば記録なしで読める。
		asking("ask-form-tall.txt", nil),
		asking("ask-form-tall-down2.txt", nil),
		asking("ask-form-tall-draft.txt", nil),
		asking("ask-form-tall-huge.txt", nil),
		asking("ask-form-tall-offscreen.txt", nil),
		asking("ask-form-tall-multi-offscreen.txt", nil),
		asking("ask-form-tall-multi-1.txt", card("Pick the sample size", 1, options(0, "Small sample", "Large sample"))),
		asking("ask-form-tall-multi-1-down.txt", card("Pick the sample size", 2, options(0, "Small sample", "Large sample"))),
		asking("ask-form-tall-multi-2.txt", card("Pick the sample color", 1, options(0, "Red sample", "Blue sample", "Green sample"))),
		asking("ask-form-tall-multi-2-down2.txt", card("Pick the sample color", 3, options(0, "Red sample", "Blue sample", "Green sample"))),
		asking("ask-form-tall-multi-3.txt", card("Pick the sample speed", 1, options(0, "Slow sample", "Fast sample"))),
		asking("ask-form-tall-multi-submit.txt", nil),
	}
}

func TestInlineCardDetails(t *testing.T) {
	a := agenttest.New(t, "omp")
	for _, tc := range []struct {
		file    string
		checked []bool
		want    agent.InlineCard
	}{
		{"ask-form-1.txt", nil, agent.InlineCard{Selected: []int{1}, Fields: 2, Folded: []agent.FoldedQuestion{{Text: "#1287 のモーダル", Answered: true}}}},
		{"ask-form-2-typed.txt", nil, agent.InlineCard{CustomFilled: true, CustomChosen: true, Fields: 2, Folded: []agent.FoldedQuestion{{Text: "main の wtest 3 件", Answered: true}}}},
		{"ask-form-2-other.txt", nil, agent.InlineCard{Selected: []int{1}, Fields: 2, Folded: []agent.FoldedQuestion{{Text: "main の wtest 3 件", Answered: true}}}},
		{"ask-form-multi.txt", []bool{true, false, false}, agent.InlineCard{Multi: true, Selected: []int{1}, Fields: 2, Folded: []agent.FoldedQuestion{{Text: "Pick a size", Answered: true}}}},
		{"ask-form-single.txt", nil, agent.InlineCard{Selected: []int{1}, Fields: 1}},
	} {
		c, ok := a.ParseCard(agenttest.Load(t, "omp", tc.file))
		if !ok || c.Inline == nil {
			t.Fatalf("%s: カードを読めません: %+v", tc.file, c)
		}
		if !reflect.DeepEqual(*c.Inline, tc.want) || !reflect.DeepEqual(c.Checked, tc.checked) {
			t.Errorf("%s: Inline = %+v Checked = %v, want %+v %v", tc.file, *c.Inline, c.Checked, tc.want, tc.checked)
		}
	}
}

func TestInlineSubmitFocused(t *testing.T) {
	sub, ok := agenttest.New(t, "omp").(agent.Submitter)
	if !ok {
		t.Fatal("omp のアダプタが agent.Submitter を実装していません")
	}
	for file, want := range map[string]bool{
		"ask-form-submit.txt": true, "ask-form-1.txt": false, "ask-form-mixed-text.txt": false, "ask-form-clipped.txt": false,
	} {
		if got := sub.SubmitFocused(agenttest.Load(t, "omp", file)); got != want {
			t.Errorf("%s: SubmitFocused = %v, want %v", file, got, want)
		}
	}
}

func bind(t *testing.T, form []agent.FormQuestion) agent.Adapter {
	t.Helper()
	b, ok := agenttest.New(t, "omp").(agent.FormBinder)
	if !ok {
		t.Fatal("omp のアダプタが agent.FormBinder を実装していません")
	}
	return b.BindForm(form)
}

func question(q string, multi bool, labels ...string) agent.FormQuestion {
	return agent.FormQuestion{Question: q, Multi: multi, AllowsCustom: true, Options: options(0, labels...)}
}

// スクロールで上の選択肢が隠れた画面は、記録の選択肢と突き合わせて、カーソルの番号を全体の番号にする。
func TestBoundCardAlignsScrolledOptions(t *testing.T) {
	form := []agent.FormQuestion{
		question("Question one: pick the first thing", false, "Alpha option", "Beta option", "Gamma option", "Delta option"),
		question("Question two: pick the second thing", false, "Uno", "Dos", "Tres"),
	}
	c, ok := bind(t, form).ParseCard(agenttest.Load(t, "omp", "ask-form-clipped.txt"))
	if !ok || c.Cursor != 4 || c.Current != 1 || len(c.Options) != 4 || c.Question != form[0].Question || !c.AllowsCustom {
		t.Fatalf("card = %+v ok=%v", c, ok)
	}
}

// 複数選択は、隠れた選択肢のチェックが分からないので Checked を持たず、Space も返さない。
func TestBoundCardClippedMultiHasNoChecked(t *testing.T) {
	ad := bind(t, []agent.FormQuestion{question("Pick many", true, "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight")})
	s := agenttest.Load(t, "omp", "ask-form-multi-clipped.txt")
	c, ok := ad.ParseCard(s)
	if !ok || len(c.Options) != 8 || c.Cursor != 1 || c.Checked != nil {
		t.Fatalf("card = %+v ok=%v", c, ok)
	}
	tg, ok := ad.(agent.Toggler)
	if !ok || len(tg.ToggleKeys(s, 2)) != 0 {
		t.Errorf("ToggleKeys が Space を返しました（または Toggler でない）")
	}
}

// 記録の質問と結び付かない（選択肢が違う）画面は、画面の読み取りのまま。同じ選択肢の質問が複数あれば、質問文で決める。
func TestBoundCardMatching(t *testing.T) {
	s := agenttest.Load(t, "omp", "ask-form-mixed.txt")
	if c, ok := bind(t, []agent.FormQuestion{question("別の質問", false, "A", "B")}).ParseCard(s); !ok || c.Current != 0 || c.Question != "Deploy?" || len(c.Options) != 2 {
		t.Errorf("結び付かないカード = %+v ok=%v", c, ok)
	}
	same := []agent.FormQuestion{question("Rollback?", false, "Yes", "No"), question("Deploy?", false, "Yes", "No")}
	if c, ok := bind(t, same).ParseCard(s); !ok || c.Current != 2 {
		t.Errorf("同じ選択肢の質問 = %+v ok=%v, want current 2", c, ok)
	}
}

// 否定の書き方は、かっこ書きでもおすすめにしない。
func TestMarkedRecommended(t *testing.T) {
	for label, want := range map[string]bool{
		"直す（おすすめ）": true, "直す（…推奨）": true, "keep (Recommended)": true,
		"旧方式（非推奨）": false, "X (not recommended)": false, "止める（おすすめしない）": false, "推奨の話をする": false,
	} {
		if got := agent.MarkedRecommended(label); got != want {
			t.Errorf("MarkedRecommended(%q) = %v, want %v", label, got, want)
		}
	}
}

// 同じ選択肢の質問は、質問文が長いほうで決める。閉じた質問の行は突き合わせに使わない。
func TestBoundCardPrefersLongerQuestion(t *testing.T) {
	s := agenttest.Load(t, "omp", "ask-form-mixed.txt")
	form := []agent.FormQuestion{question("Deploy", false, "Yes", "No"), question("Deploy?", false, "Yes", "No")}
	if c, ok := bind(t, form).ParseCard(s); !ok || c.Current != 2 {
		t.Errorf("card = %+v ok=%v, want current 2", c, ok)
	}
}

// 次の質問も Submit も映らない画面は、途中から映る質問文の終わりで決める。終わりまで同じ質問だけなら決めない。
func TestBoundCardByQuestionTail(t *testing.T) {
	rows := []string{"must we keep it for the second sample", "release?", "❯ ○ Yes", "  ○ No", "  ○ Other: type your own"}
	lines := []string{"╭─ Ask · 0 of 3 answered " + strings.Repeat("─", 54) + "╮"}
	for i, r := range rows {
		bar := "│"
		if i == 0 {
			bar = "█"
		}
		lines = append(lines, "│ "+r+strings.Repeat(" ", 75-utf8.RuneCountInString(r))+bar+" │")
	}
	s := agent.Screen{Lines: append(lines, "╰"+strings.Repeat("─", 78)+"╯")}
	form := func(ends ...string) []agent.FormQuestion {
		var qs []agent.FormQuestion
		for _, e := range ends {
			qs = append(qs, question("A long introduction. And "+e, false, "Yes", "No"))
		}
		return qs
	}
	second := "must we keep it for the second sample release?"
	if c, ok := bind(t, form("must we keep it for the first sample release?", second, "drop it?")).ParseCard(s); !ok || c.Current != 2 {
		t.Errorf("card = %+v ok=%v, want current 2", c, ok)
	}
	if c, ok := bind(t, form("first, "+second, second, "drop it?")).ParseCard(s); ok && c.Current != 0 {
		t.Errorf("決まらないはずの質問を決めた: %+v", c)
	}
}

// 下や上の閉じた行が、開いている質問の文で始まる記録に無い欄（文字入力欄）の見出しでも、並びで決まる質問を断らない。
func TestBoundCardIgnoresUnrecordedFieldNamedAfterQuestion(t *testing.T) {
	form := []agent.FormQuestion{question("方針", false, "A", "B", "C")}
	for name, rows := range map[string][]string{
		"下の欄": {"    aaa", "❯ ◉ C", "  ○ Other: type your own", "", "○ 方針の補足", "  任意"},
		"上の欄": {"○ 方針の前提", "    aaa", "❯ ◉ C", "  ○ Other: type your own", "", "  Submit"},
	} {
		lines := []string{"╭─ Ask · 1 of 2 answered " + strings.Repeat("─", 54) + "╮"}
		for i, r := range rows {
			bar := "│"
			if i == 0 {
				bar = "█"
			}
			width := 0
			for _, c := range r {
				width++
				if c > 0x2000 && c != '❯' && c != '◉' && c != '○' {
					width++
				}
			}
			lines = append(lines, "│ "+r+strings.Repeat(" ", 75-width)+bar+" │")
		}
		s := agent.Screen{Lines: append(lines, "╰"+strings.Repeat("─", 78)+"╯")}
		if c, ok := bind(t, form).ParseCard(s); !ok || len(c.Options) != 3 {
			t.Errorf("%s: card = %+v ok=%v, want 3 options", name, c, ok)
		}
	}
}
