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

// otherScreen は multiScreen の画面で、「その他」の行に text を入れた表示（`Other: <文>`・選択済みの印）にする。
func otherScreen(t *testing.T, cursor int, checked [3]bool, text string) string {
	t.Helper()
	lines := strings.Split(multiScreen(t, cursor, checked), "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, "│") || !strings.Contains(l, " Other: type your own") {
			continue
		}
		mark := " "
		if cursor == 4 {
			mark = "\uf054"
		}
		body := "│ " + mark + " \uf14a Other: " + text
		lines[i] = body + strings.Repeat(" ", max(len([]rune(l))-len([]rune(body))-1, 0)) + "│"
	}
	return strings.Join(lines, "\n")
}

// multiOther は 1 問だけの複数選択カード（トッピング）を出す rig。Space でチェックを付け外しし、「その他」の行（4 番）に貼り付けて Enter で Submit の行へ、もう 1 回の Enter で確定する。
type multiOther struct {
	cursor  int
	checked [3]bool
	typed   string
	phase   string
	enters  int
}

func (m *multiOther) onOp(t *testing.T, f *fixture) func(panetest.Op) {
	return func(o panetest.Op) {
		if o.Kind == "paste" && m.phase == "ask" && m.cursor == 4 {
			m.typed = o.Text
		}
		for _, k := range o.Keys {
			switch {
			case k == "Down" && m.phase == "ask":
				m.cursor = min(m.cursor+1, 4)
			case k == "Up" && m.phase == "ask":
				m.cursor = max(m.cursor-1, 1)
			case k == "Space" && m.phase == "ask" && m.cursor <= 3:
				m.checked[m.cursor-1] = !m.checked[m.cursor-1]
			case k == "Enter" && m.phase == "ask" && (m.cursor <= 3 || m.typed != ""):
				m.phase, m.enters = "submit", m.enters+1
			case k == "Enter" && m.phase == "submit":
				m.phase, m.enters = "done", m.enters+1
			}
		}
		switch m.phase {
		case "submit":
			f.env.Tmux.SetScreen("%0", screenOf(t, "ask-v19-multi-submit.txt"))
		case "done":
			f.env.Tmux.SetScreen("%0", screenOf(t, "idle-after-ask-v19.txt"))
		default:
			if m.typed != "" {
				f.env.Tmux.SetScreen("%0", otherScreen(t, m.cursor, m.checked, m.typed))
			} else {
				f.env.Tmux.SetScreen("%0", multiScreen(t, m.cursor, m.checked))
			}
		}
	}
}

