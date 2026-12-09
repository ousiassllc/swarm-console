package queue

import (
	"slices"
	"time"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

const (
	// closeOwner は、自動クローズが閉じている間のペインの予約の持ち主の印（queue_id でも dispatchOwner でもない）。
	closeOwner = "\x00auto-close"
	// stateClosing は、閉じている最中のペインへ dispatch したときの invalid_state の details.state。
	stateClosing = "closing"
)

// Target は自動クローズの対象（dispatch_task が受理して、ペインが idle に戻った依頼。autoclose: false・設定で外したペインは除く。手で流した dispatch は対象にしない）。
type Target struct {
	QueueID    string
	NotifyID   string // 依頼の通知先 ID（空ならデフォルトの送り先。Issue #195）
	Session    string
	Pane       string // tmux のペイン ID（%12）
	PanePos    string // 受理したときの位置（接頭辞つき）。最終報告のファイル名は、依頼の指示文に書いたこの位置から決まる
	AcceptedAt time.Time
	Key        string

	// 依頼の識別（pane.idle_report に載せる）。
	Repo   string
	Skill  string
	Issues []int
	PR     int
	Title  string

	// ServerStart・AgentPID は idle に戻った時点の tmux サーバーの起動時刻とエージェントの pid。いまのペインと違えば別のペイン。
	ServerStart string
	AgentPID    int
	TimedOut    bool // wait_timeout の通知を出したあと
}

func (c closable) target() Target {
	return Target{
		QueueID: c.QueueID, NotifyID: c.NotifyID, Session: c.Session, Pane: c.Pane, PanePos: c.PanePos, AcceptedAt: c.AcceptedAt, Key: c.Key,
		Repo: c.Repo, Skill: c.Skill, Issues: slices.Clone(c.Issues), PR: c.PR, Title: c.Title,
		ServerStart: c.ServerStart, AgentPID: c.AgentPID, TimedOut: c.TimedOut,
	}
}

// Targets は snap のうえでの自動クローズの対象を返す。受理したペインが idle に戻っていれば、ここで対象に移る
// （ペインが空いたことを、まず知るための入口。Claimable と同じ）。
func (s *Scheduler) Targets(snap *pane.Snapshot) []Target {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	out := make([]Target, len(s.closable))
	for i, c := range s.closable {
		out[i] = c.target()
	}
	return out
}

// BeginClose は t のペインを、閉じている間だけ予約する（空き→予約中の 1 つのロック。順番待ちの予約・dispatch の Guard と同じ集合）。
// t が対象から外れていた（新しい依頼が受理された）・ペインがすでに予約中なら ok は false で、何もしない。
// 返す release は閉じ終わったあとに必ず呼ぶ（何度呼んでもよい。予約が解けるので、次の待ちを流せるよう Wake も出す）。
func (s *Scheduler) BeginClose(t Target) (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasClosableLocked(t) {
		return nil, false
	}
	if _, busy := s.reserved[t.Pane]; busy {
		return nil, false
	}
	s.reserved[t.Pane] = closeOwner
	released := false
	return func() {
		s.mu.Lock()
		if !released {
			released = true
			if s.reserved[t.Pane] == closeOwner {
				delete(s.reserved, t.Pane)
			}
		}
		s.mu.Unlock()
		s.kick()
	}, true
}

func (s *Scheduler) hasClosableLocked(t Target) bool {
	for _, c := range s.closable {
		if c.Pane == t.Pane && c.QueueID == t.QueueID && c.AcceptedAt.Equal(t.AcceptedAt) {
			return true
		}
	}
	return false
}

// Settle は t のペインについて閉じるかどうかを決め終えた（閉じた・閉じないと決めた）ので、自動クローズの対象から外す。
// 閉じないと決めたペインは、次に受理されるまで対象に戻らない。すでに外れていた（通知は FlushHeldReports が出す）なら ok は false。
// afterTimeout は外した時点の対象の TimedOut（Targets の写しは古いことがあるので、ロックの中の今の値）。
func (s *Scheduler) Settle(t Target) (afterTimeout, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.closable {
		if c.Pane == t.Pane && c.QueueID == t.QueueID && c.AcceptedAt.Equal(t.AcceptedAt) {
			afterTimeout, ok = c.TimedOut, true
			break
		}
	}
	if !ok {
		return false, false
	}
	s.closable = slices.DeleteFunc(s.closable, func(c closable) bool { return c.Pane == t.Pane })
	s.saveBestEffortLocked()
	return afterTimeout, true
}
