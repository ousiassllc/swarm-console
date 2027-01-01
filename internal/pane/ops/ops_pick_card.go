package ops

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/askcard"
)

// openCard は答え始めるときのカードを読む。omp の html フォームがスクロールして開いている質問の選択肢かカーソルが画面の外にあれば、
// Home を 1 回送って読み直す（omp は Up/Down でないキーでスクロールをカーソルの位置へ戻し、選択は変えない。Issue #246）。
// 戻しても読めなければ cursor_mismatch（reason: offscreen）。戻してもカーソルが無い（入力欄へ移った）カードは、そのまま返す。
// identified は、呼ぶ側が開いている質問を知っていること（戻す前の画面で読めたか、記録だけで決まる 1 問のフォーム）。
// html フォームのカーソルが Submit の行にあるときは、Shift+Tab を back 回送って質問へ戻ってから読む（back が 0 なら cursor_mismatch（reason: at_submit）。Issue #257）。
// 戻す前に返せた選択肢（画面で読めたもの・1 問のフォームの記録のもの）と違えば、番号がずれうるので、同じく cursor_mismatch（reason: offscreen）。
func (o *Operator) openCard(ctx context.Context, id string, ad agent.Adapter, back int) (card *agent.Card, rd pane.Reading, identified bool, err error) {
	rd, err = o.reg.ReadScreen(ctx, id, pane.CaptureLines, ad)
	if err != nil {
		return nil, rd, false, err
	}
	if fs, ok := ad.(agent.FormSubmit); ok && !rd.Native && fs.FormSubmitFocused(agent.NewScreen(rd.Lines)) {
		if back == 0 {
			return nil, rd, false, apperr.New(apperr.CursorMismatch, "reason", "at_submit")
		}
		if err := o.nav(id, ad).Back(ctx, back); err != nil {
			return nil, rd, false, err
		}
		if rd, err = o.reg.ReadScreen(ctx, id, pane.CaptureLines, ad); err != nil {
			return nil, rd, false, err
		}
	}
	card = cardview.RawCard(ad, rd.Lines)
	identified = card != nil
	if card == nil {
		off := cardview.OffscreenCard(ad, rd.Lines)
		if off == nil {
			return nil, rd, false, apperr.New(apperr.NotAsking)
		}
		if identified = len(off.Options) > 0; identified {
			card = off // 戻した画面と照合する
		}
	} else if card.Inline == nil || !card.Inline.Scrolled || (card.Cursor > 0 && !card.Inline.Tail) {
		return card, rd, true, nil
	}
	before := card
	if err := o.sendKeys(ctx, id, "Home"); err != nil {
		return nil, rd, false, err
	}
	var readErr error
	if _, err := o.waitFor(ctx, askcard.Settle, askcard.Step, func(ctx context.Context) bool {
		rd, readErr = o.reg.ReadScreen(ctx, id, pane.CaptureLines, ad)
		if readErr != nil {
			return true
		}
		card = cardview.RawCard(ad, rd.Lines)
		return card != nil && card.Cursor > 0
	}); err != nil {
		return nil, rd, false, err
	}
	if readErr == nil && card == nil && askcard.TailView(ad, rd.Lines) { // 続きの文だけでは決まらないので、1 行目まで戻して読む
		head, err := o.nav(id, ad).RevealHead(ctx)
		if err != nil {
			return nil, rd, false, err
		}
		card = &head
	}
	switch {
	case readErr != nil:
		return nil, rd, false, readErr
	case card == nil, before != nil && !slices.EqualFunc(before.Options, card.Options, sameLabel):
		return nil, rd, false, askcard.OffscreenError()
	}
	return card, rd, identified, nil
}

func sameLabel(a, b agent.Option) bool { return a.Label == b.Label }
