package ops

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// enterRetryStep は Enter を送ってから、効かなかったと見て Enter を送り直すまでの間隔（Issue #101）。
const enterRetryStep = 2 * time.Second

// escapeLog は send_escape が自動で残すログ（FR-NOTE-10）。
const escapeLog = "Esc を送った（中断）"

// builtinCheckText は pane.Deps.CheckText が無いときの簡易検査。許可する制御文字は \n・\t だけ（P-13）。
func builtinCheckText(text string) error {
	if utf8.RuneCountInString(text) > config.MaxTextRunes {
		return apperr.New(apperr.TextTooLong)
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return apperr.New(apperr.ForbiddenControlChar)
		}
	}
	return nil
}

func (o *Operator) checkText(text string) error {
	if o.deps.CheckText != nil {
		return o.deps.CheckText(text)
	}
	return builtinCheckText(text)
}

// checkBody は貼り付ける本文を検査する。空は invalid_args。
func (o *Operator) checkBody(text string) error {
	if strings.TrimSpace(text) == "" {
		return apperr.New(apperr.InvalidArgs, "field", "text")
	}
	return o.checkText(text)
}

// SendText は text を貼り付けて Enter を送る（P-09: idle・working・stalled のみ）。
// すでに working・stalled のペインへ送ったときは、受理（もともと working なので、画面だけでは受け取ったか分からない）のあと、
// エージェントの会話の記録で、指示が実行されたか・無視されたか・確かめられなかったかを返す（Issue #120。decisions.md P-109）。
// 実行されたと分かれば、画面で受理を確かめられなくても ok・accepted は true にする。
// ペインの排他は貼り付けと受理の確認までで、反応の待ち（最長 30 秒）の前に外す（待つ間も send_escape など同じペインへの操作を詰まらせない）。
func (o *Operator) SendText(ctx context.Context, ref pane.Ref, text string) (pane.SendResult, error) {
	if err := o.checkBody(text); err != nil {
		return pane.SendResult{}, err
	}
	res, p, ad, start, err := o.pasteLocked(ctx, ref, text)
	if err != nil {
		return pane.SendResult{}, err
	}
	if p.State == agent.StateWorking || p.State == agent.StateStalled {
		if res.Reaction, res.ReactionBasis, err = o.awaitReaction(ctx, p, ad, text, start); err != nil {
			return pane.SendResult{}, err
		}
		// 会話の記録にユーザーの指示として入り応答もあったなら、画面が受理を映していなくても受け取っている
		// （画面の描き直しが止まった omp は作業中でも idle と読める。Issue #113）。Unaccepted は消さない（画面はまだ当てにならない）。
		if res.Reaction == agent.ReactionActed {
			res.OK, res.Accepted, res.Unknown = true, true, false
		}
	}
	res.State = o.stateOf(ctx, p.ID)
	return res, nil
}

// pasteLocked は排他を取って貼り付けと受理の確認までを行う。返す p は送る前のペインの状態、start は貼る前の時刻。
// 貼り付けに至らなかったとき（sent=false）は反応を待たないよう、p.State を unknown にして返す。
func (o *Operator) pasteLocked(ctx context.Context, ref pane.Ref, text string) (res pane.SendResult, p pane.PaneState, ad agent.Adapter, start time.Time, err error) {
	unlock, p, err := o.begin(ctx, ref, true)
	if err != nil {
		return res, p, nil, start, err
	}
	defer unlock()
	if err := allow(p, agent.StateIdle, agent.StateWorking, agent.StateStalled); err != nil {
		return res, p, nil, start, err
	}
	if ad, err = o.adapterFor(p); err != nil {
		return res, p, nil, start, err
	}
	if p.State == agent.StateIdle {
		if err := o.clearDraft(ctx, p, ad); err != nil {
			return res, p, nil, start, err
		}
	}
	start = o.deps.Clock.Now()
	d, err := o.pasteAndAccept(ctx, p.ID, ad, p.AgentPID, text, p.State, o.deps.Cfg.AcceptTimeout, false)
	if err != nil {
		return res, p, nil, start, err
	}
	res = pane.SendResult{OK: d.accepted, Accepted: d.accepted, Unknown: d.unknown, Chars: utf8.RuneCountInString(text)}
	if !d.sent {
		p.State = agent.StateUnknown
	}
	return res, p, ad, start, nil
}
