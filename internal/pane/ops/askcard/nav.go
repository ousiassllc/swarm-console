// Package askcard は質問カードの画面で、キーを送ってカーソル・表示・質問を動かす操作と、答えの確かめを持つ（ask_pick。pane/ops が使う）。
package askcard

import (
	"context"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
)

// カーソルを動かすキーを送ったあと、画面に反映されるのを待つ上限と、画面を取り直す間隔。
// omp は入力のあと描き直すまでに少し間があり、直後に読むと動く前のカーソルが読める。
const (
	Settle = time.Second
	Step   = 50 * time.Millisecond
)

// pickAttempts はカーソル合わせの最大試行回数（最初の 1 回＋再試行 2 回。FR-ASK）。
const pickAttempts = 3

// pageAttempts はカーソルのある選択肢の 1 行目まで PageUp で戻す回数の上限。
const pageAttempts = 30

// Nav は 1 つのペインの質問カードを操作する。
type Nav struct {
	ID   string
	Ad   agent.Adapter
	Reg  *pane.SnapshotRegistry
	Tmux pane.Tmux
	// Wait は cond が真になるまで step ごとに呼んで待つ（上限 timeout。時間切れは false）。
	Wait func(ctx context.Context, timeout, step time.Duration, cond func(context.Context) bool) (bool, error)
}

// Send は tmux のキー名を 1 回の send-keys で送る。
func (v Nav) Send(ctx context.Context, keys ...string) error {
	if err := v.Tmux.SendKeys(ctx, v.ID, keys...); err != nil {
		return pane.TmuxError(err)
	}
	return nil
}

// KeyNames はキー列の tmux のキー名。
func KeyNames(keys []agent.Key) []string {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.Name
	}
	return names
}

// ReadCard は画面を取り直して質問カードを読む。カードが無ければ not_asking、選択肢が画面の外にあれば cursor_mismatch（reason: offscreen）。
func (v Nav) ReadCard(ctx context.Context) (*agent.Card, pane.Reading, error) {
	rd, err := v.Reg.ReadScreen(ctx, v.ID, pane.CaptureLines, v.Ad)
	if err != nil {
		return nil, pane.Reading{}, err
	}
	c := cardview.RawCard(v.Ad, rd.Lines)
	if c == nil {
		if cardview.OffscreenCard(v.Ad, rd.Lines) != nil {
			return nil, pane.Reading{}, OffscreenError()
		}
		return nil, pane.Reading{}, apperr.New(apperr.NotAsking)
	}
	return c, rd, nil
}

// readHead は ReadCard と同じだが、カーソルのある選択肢の続きの行だけが映っていれば、1 行目まで戻して読む。
func (v Nav) readHead(ctx context.Context) (agent.Card, error) {
	rd, err := v.Reg.ReadScreen(ctx, v.ID, pane.CaptureLines, v.Ad)
	if err != nil {
		return agent.Card{}, err
	}
	if TailView(v.Ad, rd.Lines) {
		return v.RevealHead(ctx)
	}
	c := cardview.RawCard(v.Ad, rd.Lines)
	if c == nil || c.Inline == nil {
		return agent.Card{}, apperr.New(apperr.NotAsking)
	}
	return *c, nil
}

// OffscreenError は、選択肢やカーソルが画面の外にあってキーを送れないときのエラー（Issue #246）。
func OffscreenError(details ...any) error {
	return apperr.New(apperr.CursorMismatch, append(details, "reason", "offscreen")...)
}

