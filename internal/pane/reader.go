package pane

import (
	"context"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane/cardview"
)

// pane_tail の上限（API 仕様 §7）。
const (
	tailLineMax  = 500
	tailTotalMax = 20000
	cleanMargin  = 30 // Clean で落ちる飾りの分、多めに取る行数
)

// Run はサンプラー。poll_interval ごとに Refresh し、ctx が終わるまで続く。
func (r *SnapshotRegistry) Run(ctx context.Context) error {
	for {
		r.deps.Host.SampleCPU() // CPU のサンプルを更新するのはサンプラーだけ（report-values.md §3）
		if _, err := r.Refresh(ctx); err != nil && ctx.Err() == nil {
			r.log.Warn("スナップショットの更新に失敗しました", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.clk.After(r.deps.Cfg.PollInterval):
		}
	}
}

// target はスナップショット上の ref のペインを返す。消えていれば pane_not_found。
func (r *SnapshotRegistry) target(ctx context.Context, ref Ref) (*PaneState, error) {
	snap, err := r.Current(ctx)
	if err != nil {
		return nil, apperr.Wrap(apperr.Internal, err)
	}
	p, ok := snap.Find(ref.ID)
	if !ok {
		return nil, apperr.New(apperr.PaneNotFound, "pane", ref.Pos)
	}
	return p, nil
}

// TmuxError は tmux 呼び出しの失敗を apperr.TmuxError に包む（すでに *apperr.Error ならそのまま）。
func TmuxError(err error) error {
	if e := apperr.As(err); e.Code != apperr.Internal {
		return e
	}
	return apperr.Wrap(apperr.TmuxError, err)
}

// Tail は最後の lines 行。raw=false かつエージェントありなら Clean 済み。
// 1 行 500 字・全体 20,000 字（末尾側を残す）で切る。
func (r *SnapshotRegistry) Tail(ctx context.Context, ref Ref, lines int, raw bool) (Tail, error) {
	p, err := r.target(ctx, ref)
	if err != nil {
		return Tail{}, err
	}
	ad, hasAgent := r.Adapter(p.Agent)
	clean := !raw && hasAgent
	n := lines
	if clean {
		n += cleanMargin
	}
	rd, err := r.ReadScreen(ctx, p.ID, n, ad)
	if err != nil {
		return Tail{}, err
	}
	got := rd.Lines
	if clean {
		got = ad.Clean(got)
	}
	if len(got) > lines {
		got = got[len(got)-lines:]
	}
	truncated := false
	out := make([]string, len(got))
	for i, l := range got {
		var t bool
		out[i], t = agent.TruncateRunes(l, tailLineMax)
		truncated = truncated || t
	}
	text := strings.Join(out, "\n")
	if rs := []rune(text); len(rs) > tailTotalMax {
		text, truncated = string(rs[len(rs)-tailTotalMax:]), true
	}
	return Tail{Text: text, Truncated: truncated}, nil
}

// Card は質問カード。asking でなければ (nil, nil)。エージェントなしは unsupported_agent。
func (r *SnapshotRegistry) Card(ctx context.Context, ref Ref) (*agent.Card, error) {
	p, err := r.target(ctx, ref)
	if err != nil {
		return nil, err
	}
	ad, ok := r.Adapter(p.Agent)
	if !ok {
		return nil, apperr.New(apperr.UnsupportedAgent, "pane", p.Pos)
	}
	rd, err := r.ReadScreen(ctx, p.ID, CaptureLines, ad)
	if err != nil {
		return nil, err
	}
	if ad.Detect(agent.NewScreen(rd.Lines)).State != agent.StateAsking {
		return nil, nil
	}
	form := ReadForm(ad, rd, p.AgentPID)
	bound := cardview.BindForm(ad, form)
	c := cardview.RawCard(bound, rd.Lines)
	if c == nil {
		c = cardview.OffscreenCard(bound, rd.Lines)
	}
	if c == nil {
		return nil, nil
	}
	card := cardview.WithForm(*c, form, rd.Native)
	if cardview.Undetermined(card, form) {
		card = cardview.Blocked(card)
	}
	return cardview.Limit(card), nil
}

// ReadForm は質問カードが出ているペインの、質問フォームの全問を返す（Issue #185）。読めなければ nil。
// tern の画面（rd.Native）は組み立てたときに読んだ rd.Form、普通の画面は ad が agent.AskForm なら pid（エージェントのプロセス）の会話の記録から読む。
func ReadForm(ad agent.Adapter, rd Reading, pid int) []agent.FormQuestion {
	if rd.Native {
		return rd.Form
	}
	if af, ok := ad.(agent.AskForm); ok && pid != 0 {
		if qs, ok := af.AskForm(pid); ok {
			return qs
		}
	}
	return nil
}
