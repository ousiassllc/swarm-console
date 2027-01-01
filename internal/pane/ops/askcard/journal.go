package askcard

import (
	"context"
	"errors"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// Space はカーソルのある n 番に Space を送り、チェックが反対になったのを確かめる。j があれば、戻せるように記録する。
// 描き直しは遅れることがあり、先に別の行だけが変わることもあるので、反対になるまで Settle の間は読み直す。
func (v Nav) Space(ctx context.Context, card agent.Card, n int, j *Journal) (agent.Card, error) {
	here, had := spotOf(card), slices.Contains(card.Inline.Selected, n)
	if j != nil {
		j.Toggled(n, had)
	}
	if err := v.Send(ctx, "Space"); err != nil {
		return card, err
	}
	var readErr error
	flipped, err := v.Wait(ctx, Settle, Step, func(ctx context.Context) bool {
		var now agent.Card
		if now, readErr = v.readHead(ctx); readErr != nil {
			return false
		}
		card = now
		return spotOf(now) == here && now.Cursor == n && slices.Contains(now.Inline.Selected, n) != had
	})
	switch {
	case err != nil:
		return card, err
	case flipped:
		return card, nil
	case readErr != nil && apperr.As(readErr).Code != apperr.NotAsking:
		return card, readErr
	}
	return card, apperr.New(apperr.CursorMismatch, "target", n, "reason", "not_checked")
}

// Journal は ask_pick が質問カードの答えを変えた操作の記録。途中で断るときに戻す（Issue #257）。
type Journal struct {
	entered bool // 質問を確定する Enter を送った（次の質問か Submit の行へ進んだかもしれない）
	pending bool // 最後の Enter のあと、次の質問が開いたのをまだ確かめていない
	closing bool // 送信がエラーになった確定の Enter が、フォームを閉じうる（1 問のフォーム・Submit の行）
	fields  int  // html フォームの欄の数
	inline  bool // html フォーム（ほかの形式は Shift+Tab で戻れないので、何が残ったかを伝えるだけ）
	spots   []spot
	changes []change
}

// change は答えの変更。戻すときは option の印を今の画面で読み、had と違うときだけ Space を押す
// （送った Space や Enter が効いていなければ、元のままなので何も押さない）。
type change struct {
	question int  // Journal.spots の添字
	option   int  // 印を確かめる番号。0 は確かめられない変更（「その他」に入れた文章）
	had      bool // 変える前に印が付いていたか
	oneWay   bool // 印が変わっていたら、キーでは戻せない（何も選ばれていなかった単一選択）
}

// Open は、次に答える質問 card が開いているのを画面で確かめたことを記録する。以降の変更はこの質問のものになる。
func (j *Journal) Open(card agent.Card) {
	j.inline = card.Inline != nil
	if j.inline {
		j.fields = card.Inline.Fields
	}
	j.spots = append(j.spots, spotOf(card))
	j.pending = false
}

// Enter は質問を確定する Enter を送ることを記録する。送信がエラーでも届いていることがあるので、送る直前に呼ぶ。
func (j *Journal) Enter() { j.entered, j.pending = true, true }

// SendFailed は確定の Enter の送信がエラーだったことを記録する。submit は Submit の行の Enter。
// それか 1 問のフォームなら、遅れて届いた Enter でフォームが閉じるので、戻すキーは送らない（閉じた画面へ届かないように）。
func (j *Journal) SendFailed(submit bool) {
	j.entered = true
	j.closing = j.closing || submit || j.fields == 1
}

func (j *Journal) add(c change) {
	c.question = len(j.spots) - 1
	j.changes = append(j.changes, c)
}

// Toggled は Space で付け外しする n 番を記録する。had は押す前に印が付いていたか。
func (j *Journal) Toggled(n int, had bool) { j.add(change{option: n, had: had}) }

// Picked は単一選択で n を選ぶ Enter を記録する。card は答え始めたときのカード、cur は n にカーソルを合わせたカード。
// もともと選ばれていた番号が画面で分かれば、そこへ戻せる。
func (j *Journal) Picked(card, cur agent.Card, n int) {
	if cur.Inline == nil || card.Inline == nil {
		j.add(change{option: n, oneWay: true})
		return
	}
	if slices.Contains(cur.Inline.Selected, n) {
		return
	}
	for _, in := range []*agent.InlineCard{cur.Inline, card.Inline} {
		if len(in.Selected) == 1 && !in.CustomChosen {
			j.add(change{option: in.Selected[0], had: true})
			return
		}
	}
	j.add(change{option: n, oneWay: true})
}

// Typed は「その他」への入力を記録する（入れた文章はキーで戻せない）。
func (j *Journal) Typed() { j.add(change{}) }

// Restore は j の変更を新しい順に戻し、答え始めた質問を開き直して（Submit の段に残さない）、cause を返す。
// 何か変えていたら details.restored を付ける。全部の印が元どおりで、答え始めた質問が開いているのを画面で確かめたときだけ true。
// 戻せなかった質問があれば details.left にその番号（answers の何問目か）、フォームがもう閉じていれば details.form_closed を入れる。
// 質問を移れなかったら、どの質問が開いているか分からないので、そこから先はキーを送らない。
func (v Nav) Restore(ctx context.Context, j *Journal, cause error) error {
	if len(j.changes) == 0 && !j.entered {
		return cause
	}
	var left []int
	moveErr := v.settleEnter(ctx, j)
	for _, c := range slices.Backward(j.changes) {
		ok := j.inline && c.option > 0
		if ok && moveErr == nil {
			moveErr = v.goTo(ctx, j, c.question)
		}
		if ok && moveErr == nil {
			ok = v.undo(ctx, j.spots[c.question], c) == nil
		}
		if (!ok || moveErr != nil) && !slices.Contains(left, c.question+1) {
			left = append(left, c.question+1)
		}
	}
	if j.inline && moveErr == nil {
		moveErr = v.goTo(ctx, j, 0)
	}
	e := apperr.As(cause)
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details["restored"] = j.inline && len(left) == 0 && moveErr == nil
	switch {
	case errors.Is(moveErr, errClosed):
		e.Details["form_closed"] = true
	case len(left) > 0:
		slices.Sort(left)
		e.Details["left"] = left
	}
	return e
}

// settleEnter は、最後に送った Enter が届いて進んだかを画面から読める状態にする（効いたか分からないまま「元の質問が開いている」と読まない）。
// 答えた質問がまだ開いていれば、drain で Enter の結果が画面に出るのを待つ。その質問に戻す印があれば undo が同じことをするので、何もしない。
func (v Nav) settleEnter(ctx context.Context, j *Journal) error {
	if j.inline && j.closing {
		return v.awaitClose(ctx)
	}
	last := len(j.spots) - 1
	if !j.inline || !j.pending || slices.ContainsFunc(j.changes, func(c change) bool { return c.question == last && c.option > 0 }) {
		return nil
	}
	at, err := v.awaitSpot(ctx, nil)
	if err != nil || at != j.spots[last] {
		return err
	}
	cur, err := v.readHead(ctx)
	if err != nil {
		return err
	}
	if _, err = v.drain(ctx, cur); err == nil {
		return nil
	}
	// カーソルを動かす間に次の質問や Submit へ進んだのなら、開いている場所は goTo が読み直す。
	if now, spotErr := v.awaitSpot(ctx, nil); spotErr != nil || now != at {
		return spotErr
	}
	return err
}

// closeWait は、送信がエラーになった Enter でフォームが閉じるのを待つ上限。
const closeWait = 5 * Settle

// awaitClose は、キーを送らずにフォームが閉じるのを待つ。閉じれば errClosed。閉じなければ、Enter があとで届くかもしれず、
// 戻すキーを送れないので cursor_mismatch。
func (v Nav) awaitClose(ctx context.Context) error {
	var readErr error
	if _, err := v.Wait(ctx, closeWait, Step, func(ctx context.Context) bool {
		_, readErr = v.spot(ctx)
		return errors.Is(readErr, errClosed)
	}); err != nil {
		return err
	}
	if errors.Is(readErr, errClosed) {
		return errClosed
	}
	return apperr.New(apperr.CursorMismatch)
}

// drain はカーソルを隣へ動かして元へ戻す。キーは順に処理されるので、戻したあとの画面には、遅れていた前のキーの結果が出ている。
func (v Nav) drain(ctx context.Context, cur agent.Card) (agent.Card, error) {
	home, n := cur.Cursor, len(cur.Options)
	aside := home - 1
	if aside == 0 {
		aside = home + 1
	}
	if aside > n && !cur.AllowsCustom {
		return cur, nil
	}
	cur, err := v.Reach(ctx, cur, aside, aside > n)
	if err != nil {
		return cur, err
	}
	return v.Reach(ctx, cur, home, home > n)
}

// undo は開いている質問 here の c を、今の印を読んで元と違うときだけ Space で戻す。
func (v Nav) undo(ctx context.Context, here spot, c change) error {
	cur, err := v.readHead(ctx)
	if err != nil {
		return err
	}
	if cur.Cursor == c.option { // 遅れている Space・Enter がまだ画面に出ていないことがある
		cur, err = v.drain(ctx, cur)
	} else {
		cur, err = v.Reach(ctx, cur, c.option, false)
	}
	if err != nil {
		return err
	}
	switch {
	case cur.Inline == nil || spotOf(cur) != here:
		return apperr.New(apperr.CursorMismatch, "reason", "question_mismatch")
	case slices.Contains(cur.Inline.Selected, c.option) == c.had:
		return nil
	case c.oneWay:
		return apperr.New(apperr.CursorMismatch, "target", c.option)
	}
	_, err = v.Space(ctx, cur, c.option, nil)
	return err
}