// Issue #237: 複数選択の質問に、チェックする番号（ns）と「その他」の文章（text）を 1 問の答えとして一緒に渡せる。
// チェックを付けたあと「その他」の行へカーソルを動かして文章を貼り付け、Enter・Submit の Enter を送る。結果は picks と custom の両方。
func TestPickAnswersChecksAndCustomTextTogether(t *testing.T) {
	f := newFixture(t)
	f.env.Adapters["omp"] = agenttest.New(t, "omp")
	m := &multiOther{cursor: 1, phase: "ask"}
	ref := f.single(multiScreen(t, 1, [3]bool{}), []string{"omp"})
	f.env.Tmux.OnOp(m.onOp(t, f))
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{Ns: []int{3, 1}, Text: "自由な答え"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.CardClosed || m.checked != [3]bool{true, false, true} || m.typed != "自由な答え" || m.enters != 2 {
		t.Fatalf("res = %+v, checked = %v, typed = %q, Enter = %d 回", res, m.checked, m.typed, m.enters)
	}
	if len(res.Answers) != 1 || !res.Answers[0].Custom || len(res.Answers[0].Picks) != 2 || res.Answers[0].Picks[0].Label != "Cheese" || res.Answers[0].Picks[1].Label != "Olives" {
		t.Errorf("Answers = %+v", res.Answers)
	}
	want := []string{"keys %0 Space", "keys %0 Down Down", "keys %0 Space", "keys %0 Down", `paste %0 "自由な答え"`, "keys %0 Enter", "keys %0 Enter"}
	if got := opStrings(f); !slices.Equal(got, want) {
		t.Fatalf("ops = %v, want %v", got, want)
	}
}

// ns が 1 つでも、text と一緒なら picked と custom の両方で返る。
func TestPickAnswersOneCheckAndCustomTextTogether(t *testing.T) {
	f := newFixture(t)
	f.env.Adapters["omp"] = agenttest.New(t, "omp")
	m := &multiOther{cursor: 1, phase: "ask"}
	ref := f.single(multiScreen(t, 1, [3]bool{}), []string{"omp"})
	f.env.Tmux.OnOp(m.onOp(t, f))
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{Ns: []int{2}, Text: "メモ"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || len(res.Answers) != 1 || res.Answers[0].Picked == nil || res.Answers[0].Picked.N != 2 || !res.Answers[0].Custom || res.Answers[0].Picks != nil {
		t.Fatalf("res = %+v", res)
	}
}

// 「その他」の無い質問に ns と text を一緒に渡すと、チェックのキーも送らずに custom_not_allowed。n と text・n と ns の組み合わせは invalid_args。
func TestPickAnswersChecksAndCustomTextRefusedBeforeAnyKey(t *testing.T) {
	noCustom := []agent.FormQuestion{{Question: "Pick toppings", Multi: true, Options: []agent.Option{opt(1, "Cheese"), opt(2, "Ham"), opt(3, "Olives")}}}
	for _, tc := range []struct {
		name   string
		form   []agent.FormQuestion
		answer pane.PickAnswer
		code   apperr.Code
	}{
		{"その他が無い質問", noCustom, pane.PickAnswer{Ns: []int{1}, Text: "x"}, apperr.CustomNotAllowed},
		{"単一選択の質問", []agent.FormQuestion{{Question: "Pick", AllowsCustom: true, Options: []agent.Option{opt(1, "A"), opt(2, "B")}}}, pane.PickAnswer{Ns: []int{1}, Text: "x"}, apperr.InvalidArgs},
		{"範囲外", toppingsAndSize[:1], pane.PickAnswer{Ns: []int{1, 4}, Text: "x"}, apperr.OptionOutOfRange},
		{"n と text", toppingsAndSize[:1], pane.PickAnswer{N: 1, Text: "x"}, apperr.InvalidArgs},
		{"n と ns と text", toppingsAndSize[:1], pane.PickAnswer{N: 1, Ns: []int{2}, Text: "x"}, apperr.InvalidArgs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.env.Adapters["omp"] = formAdapter{Adapter: agenttest.New(t, "omp"), form: tc.form}
			ref := f.single(multiScreen(t, 1, [3]bool{}), []string{"omp"})
			_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
				return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{tc.answer})
			})
			if e := apperr.As(err); e.Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if got := opStrings(f); len(got) != 0 {
				t.Fatalf("キーを送った: %v", got)
			}
		})
	}
}

// formOneScreen は 2 問のフォームの 1 問目（ask-v19-form-1.txt。トッピング）の画面で、選択肢と「その他」の行のカーソル・チェック・入力した文だけを書き換えたもの。
func formOneScreen(t *testing.T, cursor int, checked [3]bool, typed string) string {
	t.Helper()
	lines := strings.Split(screenOf(t, "ask-v19-form-1.txt"), "\n")
	labels := []string{"Cheese", "Ham", "Olives", "Other: type your own"}
	for i, l := range lines {
		for row, label := range labels {
			if !strings.HasPrefix(l, "│") || !strings.Contains(l, " "+label) {
				continue
			}
			mark, box := " ", "\uf096"
			if row+1 == cursor {
				mark = "\uf054"
			}
			if row < 3 && checked[row] || row == 3 && typed != "" {
				box = "\uf14a"
			}
			text := label
			if row == 3 && typed != "" {
				text = "Other: " + typed
			}
			body := "│ " + mark + " " + box + " " + text
			lines[i] = body + strings.Repeat(" ", max(len([]rune(l))-len([]rune(body))-1, 0)) + "│"
		}
	}
	return strings.Join(lines, "\n")
}

