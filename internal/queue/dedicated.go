package queue

import (
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue/dedicatedpane"
)

// SetDedicated は p のペインを専用にする（on）か外す（!on）。変わらなければ保存せず、保存に失敗したら変えなかったことにする（Issue #234）。
// 専用のペインは流す先に選ばず（freePaneLocked）、自動クローズの対象にもしない（対象だったものはここで外し、あとから対象になるものは pruneClosableLocked が外す）。動いている依頼は止めない。外したら待ちを流せるよう kick する。
func (s *Scheduler) SetDedicated(p *pane.PaneState, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, changed := s.dedicated.Set(p.Session, p.LocalPos(), on)
	if !changed {
		return nil
	}
	prev := s.dedicated
	s.dedicated = next
	if err := s.saveLocked(); err != nil {
		s.dedicated = prev
		return err
	}
	if on && s.reserved[p.ID] != closeOwner && s.dropClosableLocked(p.ID) {
		s.saveBestEffortLocked() // 専用にしたペインは、いまの対象から外す（Closer が取った古い対象は BeginClose が断る）。閉じている最中は止めない
	}
	s.kick()
	return nil
}

// Dedicated は専用のペインの一覧（panes_status の reserved に使う。読むだけ）。
func (s *Scheduler) Dedicated() dedicatedpane.Records {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dedicated
}
