package queue

import (
	"slices"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// スイープ系のスキル。メインのリポジトリの .sweep/lock で、同じリポジトリに 1 本しか動けない（Issue #199）。
const (
	SkillIssueSweep  = "issue-sweep"
	SkillRefineSweep = "refine-sweep"
)

// IsSweepSkill は skill がスイープ系（issue-sweep・refine-sweep）か。
func IsSweepSkill(skill string) bool { return skill == SkillIssueSweep || skill == SkillRefineSweep }

// sweepHolderLocked は e（スイープ系の待ち）を止めている、同じ repo（大文字小文字を区別しない）の先のスイープ系の依頼の queue_id（無ければ ""）。
// 先のスイープは starting か、受理済みで作業中（受理したペインが idle・shell に戻る・消えるまで）。スイープ系でない e は止められない。
func (s *Scheduler) sweepHolderLocked(e *Entry) string {
	if !IsSweepSkill(e.Skill) {
		return ""
	}
	for _, o := range s.entries {
		if o.State == StateStarting && IsSweepSkill(o.Skill) && strings.EqualFold(o.Repo, e.Repo) {
			return o.ID
		}
	}
	for _, a := range s.active {
		if IsSweepSkill(a.Skill) && strings.EqualFold(a.Repo, e.Repo) {
			return a.QueueID
		}
	}
	return ""
}

// Ref は依頼 1 件の識別と作業フォルダ（sweep_status が .sweep/ を探す）。Started は流れ始めた（waiting でない）か。
type Ref struct {
	QueueID, Session, Repo, Skill, Cwd string // Cwd は古い記録では ""
	Started                            bool
}

// Lookup は queue_id の依頼を引く。順番待ち・starting・failed に加えて、受理済みで作業中のもの・idle に戻って閉じる前のものも引ける。
// 見えない（無い・session が許可外・閉じたあと）ときは not_found。読むだけで、queue.json は書かない。
func (s *Scheduler) Lookup(id string, visible func(session string) bool) (Ref, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	if e, _ := s.entryLocked(id); e != nil && visible(e.Session) {
		return Ref{e.ID, e.Session, e.Repo, e.Skill, e.Cwd, e.State != StateWaiting}, nil
	}
	as := slices.Clone(s.active)
	for _, c := range s.closable {
		as = append(as, c.active)
	}
	for _, a := range as {
		if a.QueueID == id && visible(a.Session) {
			return Ref{a.QueueID, a.Session, a.Repo, a.Skill, a.Cwd, true}, nil
		}
	}
	return Ref{}, apperr.New(apperr.NotFound, "field", "queue_id")
}