// Reach はキー列を送ってカーソルが target に合うまで確かめる（最大 pickAttempts 回）。合わなければ cursor_mismatch。
// キーを送った直後の画面はまだ描き直されていないことがあるので、合うまで Settle の間だけ画面を取り直して待つ。
// 待たずに読み取って「動いていない」と決めつけ、同じ差分のキーを重ねて送ると、カーソルが行き過ぎて合わなくなる（Issue #20）。
// 合ったときは読んだカードを返す。カーソルのある選択肢の 1 行目が画面の外なら、1 行目まで戻して確かめたカードを返す（Issue #257）。
func (v Nav) Reach(ctx context.Context, card agent.Card, target int, custom bool) (agent.Card, error) {
	start := card
	for range pickAttempts {
		var keys []agent.Key
		var err error
		if custom {
			keys, err = v.Ad.CustomKeys(card)
		} else {
			keys, err = v.Ad.PickKeys(card, target)
		}
		if err != nil {
			return card, apperr.As(err)
		}
		if len(keys) > 0 {
			if err := v.Send(ctx, KeyNames(keys)...); err != nil {
				return card, err
			}
		}
		var captureErr error
		var unread []string // 最後に取った画面がカードとして読めなければ、その行
		matched, err := v.Wait(ctx, Settle, Step, func(ctx context.Context) bool {
			text, err := v.Tmux.Capture(ctx, v.ID, pane.CaptureLines)
			if err != nil {
				captureErr = err
				return true
			}
			lines := pane.SplitLines(text)
			c, ok := v.Ad.ParseCard(agent.NewScreen(lines))
			unread = nil
			if !ok {
				unread = lines
				return false
			}
			card = c // 合わなければ、次の試行はいま読めたカーソルからの差分で送る
			return c.Cursor == target
		})
		if captureErr != nil {
			return card, pane.TmuxError(captureErr)
		}
		if err != nil {
			return card, err
		}
		if matched && (card.Inline == nil || !card.Inline.Tail) {
			return card, nil
		}
		if matched || TailView(v.Ad, unread) {
			if card, err = v.RevealHead(ctx); err != nil {
				return card, err
			}
			if NextQuestion(start, card) {
				return card, OffscreenError("target", target)
			}
			if card.Cursor == target {
				return card, nil
			}
			continue
		}
		// 選択肢が画面の外へ出たら、今のカーソルが分からないまま同じキーを重ねない。
		if cardview.OffscreenCard(v.Ad, unread) != nil {
			return card, OffscreenError("target", target)
		}
		// フォームが閉じて動き出した画面へ、同じキーを重ねない（入力欄の履歴を呼び出すことがある）。
		if st := v.Ad.Detect(agent.NewScreen(unread)).State; unread != nil && st != agent.StateAsking && st != agent.StateUnknown {
			return card, apperr.New(apperr.NotAsking)
		}
	}
	return card, apperr.New(apperr.CursorMismatch, "target", target)
}

// SendAndRedraw はキーを送り、画面が変わるまで待つ（上限 Settle。変わらなければそのまま返る）。
func (v Nav) SendAndRedraw(ctx context.Context, keys ...string) error {
	before, err := v.Tmux.Capture(ctx, v.ID, pane.CaptureLines)
	if err != nil {
		return pane.TmuxError(err)
	}
	if err := v.Send(ctx, keys...); err != nil {
		return err
	}
	_, err = v.Wait(ctx, Settle, Step, func(ctx context.Context) bool {
		now, err := v.Tmux.Capture(ctx, v.ID, pane.CaptureLines)
		return err != nil || now != before
	})
	return err
}

// TailView は画面が、選択肢の続きの行だけが映る質問カード（agent.InlineCard.Tail）か。
func TailView(ad agent.Adapter, lines []string) bool {
	if c := cardview.RawCard(ad, lines); c != nil {
		return c.Inline != nil && c.Inline.Tail
	}
	c := cardview.OffscreenCard(ad, lines)
	return c != nil && c.Inline != nil && c.Inline.Tail
}

// RevealHead は、カーソルのある選択肢の 1 行目が画面の外にあるとき、PageUp で 1 行目（`❯`）が映るまで戻して読み、
// Home でスクロールを元に戻す（PageUp・Home は答えを変えない）。1 行目が映らない・読めないときは cursor_mismatch（reason: offscreen）。
func (v Nav) RevealHead(ctx context.Context) (agent.Card, error) {
	var head *agent.Card
	for range pageAttempts {
		if err := v.SendAndRedraw(ctx, "PageUp"); err != nil {
			return agent.Card{}, err
		}
		text, err := v.Tmux.Capture(ctx, v.ID, pane.CaptureLines)
		if err != nil {
			return agent.Card{}, pane.TmuxError(err)
		}
		lines := pane.SplitLines(text)
		if !TailView(v.Ad, lines) {
			head = cardview.RawCard(v.Ad, lines)
			break
		}
	}
	if err := v.SendAndRedraw(ctx, "Home"); err != nil {
		return agent.Card{}, err
	}
	if head == nil || head.Cursor == 0 {
		return agent.Card{}, OffscreenError()
	}
	return *head, nil
}
