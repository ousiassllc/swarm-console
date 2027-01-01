package askcard

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
)

// errClosed は質問フォームがもう閉じていること（画面が質問中でない）。
var errClosed = errors.New("質問フォームは閉じています")

// spot は html フォームで開いている場所。同じ質問なら == で等しい。
type spot struct {
	submit   bool // Submit の行
	current  int  // 会話の記録の何問目か（突き合わせられなければ 0）
	question string
	blind    bool // 質問は開いているが、画面だけではどれか決まらない
	tail     bool // blind のうち、選択肢の続きの行だけが映っている（1 行目まで戻せば決まる）
}

// spotOf は開いている質問 card の場所。記録と突き合わせられず、閉じた質問の行に同じ文があるときは、どれが開いているか決まらない。
func spotOf(c agent.Card) spot {
	if c.Current == 0 && c.Inline != nil && slices.ContainsFunc(c.Inline.Folded, func(f agent.FoldedQuestion) bool { return strings.HasPrefix(f.Text, c.Question) }) {
		return spot{question: c.Question, blind: true}
	}
	return spot{current: c.Current, question: c.Question}
}

// SameQuestion は now が、card と同じ質問が開いたままの html フォームだと確かめられるか。同じ文の質問と区別できなければ偽。
func SameQuestion(card, now agent.Card) bool {
	at := spotOf(now)
	return now.Inline != nil && !at.blind && at == spotOf(card)
}

// NextQuestion は now が card と別の質問か。文が同じでも、記録の番号が違えば別の質問。
func NextQuestion(card, now agent.Card) bool {
	return now.Question != card.Question || (card.Current > 0 && now.Current > 0 && now.Current != card.Current)
}

// spot は画面を取り直して、開いている場所を読む（キーは送らない）。
// 閉じていれば errClosed。html フォームでない・入力欄にフォーカスがある（Shift+Tab がフォームに届かない）・読めない画面もエラー。
func (v Nav) spot(ctx context.Context) (spot, error) {
	rd, err := v.Reg.ReadScreen(ctx, v.ID, pane.CaptureLines, v.Ad)
	if err != nil {
		return spot{}, err
	}
	screen := agent.NewScreen(rd.Lines)
	if fs, ok := v.Ad.(agent.FormSubmit); ok && fs.FormSubmitFocused(screen) {
		return spot{submit: true}, nil
	}
	if c := cardview.RawCard(v.Ad, rd.Lines); c != nil {
		if c.Inline == nil || c.Cursor == 0 {
			return spot{}, apperr.New(apperr.CursorMismatch, "reason", "not_focused")
		}
		return spotOf(*c), nil
	}
	if c := cardview.OffscreenCard(v.Ad, rd.Lines); c != nil {
		if c.Question != "" {
			return spotOf(*c), nil
		}
		return spot{blind: true, tail: c.Inline.Tail}, nil
	}
	if st := v.Ad.Detect(screen).State; st != agent.StateAsking && st != agent.StateUnknown {
		return spot{}, errClosed
	}
	return spot{}, apperr.New(apperr.NotAsking)
}

// awaitSpot は、開いている場所が読めて from でなくなるまで待つ（上限 Settle）。from が nil なら読めるまで。
// 続きの行だけの画面は、1 行目まで戻して決める。時間切れなら、読めなかった理由か cursor_mismatch。
func (v Nav) awaitSpot(ctx context.Context, from *spot) (spot, error) {
	var at spot
	var readErr error
	ok, err := v.Wait(ctx, Settle, Step, func(ctx context.Context) bool {
		at, readErr = v.spot(ctx)
		return readErr == nil && (from == nil || at != *from)
	})
	if err != nil {
		return at, err
	}
	if readErr != nil {
		return at, readErr
	}
	if at.tail {
		head, err := v.RevealHead(ctx)
		if err != nil {
			return at, err
		}
		at = spotOf(head)
	}
	if !ok || (from != nil && at == *from) {
		return at, apperr.New(apperr.CursorMismatch)
	}
	return at, nil
}

// stepBack は質問か Submit の行 at が開いている画面で Shift+Tab を 1 回送り、前の質問が開いたのを確かめる（答えは変えない）。
func (v Nav) stepBack(ctx context.Context, at spot) (spot, error) {
	if err := v.SendAndRedraw(ctx, "BTab"); err != nil {
		return at, err
	}
	return v.awaitSpot(ctx, &at)
}

// Back は Shift+Tab を 1 回ずつ n 回送って、前の質問へ戻る。1 回ごとに開いている質問が変わったのを確かめ、変わらなければ cursor_mismatch。
func (v Nav) Back(ctx context.Context, n int) error {
	at, err := v.awaitSpot(ctx, nil)
	for ; err == nil && n > 0; n-- {
		at, err = v.stepBack(ctx, at)
	}
	if errors.Is(err, errClosed) {
		return apperr.New(apperr.NotAsking)
	}
	return err
}

// goTo は j の i 番目（0 始まり）に答えた質問が開くまで Shift+Tab で戻る。すでに開いていれば何も送らない。
// 目当ての質問より前が開いている・フォームが閉じている・同じ文の質問と区別できないときは、送らずにエラーにする。
func (v Nav) goTo(ctx context.Context, j *Journal, i int) error {
	want := j.spots[i]
	for k, s := range j.spots {
		if want.blind || (k != i && s == want) {
			return apperr.New(apperr.CursorMismatch, "reason", "question_mismatch")
		}
	}
	at, err := v.awaitSpot(ctx, nil)
	for steps := len(j.spots); err == nil && at != want; steps-- {
		if steps == 0 || (at.current > 0 && at.current < want.current) {
			return apperr.New(apperr.CursorMismatch, "reason", "question_mismatch")
		}
		at, err = v.stepBack(ctx, at)
	}
	return err
}
