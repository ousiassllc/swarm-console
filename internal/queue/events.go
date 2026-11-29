package queue

import (
	"log/slog"
	"time"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Event は流れ始め（queue.started）・failed（queue.failed）のときに出す通知の中身。
// 依頼の識別（queue_id・repo・skill・issues か pr・title）とペインだけを持つ。comment・task・note は載せない
// （webhook に載るので。NFR-SEC-18）。
type Event struct {
	QueueID   string
	Session   string
	Pane      string // 予約したペインの位置（接頭辞つき）
	PaneLocal string // セッション内の位置（接頭辞なし。webhook の pane）
	PaneID    string // tmux のペイン ID（%12）
	Repo      string
	Skill     string
	Issues    []int
	PR        int
	Title     string
	Reason    string // failed のときだけ。固定の理由コード（not_accepted・close_failed・interrupted、送信のエラーコード）
	// ReportArchive・NoteArchive は closed（自動クローズ）のときだけ。閉じる前に控えを置いたパス（サーバーが組み立てたものだけ。中身は載せない）。
	// メモが無かったときの NoteArchive は ""。
	ReportArchive string
	NoteArchive   string
	At            time.Time
}

func eventOf(e *Entry, ref pane.Ref, at time.Time) Event {
	local := ref.Local
	if local == "" {
		local = e.PaneLocal
	}
	return Event{
		QueueID: e.ID, Session: e.Session, Pane: ref.Pos, PaneLocal: local, PaneID: ref.ID,
		Repo: e.Repo, Skill: e.Skill, Issues: append([]int(nil), e.Issues...), PR: e.PR, Title: e.Title, At: at,
	}
}

// EventSink は Scheduler が状態を切り替えたときに呼ぶ通知の出口。呼び出しはロックの外で行う。
type EventSink interface {
	Started(Event) // 予約して送り始めた（starting になった）
	Failed(Event)  // failed になった
	Closed(Event)  // 完了とみなして自動クローズした（ペインを閉じた）
}

// Sinks は複数の出口へ順に通知する EventSink。
func Sinks(sinks ...EventSink) EventSink { return multiSink(sinks) }

type multiSink []EventSink

func (m multiSink) Started(e Event) {
	for _, s := range m {
		s.Started(e)
	}
}

func (m multiSink) Failed(e Event) {
	for _, s := range m {
		s.Failed(e)
	}
}

func (m multiSink) Closed(e Event) {
	for _, s := range m {
		s.Closed(e)
	}
}

// LogSink は通知をログに出す EventSink。webhook が無効でも、順番待ちの動きはログに残る。
type LogSink struct{ Logger *slog.Logger }

// Started は queue.started をログに出す。
func (l LogSink) Started(e Event) {
	l.Logger.Info("queue.started", "queue_id", e.QueueID, "pane", e.Pane)
}

// Failed は queue.failed をログに出す。
func (l LogSink) Failed(e Event) {
	l.Logger.Warn("queue.failed", "queue_id", e.QueueID, "pane", e.Pane, "reason", e.Reason)
}

// Closed は queue.closed をログに出す（パスだけ。中身は出さない）。
func (l LogSink) Closed(e Event) {
	l.Logger.Info("queue.closed", "queue_id", e.QueueID, "pane", e.Pane, "report_archive", e.ReportArchive, "note_archive", e.NoteArchive)
}
