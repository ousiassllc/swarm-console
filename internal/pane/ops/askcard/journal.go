package askcard

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// Space はカーソルのある n 番に Space を送り、チェックが反対になったのを確かめる。j があれば、戻せるように記録する。
func (v Nav) Space(ctx context.Context, card agent.Card, n int, j *Journal) (agent.Card, error) {
	had := slices.Contains(card.Inline.Selected, n)
	if j != nil {
		j.Toggled(n)
	}
	if err := v.SendAndRedraw(ctx, "Space"); err != nil {
		return card, err
	}
	after, err := v.Reach(ctx, card, n, false)
	if err != nil {
		return after, err
	}
	if slices.Contains(after.Inline.Selected, n) == had {
		return after, apperr.New(apperr.CursorMismatch, "target", n, "reason", "not_checked")
	}
	return after, nil
}

// Journal は ask_pick が html フォームの答えを変えた操作の記録。途中で断るときに戻す（Issue #257）。
type Journal struct {
	Inline  bool // html フォーム（ほかの形式は Shift+Tab で戻れないので何もしない）
	At      int  // いま開いている質問（答え始めた質問を 0 とする。Submit の行は最後の質問の次）
	changes []change
}

// change は質問 question の答えの変更。option は Space を押せば元に戻る番号。0 は戻せない。
type change struct{ question, option int }

// Toggled は Space を押せば元に戻る n 番の変更を記録する（0 は戻せない変更）。
func (j *Journal) Toggled(n int) { j.changes = append(j.changes, change{j.At, n}) }

// Picked は単一選択のカード card で n を選ぶ Enter を記録する。もともと選ばれていた番号があれば、そこへ戻せる。
func (j *Journal) Picked(card agent.Card, n int) {
	in := card.Inline
	if in == nil || slices.Equal(in.Selected, []int{n}) {
		return
	}
	prev := 0
	if len(in.Selected) == 1 && !in.CustomChosen {
		prev = in.Selected[0]
	}
	j.Toggled(prev)
}

// Typed は「その他」への入力を記録する（入れた文章はキーで戻せない）。
func (j *Journal) Typed(card agent.Card) {
	if card.Inline != nil {
		j.Toggled(0)
	}
}

// Restore は j の変更を新しい順に戻し、答え始めた質問を開き直して（Submit の段に残さない）、cause を返す。
// 何か変えていたら details.restored を付ける。戻せなかった質問があれば false にし、details.left にその番号（answers の何問目か）を入れる。
func (v Nav) Restore(ctx context.Context, j *Journal, cause error) error {
	if !j.Inline || (len(j.changes) == 0 && j.At == 0) {
		return cause
	}
	e := apperr.As(cause)
	var left []int
	at := j.At
	for _, c := range slices.Backward(j.changes) {
		ok := c.option > 0 && v.Back(ctx, at-c.question) == nil
		if ok {
			at = c.question
			ok = v.undo(ctx, c.option) == nil
		}
		if !ok && !slices.Contains(left, c.question+1) {
			left = append(left, c.question+1)
		}
	}
	back := v.Back(ctx, at)
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details["restored"] = len(left) == 0 && back == nil
	if len(left) > 0 {
		slices.Sort(left)
		e.Details["left"] = left
	}
	return e
}

// undo は開いている質問の n 番にカーソルを合わせて Space を送る。
func (v Nav) undo(ctx context.Context, n int) error {
	card, _, err := v.ReadCard(ctx)
	if err != nil {
		return err
	}
	cur, err := v.Reach(ctx, *card, n, false)
	if err != nil {
		return err
	}
	_, err = v.Space(ctx, cur, n, nil)
	return err
}
