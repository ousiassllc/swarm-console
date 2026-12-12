package queue

import (
	"slices"
	"strings"
	"time"

	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// IsSweepSkill は skill がスイープ系（issue-sweep・refine-sweep）か。メインのリポジトリの .sweep/lock で、同じリポジトリに 1 本しか動けない（Issue #199）。
func IsSweepSkill(skill string) bool { return skill == "issue-sweep" || skill == "refine-sweep" }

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

// Ref は依頼 1 件の識別と作業フォルダ（sweep_status が .sweep/ を探す）。Accepted は受理した時刻（受理前の waiting・starting・failed はゼロ）。
type Ref struct {
	QueueID, Session, Repo, Skill, Cwd string // Cwd は古い記録では ""
	Accepted                           time.Time
}

// Lookup は queue_id の依頼を引く。順番待ち・starting・failed に加えて、受理済みで作業中のもの・idle に戻って閉じる前のものも引ける。
// 見えない（無い・session が許可外・閉じたあと）ときは not_found。読むだけで、queue.json は書かない。
func (s *Scheduler) Lookup(id string, visible func(session string) bool) (Ref, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	if e, _ := s.entryLocked(id); e != nil && visible(e.Session) {
		return Ref{QueueID: e.ID, Session: e.Session, Repo: e.Repo, Skill: e.Skill, Cwd: e.Cwd}, nil
	}
	as := slices.Clone(s.active)
	for _, c := range s.closable {
		as = append(as, c.active)
	}
	if i := slices.IndexFunc(as, func(a active) bool { return a.QueueID == id && visible(a.Session) }); i >= 0 {
		a := as[i]
		return Ref{a.QueueID, a.Session, a.Repo, a.Skill, a.Cwd, a.AcceptedAt}, nil
	}
	return Ref{}, apperr.New(apperr.NotFound, "field", "queue_id")
}
