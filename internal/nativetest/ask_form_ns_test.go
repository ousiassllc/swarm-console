package nativetest

import (
	"context"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Issue #235: 複数選択の質問（3 問目）に ns で 2 つの番号を渡すと、最初の位置からカーソルを動かしながら番号ごとに Space を押し、Enter。
// 記録された答えが（複数のチェックとして）送った番号と同じなので ok: true で、answers に picks で返す。
func TestAskPickAnswersSeveralNumbersForMultiOnTernScreen(t *testing.T) {
	g := newFormRig(t)
	g.onEnter(func(n int) {
		if n == 5 {
			g.write(askResult("必須にする", "入れない", "読み取り, 管理", "文字列"))
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {Ns: []int{3, 1}}, {N: 1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.CardClosed || len(res.Answers) != 4 {
		t.Fatalf("res = %+v", res)
	}
	if a := res.Answers[2]; a.Question != 3 || a.Picked != nil || len(a.Picks) != 2 || a.Picks[0].N != 1 || a.Picks[1].N != 3 {
		t.Errorf("3 問目 = %+v", a)
	}
	got := strings.Join(g.env.Tmux.OpStrings(), " | ")
	want := "keys %0 Up Enter | keys %0 Down Enter | keys %0 Space Down Down Space Enter | keys %0 Enter | keys %0 Enter"
	if got != want {
		t.Errorf("送ったキー\n got=%s\nwant=%s", got, want)
	}
}

// 記録された答えが送った番号の一部だけ（チェックが片方しか付かなかった）なら ok: false で、記録の答えを返す。
func TestAskPickAnswersSeveralNumbersNotOKWhenRecordDiffers(t *testing.T) {
	g := newFormRig(t)
	g.onEnter(func(n int) {
		if n == 5 {
			g.write(askResult("必須にする", "入れない", "読み取り", "文字列"))
		}
	})
	res, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {Ns: []int{1, 3}}, {N: 1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !res.CardClosed {
		t.Fatalf("res = %+v", res)
	}
	if a := res.Answers[2]; a.Picked == nil || a.Picked.N != 1 || a.Picks != nil {
		t.Errorf("3 問目 = %+v", a)
	}
}

// ns は複数選択でない質問（1 問目）・範囲外・重なりを、キーを 1 つも送らずに断る。
func TestAskPickAnswersRefusesBadNsBeforeAnyKeyOnTernScreen(t *testing.T) {
	for _, tc := range []struct {
		name string
		ns   []int
		q    int
		code apperr.Code
	}{
		{"複数選択でない質問", []int{1, 2}, 1, apperr.InvalidArgs},
		{"範囲外", []int{1, 4}, 3, apperr.OptionOutOfRange},
		{"重なり", []int{1, 1}, 3, apperr.InvalidArgs},
		{"0 以下", []int{0, 1}, 3, apperr.InvalidArgs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newFormRig(t)
			answers := []pane.PickAnswer{{N: 1}, {N: 2}, {N: 1}, {N: 1}}
			answers[tc.q-1] = pane.PickAnswer{Ns: tc.ns}
			_, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
				return g.op.PickAnswers(context.Background(), g.nativeRef(), answers)
			})
			if apperr.As(err).Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if ops := g.env.Tmux.OpStrings(); len(ops) != 0 {
				t.Errorf("キーを送った: %v", ops)
			}
		})
	}
}

// Issue #237: tern の画面は「その他」への自由入力ができないので、ns と text を一緒に渡しても、キーを 1 つも送らずに断る。
func TestAskPickAnswersChecksAndCustomTextRefusedOnTernScreen(t *testing.T) {
	g := newFormRig(t)
	_, err := run(t, g.env.Clock, func() (pane.PickResult, error) {
		return g.op.PickAnswers(context.Background(), g.nativeRef(), []pane.PickAnswer{{N: 1}, {N: 2}, {Ns: []int{1, 3}, Text: "自由な答え"}, {N: 1}})
	})
	if apperr.As(err).Code != apperr.CustomNotAllowed {
		t.Fatalf("err = %v", err)
	}
	if ops := g.env.Tmux.OpStrings(); len(ops) != 0 {
		t.Errorf("キーを送った: %v", ops)
	}
}