// Issue #237: 質問が複数のフォームの 1 問目（複数選択）に ns と text を一緒に渡し、2 問目は n で答える。
// 「その他」に入れたあとの Enter で 2 問目が開くのを確かめてから 2 問目に答え、Submit の Enter で確定する。
func TestPickAnswersChecksAndCustomTextThenNextQuestion(t *testing.T) {
	f, ref := formFixture(t, toppingsAndSize)
	cursor, checked, typed, enters := 1, [3]bool{}, "", 0
	f.env.Tmux.SetScreen("%0", formOneScreen(t, cursor, checked, typed))
	f.env.Tmux.OnOp(func(o panetest.Op) {
		if o.Kind == "paste" {
			typed = o.Text
		}
		for _, k := range o.Keys {
			switch {
			case enters > 0 && k == "Enter":
				enters++
			case k == "Down":
				cursor = min(cursor+1, 4)
			case k == "Up":
				cursor = max(cursor-1, 1)
			case k == "Space" && cursor <= 3:
				checked[cursor-1] = !checked[cursor-1]
			case k == "Enter" && typed != "":
				enters++
			}
		}
		if enters == 0 {
			f.env.Tmux.SetScreen("%0", formOneScreen(t, cursor, checked, typed))
			return
		}
		f.env.Tmux.SetScreen("%0", screenOf(t, []string{"", "ask-v19-form-2.txt", "ask-v19-multi-submit.txt", "idle-after-ask-v19.txt"}[min(enters, 3)]))
	})
	res, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{Ns: []int{1, 3}, Text: "自由な答え"}, {N: 1}})
	})
	if err != nil {
		t.Fatalf("err = %v ops=%v", err, opStrings(f))
	}
	if !res.OK || !res.CardClosed || checked != [3]bool{true, false, true} || typed != "自由な答え" || len(res.Answers) != 2 {
		t.Fatalf("res = %+v, checked = %v, typed = %q ops=%v", res, checked, typed, opStrings(f))
	}
	if a := res.Answers[0]; !a.Custom || len(a.Picks) != 2 || a.Picks[0].Label != "Cheese" || a.Picks[1].Label != "Olives" {
		t.Errorf("Answers[0] = %+v", a)
	}
	if a := res.Answers[1]; a.Question != 2 || a.Picked == nil || a.Picked.Label != "Small" || a.Custom {
		t.Errorf("Answers[1] = %+v", a)
	}
}

// Issue #257: html フォームでない画面は Shift+Tab で戻れないので、途中で断ったら何も送らず、印が残った質問を返す。
func TestPickAnswersReportsMarksLeftOutsideHTMLForm(t *testing.T) {
	f := newFixture(t)
	f.env.Adapters["omp"] = agenttest.New(t, "omp")
	cursor, checked := 1, [3]bool{}
	ref := f.single(multiScreen(t, cursor, checked), []string{"omp"})
	f.env.Tmux.OnOp(func(o panetest.Op) {
		for _, k := range o.Keys {
			switch {
			case k == "Down":
				cursor++
			case k == "Space" && cursor == 1: // 2 番の Space は効かない
				checked[0] = !checked[0]
			}
		}
		f.env.Tmux.SetScreen("%0", multiScreen(t, cursor, checked))
	})
	_, err := run(t, f.env.Clock, func() (pane.PickResult, error) {
		return f.op.PickAnswers(context.Background(), ref, []pane.PickAnswer{{Ns: []int{1, 2}}})
	})
	e := apperr.As(err)
	if left, _ := e.Details["left"].([]int); e.Details["reason"] != "not_checked" || e.Details["restored"] != false || !slices.Equal(left, []int{1}) {
		t.Errorf("err = %v details = %v", err, e.Details)
	}
	if got, want := opStrings(f), []string{"keys %0 Space", "keys %0 Down", "keys %0 Space"}; !slices.Equal(got, want) {
		t.Errorf("ops = %v, want %v", got, want)
	}
}
