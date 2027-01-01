package queue

import (
	"context"
	"errors"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// ErrUnconfirmed は SendFunc が、Enter は送ったが画面が読めず、受理されたか残ったかを決められなかったときに返す（Issue #258）。
// 依頼は受理済みにも failed にもせず、starting のままペインの予約を持ち続け、画面が読めたら確かめ直す（Reconfirm）。
var ErrUnconfirmed = errors.New("queue: 受理を確かめられませんでした")

// unconfirmed は受理を確かめきれていない依頼（サーバーのメモリだけ。再起動したあとは Reconcile が片付ける）。
type unconfirmed struct {
	claim  Claim
	heldAt time.Time // これより前のスナップショットでは決めない
}

// holdUnconfirmed は c を、画面が読めるまで未確認のまま持つ。
func (s *Scheduler) holdUnconfirmed(c Claim) {
	now := s.clk.Now()
	if c.sentAt.IsZero() {
		c.sentAt = now
	}
	s.log.Warn("受理を確かめきれませんでした。画面が読めたら確かめ直します", "queue_id", c.Entry.ID, "pane", c.Ref.Pos)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unconfirmed[c.Ref.ID] = unconfirmed{claim: c, heldAt: now}
}

// acceptUnconfirmedLocked は、ペインが作業中と読めた未確認の依頼を受理済みにする。webhook・自動クローズが同じスナップショットを見る前に決める。
func (s *Scheduler) acceptUnconfirmedLocked(snap *pane.Snapshot) {
	for id, u := range s.unconfirmed {
		if p, ok := snap.Find(id); ok && snap.At.After(u.heldAt) && busyState(p.State) {
			delete(s.unconfirmed, id)
			s.acceptClaimLocked(u.claim)
		}
	}
}

// Reconfirm は snap で idle と読めた未確認の依頼を返す。呼び出し側が Run に渡すと、貼り直さずに確かめ直し、送れていない根拠があれば再送か failed、確かめきれなければ受理済みにする。
// 作業中と読めたものは受理済みに、shell に戻った・消えたものは failed（not_accepted）にする。まだ読めないものは持ち続ける。
func (s *Scheduler) Reconfirm(snap *pane.Snapshot) []Claim {
	s.mu.Lock()
	s.refreshLocked(snap)
	var again, gone []Claim
	for id, u := range s.unconfirmed {
		if !snap.At.After(u.heldAt) || len(snap.Panes) == 0 {
			continue
		}
		p, ok := snap.Find(id)
		switch {
		case !ok || p.State == agent.StateShell:
			gone = append(gone, u.claim)
		case p.State == agent.StateIdle:
			u.claim.Confirm = true
			again = append(again, u.claim)
		default:
			continue
		}
		delete(s.unconfirmed, id)
	}
	s.mu.Unlock()
	for _, c := range gone {
		s.Fail(c, ReasonNotAccepted)
	}
	return again
}

// confirm は未確認だった c を、貼り直さずに確かめる。まだ確かめられなければ、もう一度持つ。送れていない根拠があれば、受理されなかったときと同じく再送する。
// idle でも根拠が無いものは send が accepted を返し、受理済みとして持つ（二重に実行させない。Issue #258）。
func (s *Scheduler) confirm(ctx context.Context, c Claim, send SendFunc, closePane CloseFunc) (bool, error) {
	accepted, err := send(ctx, c)
	switch {
	case err != nil && !WorkingLate(err):
		s.holdUnconfirmed(c)
		return true, nil
	case err != nil || accepted:
		s.markAccepted(c)
		return true, nil
	}
	c.Confirm, c.sentAt = false, time.Time{}
	return s.resend(ctx, c, send, closePane)
}
