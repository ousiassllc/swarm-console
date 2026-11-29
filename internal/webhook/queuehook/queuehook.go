// Package queuehook は、順番待ちの流れ始め（queue.started）・failed（queue.failed）と、完了したペインの自動クローズ（queue.closed）を webhook に載せる（Issue #177。FR-STATE-14〜16。P-128・P-129）。
// 送る道は pane.idle_report・pane.asking と同じ（webhook.Notifier の outbox・台帳・署名・再送）で、ここは本文を作って入れるだけ。
// 本文は queue_id・位置・repo・skill・issues か pr・title・固定の理由コード・時刻だけ（queue.closed は、これに控えのパス 2 つ）。comment・task・note・最終報告の中身・head・cwd は載せない（NFR-SEC-18）。
package queuehook

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// イベント種別。
const (
	// EventStarted は dispatch_task の順番待ちの依頼が流れ始めた（ペインを予約して送り始めた）こと。依頼（queue_id）につき 1 件。
	EventStarted = "queue.started"
	// EventFailed は依頼が failed になったこと。依頼（queue_id）につき 1 件。
	EventFailed = "queue.failed"
	// EventClosed は完了とみなしたペインを自動クローズしたこと（FR-DIS-20）。依頼（queue_id）につき 1 件。
	EventClosed = "queue.closed"
)

// Payload は queue.started・queue.failed の POST 本文。同じイベントの再送では、本文は 1 バイトも変わらない。
type Payload struct {
	Event   string `json:"event"`
	EventID string `json:"event_id"` // 同じ queue_id・同じイベントで同じ値。受け手が重複を見分ける
	Session string `json:"session"`
	Pane    string `json:"pane"`    // セッション内の位置（T1 など。固定名があればそれ）
	PaneID  string `json:"pane_id"` // tmux のペイン ID（%12）
	QueueID string `json:"queue_id"`
	Repo    string `json:"repo"`
	Skill   string `json:"skill"`
	Issues  []int  `json:"issues"` // merge-closeout のときは []
	PR      int    `json:"pr"`     // merge-closeout 以外は 0
	Title   string `json:"title"`
	// Reason は queue.failed の固定の理由コード（not_accepted・close_failed・interrupted、送信のエラーコード）。queue.started は ""。
	Reason string `json:"reason"`
	At     string `json:"at"` // 流れ始めた・failed になった時刻（RFC3339・UTC）
}

// ClosedPayload は queue.closed の POST 本文。同じイベントの再送では、本文は 1 バイトも変わらない。
// 最終報告・メモの中身は載せない。載せるのは、閉じる前に控えを置いたパス（サーバーが組み立てたものだけ）。
type ClosedPayload struct {
	Event   string `json:"event"`
	EventID string `json:"event_id"` // 同じ queue_id で同じ値。受け手が重複を見分ける
	Session string `json:"session"`
	Pane    string `json:"pane"`    // セッション内の位置（T1 など。固定名があればそれ）
	PaneID  string `json:"pane_id"` // tmux のペイン ID（%12）
	QueueID string `json:"queue_id"`
	Repo    string `json:"repo"`
	Skill   string `json:"skill"`
	Issues  []int  `json:"issues"` // merge-closeout のときは []
	PR      int    `json:"pr"`     // merge-closeout 以外は 0
	Title   string `json:"title"`
	// ReportArchive は最終報告の控え（<report_dir>/archive/<位置>-<unix 秒>.md）のパス。NoteArchive はメモの控え（同じ名前の .note.json）で、メモが無かったときは ""。
	ReportArchive string `json:"report_archive"`
	NoteArchive   string `json:"note_archive"`
	At            string `json:"at"` // 閉じた時刻（RFC3339・UTC）
}

// EventID は同じ queue_id の同じイベントで変わらない ID。再び流れ始めても（再起動で waiting に戻った依頼など）同じ値になり、受け手が捨てる。
func EventID(event, queueID string) string {
	sum := sha256.Sum256([]byte(event + "\x00" + queueID))
	return "evt_" + hex.EncodeToString(sum[:16])
}

func newPayload(event string, e queue.Event) Payload {
	issues := e.Issues
	if issues == nil {
		issues = []int{}
	}
	return Payload{
		Event: event, EventID: EventID(event, e.QueueID), Session: e.Session, Pane: e.PaneLocal, PaneID: e.PaneID,
		QueueID: e.QueueID, Repo: e.Repo, Skill: e.Skill, Issues: issues, PR: e.PR, Title: e.Title, Reason: e.Reason,
		At: e.At.UTC().Format(time.RFC3339),
	}
}

func newClosedPayload(e queue.Event) ClosedPayload {
	issues := e.Issues
	if issues == nil {
		issues = []int{}
	}
	return ClosedPayload{
		Event: EventClosed, EventID: EventID(EventClosed, e.QueueID), Session: e.Session, Pane: e.PaneLocal, PaneID: e.PaneID,
		QueueID: e.QueueID, Repo: e.Repo, Skill: e.Skill, Issues: issues, PR: e.PR, Title: e.Title,
		ReportArchive: e.ReportArchive, NoteArchive: e.NoteArchive, At: e.At.UTC().Format(time.RFC3339),
	}
}

// Sink は queue.EventSink。Notifier の outbox に件を入れる。
type Sink struct {
	n   *webhook.Notifier
	log *slog.Logger
}

var _ queue.EventSink = (*Sink)(nil)

// New は n に queue.started・queue.failed を入れる Sink を作る。
func New(n *webhook.Notifier, logger *slog.Logger) *Sink {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Sink{n: n, log: logger}
}

// Started は流れ始めを queue.started として入れる。
func (s *Sink) Started(e queue.Event) { s.enqueue(EventStarted, e) }

// Failed は failed を queue.failed として入れる。
func (s *Sink) Failed(e queue.Event) { s.enqueue(EventFailed, e) }

// Closed は自動クローズを queue.closed として入れる。
func (s *Sink) Closed(e queue.Event) {
	pl := newClosedPayload(e)
	s.enqueueBody(e.Session, pl.EventID, pl)
}

func (s *Sink) enqueue(event string, e queue.Event) {
	pl := newPayload(event, e)
	s.enqueueBody(e.Session, pl.EventID, pl)
}

func (s *Sink) enqueueBody(session, eventID string, pl any) {
	body, err := json.Marshal(pl)
	if err != nil {
		s.log.Error("webhook の本文を作れませんでした", "event_id", eventID)
		return
	}
	s.n.Enqueue(session, eventID, body)
}
