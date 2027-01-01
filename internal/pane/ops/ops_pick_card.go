package ops

import (
	"context"
	"slices"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
)

// readCardFresh は画面を取り直して質問カードを読む。カードが無ければ not_asking、選択肢が画面の外にあれば cursor_mismatch（reason: offscreen）。
func (o *Operator) readCardFresh(ctx context.Context, id string, ad agent.Adapter) (*agent.Card, pane.Reading, error) {
	rd, err := o.reg.ReadScreen(ctx, id, pane.CaptureLines, ad)
	if err != nil {
		return nil, pane.Reading{}, err
	}
	c := cardview.RawCard(ad, rd.Lines)
	if c == nil {
		if cardview.OffscreenCard(ad, rd.Lines) != nil {
			return nil, pane.Reading{}, offscreenError()
		}
		return nil, pane.Reading{}, apperr.New(apperr.NotAsking)
	}
	return c, rd, nil
}

// offscreenError は、選択肢やカーソルが画面の外にあってキーを送れないときのエラー（Issue #246）。
func offscreenError(details ...any) error {
	return apperr.New(apperr.CursorMismatch, append(details, "reason", "offscreen")...)
}

// openCard は答え始めるときのカードを読む。omp の html フォームがスクロールして開いている質問の選択肢かカーソルが画面の外にあれば、
// Home を 1 回送って読み直す（omp は Up/Down でないキーでスクロールをカーソルの位置へ戻し、選択は変えない。Issue #246）。
// 戻しても読めなければ cursor_mismatch（reason: offscreen）。戻してもカーソルが無い（入力欄へ移った）カードは、そのまま返す。
// identified は、呼ぶ側が開いている質問を知っていること（戻す前の画面で読めたか、記録だけで決まる 1 問のフォーム）。
// 戻す前に返せた選択肢（画面で読めたもの・1 問のフォームの記録のもの）と違えば、番号がずれうるので、同じく cursor_mismatch（reason: offscreen）。
func (o *Operator) openCard(ctx context.Context, id string, ad agent.Adapter) (card *agent.Card, rd pane.Reading, identified bool, err error) {
	rd, err = o.reg.ReadScreen(ctx, id, pane.CaptureLines, ad)
	if err != nil {
		return nil, rd, false, err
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
	} else if card.Inline == nil || !card.Inline.Scrolled || card.Cursor > 0 {
		return card, rd, true, nil
	}
	before := card
	if err := o.sendKeys(ctx, id, "Home"); err != nil {
		return nil, rd, false, err
	}
	var readErr error
	if _, err := o.waitFor(ctx, cursorSettle, cursorStep, func(ctx context.Context) bool {
		rd, readErr = o.reg.ReadScreen(ctx, id, pane.CaptureLines, ad)
		if readErr != nil {
			return true
		}
		card = cardview.RawCard(ad, rd.Lines)
		return card != nil && card.Cursor > 0
	}); err != nil {
		return nil, rd, false, err
	}
	switch {
	case readErr != nil:
		return nil, rd, false, readErr
	case card == nil, before != nil && !slices.EqualFunc(before.Options, card.Options, sameLabel):
		return nil, rd, false, offscreenError()
	}
	return card, rd, identified, nil
}

func sameLabel(a, b agent.Option) bool { return a.Label == b.Label }
