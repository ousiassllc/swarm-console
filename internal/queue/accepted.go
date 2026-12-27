package queue

import (
	"encoding/json"
	"slices"
	"time"
)

// noted は、dispatch_task に note を渡した依頼（Entry.NoteGiven）の受理済みの記録だけが持つ、queue_get・queue_list の accepted に要る項目。
type noted struct {
	QueuedAt time.Time                  `json:"queued_at"`
	PRs      []int                      `json:"prs,omitempty"`
	Head     string                     `json:"head,omitempty"`
	Note     map[string]json.RawMessage `json:"note"`
}

// Accepted は受理済みで作業中の依頼のうち、note を渡したもの。Pane は受理したペインの位置。
type Accepted struct {
	QueueID, Session, Repo, Skill, Title, Pane string
	Issues                                     []int
	PR                                         int
	PRs                                        []int
	Head                                       string
	QueuedAt                                   time.Time
	Note                                       map[string]json.RawMessage
}

// ListWithAccepted は List の一覧と、note を渡して受理され作業中の依頼（受理した順）を、同じ時点で返す
// （送信中の依頼が両方に出たり、どちらにも出なかったりしない）。読むだけで、queue.json は書かない。
func (s *Scheduler) ListWithAccepted(visible func(session string) bool) ([]Listed, []Accepted) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked(visible), s.acceptedLocked(visible)
}

// GetAccepted は note を渡して受理され作業中の queue_id の 1 件。見えない（無い・session が許可外・作業が終わって記録を外した）ときは false。
func (s *Scheduler) GetAccepted(id string, visible func(session string) bool) (Accepted, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.acceptedLocked(visible) {
		if a.QueueID == id {
			return a, true
		}
	}
	return Accepted{}, false
}

func (s *Scheduler) acceptedLocked(visible func(session string) bool) []Accepted {
	var out []Accepted
	for _, a := range s.active {
		if a.Noted == nil || !visible(a.Session) {
			continue
		}
		out = append(out, Accepted{
			QueueID: a.QueueID, Session: a.Session, Repo: a.Repo, Skill: a.Skill, Title: a.Title, Pane: a.PanePos,
			Issues: slices.Clone(a.Issues), PR: a.PR, PRs: slices.Clone(a.Noted.PRs), Head: a.Noted.Head,
			QueuedAt: a.Noted.QueuedAt, Note: cloneNote(a.Noted.Note),
		})
	}
	return out
}

// cloneNote はメモの項目を深く写す（nil は nil）。
func cloneNote(note map[string]json.RawMessage) map[string]json.RawMessage {
	if note == nil {
		return nil
	}
	c := make(map[string]json.RawMessage, len(note))
	for k, v := range note {
		c[k] = slices.Clone(v)
	}
	return c
}
