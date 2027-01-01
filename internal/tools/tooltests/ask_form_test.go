package tooltests_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

// Issue #185: 質問が複数のフォームは、ask_card が全問（questions）と開いている質問の番号（current）を返す。
func TestAskCardReturnsFormQuestions(t *testing.T) {
	f := toolstest.New(t)
	f.Registry.Cards = map[string]*agent.Card{"%2": {
		Question: "2. 時刻", Cursor: 1, Current: 2,
		Options: []agent.Option{{N: 1, Label: "同意の時刻", Recommended: true}, {N: 2, Label: "入れない"}}, AllowsCustom: true,
		Form: []agent.FormQuestion{
			{Question: "1. 検証", AllowsCustom: true, Options: []agent.Option{{N: 1, Label: "必須"}, {N: 2, Label: "任意", Recommended: true}}},
			{Question: "2. 時刻", AllowsCustom: true, Options: []agent.Option{{N: 1, Label: "同意の時刻", Recommended: true}, {N: 2, Label: "入れない"}}},
			{Question: "3. 範囲", Multi: true, Options: []agent.Option{{N: 1, Label: "読み取り"}}},
		},
	}}
	text, err := call(t, f, "ask_card", `{"pane":"T2"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"asking":true,"question":"2. 時刻","options":[{"n":1,"label":"同意の時刻","recommended":true},{"n":2,"label":"入れない"}],"cursor":1,"allows_custom":true,` +
		`"questions":[{"n":1,"question":"1. 検証","options":[{"n":1,"label":"必須"},{"n":2,"label":"任意","recommended":true}],"allows_custom":true},` +
		`{"n":2,"question":"2. 時刻","options":[{"n":1,"label":"同意の時刻","recommended":true},{"n":2,"label":"入れない"}],"allows_custom":true},` +
		`{"n":3,"question":"3. 範囲","options":[{"n":1,"label":"読み取り"}],"multi":true,"allows_custom":false}],"current":2}`
	if text != want {
		t.Errorf("ask_card = %s\nwant %s", text, want)
	}
}

// Issue #246: 選択肢が画面の外にあるカードは、asking: true のまま blocked: "offscreen" を付ける。
func TestAskCardReturnsBlockedWhenOptionsAreOffscreen(t *testing.T) {
	f := toolstest.New(t)
	f.Registry.Cards = map[string]*agent.Card{"%2": {Inline: &agent.InlineCard{Offscreen: true}}}
	text, err := call(t, f, "ask_card", `{"pane":"T2"}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"asking":true,"question":"","options":[],"cursor":0,"allows_custom":false,"blocked":"offscreen"}`; text != want {
		t.Errorf("ask_card = %s\nwant %s", text, want)
	}
}

// Issue #257: 画面の外でも記録から質問と選択肢を返せたカードは、そのまま答えられるので blocked を付けない。
func TestAskCardIsNotBlockedWhenOffscreenOptionsAreKnown(t *testing.T) {
	f := toolstest.New(t)
	f.Registry.Cards = map[string]*agent.Card{"%2": {Question: "q", Options: []agent.Option{{N: 1, Label: "A"}}, Inline: &agent.InlineCard{Offscreen: true}}}
	text, err := call(t, f, "ask_card", `{"pane":"T2"}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"asking":true,"question":"q","options":[{"n":1,"label":"A"}],"cursor":0,"allows_custom":false}`; text != want {
		t.Errorf("ask_card = %s\nwant %s", text, want)
	}
}

// Issue #242: omp の html フォームのカードは、multi・selected と、questions の answered（分かる質問だけ）を返す。
func TestAskCardReturnsInlineFormState(t *testing.T) {
	f := toolstest.New(t)
	yes, no := true, false
	opts := []agent.Option{{N: 1, Label: "A"}}
	f.Registry.Cards = map[string]*agent.Card{"%2": {
		Question: "q1", Cursor: 1, Current: 1, Options: opts, Inline: &agent.InlineCard{Multi: true, Selected: []int{1}},
		Form: []agent.FormQuestion{
			{Question: "q1", Multi: true, Options: opts, Answered: &yes},
			{Question: "q2", Options: opts, Answered: &no},
			{Question: "q3", Options: opts},
		},
	}}
	text, err := call(t, f, "ask_card", `{"pane":"T2"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"asking":true,"question":"q1","options":[{"n":1,"label":"A"}],"cursor":1,"allows_custom":false,` +
		`"questions":[{"n":1,"question":"q1","options":[{"n":1,"label":"A"}],"multi":true,"allows_custom":false,"answered":true},` +
		`{"n":2,"question":"q2","options":[{"n":1,"label":"A"}],"allows_custom":false,"answered":false},` +
		`{"n":3,"question":"q3","options":[{"n":1,"label":"A"}],"allows_custom":false}],"current":1,"multi":true,"selected":[1]}`
	if text != want {
		t.Errorf("ask_card = %s\nwant %s", text, want)
	}
}

// answers は先頭の質問から順にペインへ渡り、結果の answers に質問ごとの選択（「その他」は custom だけで本文を返さない）が載る。
func TestAskPickAnswers(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.Pick = pane.PickResult{OK: true, State: agent.StateWorking, CardClosed: true, Answers: []pane.PickedAnswer{
		{Question: 1, Picked: &agent.Option{N: 1, Label: "A"}},
		{Question: 2, Custom: true},
	}}
	text, err := call(t, f, "ask_pick", `{"pane":"T2","answers":[{"n":1},{"text":"自由な答え"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ok":true,"state":"working","card_closed":true,"answers":[{"question":1,"picked":{"n":1,"label":"A"}},{"question":2,"custom":true}]}`
	if text != want {
		t.Errorf("ask_pick = %s\nwant %s", text, want)
	}
	if got := f.Ops.LastAnswers; len(got) != 2 || got[0].N != 1 || got[0].Ns != nil || got[0].Text != "" || got[1].N != 0 || got[1].Text != "自由な答え" || f.Ops.Calls[0] != "PickAnswers" {
		t.Errorf("Ops への引数 = %+v %v", got, f.Ops.Calls)
	}
}

// tern の画面で記録に確定した答えが送った答えと違うとき：ok: false で、記録の答えを返す。2 つ以上のチェックは picks、答えが無い質問は question だけ。
func TestAskPickAnswersReturnsRecordedAnswersAsJSON(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.Pick = pane.PickResult{OK: false, State: agent.StateWorking, CardClosed: true, Answers: []pane.PickedAnswer{
		{Question: 1, Picked: &agent.Option{N: 2, Label: "任意"}},
		{Question: 2, Picks: []agent.Option{{N: 1, Label: "読み取り"}, {N: 3, Label: "管理"}}},
		{Question: 3},
	}}
	text, err := call(t, f, "ask_pick", `{"pane":"T2","answers":[{"n":1},{"n":1},{"n":1}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ok":false,"state":"working","card_closed":true,"answers":[{"question":1,"picked":{"n":2,"label":"任意"}},` +
		`{"question":2,"picks":[{"n":1,"label":"読み取り"},{"n":3,"label":"管理"}]},{"question":3}]}`
	if text != want {
		t.Errorf("ask_pick = %s\nwant %s", text, want)
	}
}

// answers は n・text と同時に指定できず、1 つの答えには n か text のどちらか一方。秘密・制御文字は text と同じく断る。何も送らない。
func TestAskPickAnswersRules(t *testing.T) {
	for _, tc := range []struct {
		args string
		code apperr.Code
	}{
		{`{"pane":"T2","answers":[]}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"n":1}],"n":1}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"n":1}],"text":"x"}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{}]}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"n":1,"text":"x"}]}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"n":0}]}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"text":""}]}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"x":1}]}`, apperr.InvalidArgs},
		{`{"pane":"T2","answers":[{"n":1},{"text":"a\u001bb"}]}`, apperr.ForbiddenControlChar},
		{`{"pane":"T2","answers":[{"text":"` + strings.Repeat("a", 8001) + `"}]}`, apperr.TextTooLong},
	} {
		f := toolstest.New(t)
		_, err := call(t, f, "ask_pick", tc.args)
		wantCode(t, err, tc.code)
		if f.Ops.Called() {
			t.Errorf("%s: 拒否したのに操作が呼ばれました", tc.args)
		}
	}
}

// Issue #235: 複数選択の質問は、answers の 1 つに ns（選ぶ番号の配列）を入れて複数まとめて渡せる。小さい順に並べ替えるのは pane 側で、tools は渡したまま。
func TestAskPickAnswersPassesSeveralNumbersForMultiSelect(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.Pick = pane.PickResult{OK: true, State: agent.StateWorking, CardClosed: true, Answers: []pane.PickedAnswer{
		{Question: 1, Picked: &agent.Option{N: 2, Label: "任意"}},
		{Question: 2, Picks: []agent.Option{{N: 1, Label: "読み取り"}, {N: 3, Label: "管理"}}},
	}}
	text, err := call(t, f, "ask_pick", `{"pane":"T2","answers":[{"n":2},{"ns":[3,1]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ok":true,"state":"working","card_closed":true,"answers":[{"question":1,"picked":{"n":2,"label":"任意"}},` +
		`{"question":2,"picks":[{"n":1,"label":"読み取り"},{"n":3,"label":"管理"}]}]}`
	if text != want {
		t.Errorf("ask_pick = %s\nwant %s", text, want)
	}
	got := f.Ops.LastAnswers
	if len(got) != 2 || got[0].N != 2 || got[0].Ns != nil || got[1].N != 0 || !slices.Equal(got[1].Ns, []int{3, 1}) || f.Ops.Calls[0] != "PickAnswers" {
		t.Errorf("Ops への引数 = %+v %v", got, f.Ops.Calls)
	}
}

// ns は空・0 以下・重なり・n や text との同時指定・トップレベルの指定を断り、何も送らない。
func TestAskPickAnswersRejectsBadNs(t *testing.T) {
	for _, args := range []string{
		`{"pane":"T2","answers":[{"ns":[]}]}`,
		`{"pane":"T2","answers":[{"ns":[0]}]}`,
		`{"pane":"T2","answers":[{"ns":[1,1]}]}`,
		`{"pane":"T2","answers":[{"ns":[1],"n":1}]}`,
		`{"pane":"T2","answers":[{"ns":[1],"text":""}]}`,
		`{"pane":"T2","answers":[{"n":1,"text":"x"}]}`,
		`{"pane":"T2","answers":[{"n":1,"ns":[2],"text":"x"}]}`,
		`{"pane":"T2","ns":[1]}`,
	} {
		f := toolstest.New(t)
		_, err := call(t, f, "ask_pick", args)
		wantCode(t, err, apperr.InvalidArgs)
		if f.Ops.Called() {
			t.Errorf("%s: 拒否したのに操作が呼ばれました", args)
		}
	}
}

// Issue #237: answers の 1 つに ns と text を一緒に入れると、チェックと「その他」の文章を 1 問の答えとして pane へ渡し、結果は picks と custom の両方（本文は返さない）。
func TestAskPickAnswersPassesCheckedNumbersAndCustomTextTogether(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.Pick = pane.PickResult{OK: true, State: agent.StateWorking, CardClosed: true, Answers: []pane.PickedAnswer{
		{Question: 1, Picks: []agent.Option{{N: 1, Label: "読み取り"}, {N: 3, Label: "管理"}}, Custom: true},
	}}
	text, err := call(t, f, "ask_pick", `{"pane":"T2","answers":[{"ns":[1,3],"text":"自由な答え"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ok":true,"state":"working","card_closed":true,"answers":[{"question":1,` +
		`"picks":[{"n":1,"label":"読み取り"},{"n":3,"label":"管理"}],"custom":true}]}`
	if text != want {
		t.Errorf("ask_pick = %s\nwant %s", text, want)
	}
	got := f.Ops.LastAnswers
	if len(got) != 1 || got[0].N != 0 || !slices.Equal(got[0].Ns, []int{1, 3}) || got[0].Text != "自由な答え" || f.Ops.Calls[0] != "PickAnswers" {
		t.Errorf("Ops への引数 = %+v %v", got, f.Ops.Calls)
	}
}
