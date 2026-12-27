// Package queuehook は、順番待ちの流れ始め（queue.started）・failed（queue.failed）と、自動クローズの対象のペインについて閉じるかどうかを
// 決めたあとの pane.idle_report（Issue #180 仕様 4）を webhook に載せる（Issue #177・#180。FR-STATE-14〜16。P-128・P-129）。
// 送る道は pane.idle_report・pane.asking と同じ（webhook.Notifier の outbox・台帳・署名・再送）で、ここは本文を作って入れるだけ。
// queue.started・queue.failed の本文は queue_id・位置・repo・skill・issues か pr・title・固定の理由コード・時刻だけ。comment・task・note・最終報告の中身・head・cwd は載せない（NFR-SEC-18）。
// pane.idle_report は webhook.Payload と同じ形（要点の summary と控えのパス。最終報告の本文は載せない）。
package queuehook

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strconv"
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
	Issues  []int  `json:"issues"` // issues の無い依頼（merge-closeout・comment だけの bug-fix-wt など）は []
	PR      int    `json:"pr"`     // merge-closeout・pr-flow・resolve-conflicts 以外は 0
	Title   string `json:"title"`
	// Reason は queue.failed の固定の理由コード（not_accepted・close_failed・interrupted、送信のエラーコード）。queue.started は ""。
	Reason string `json:"reason"`
	At     string `json:"at"` // 流れ始めた・failed になった時刻（RFC3339・UTC）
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

// idleReportEventID は自動クローズの判定の pane.idle_report の event_id。同じペイン・同じ受理で変わらない（受理ごとに 1 件）。
// wait_timeout の通知を出したあとに自動クローズが決めた通知（r.AfterTimeout）は、受け手が捨てないよう別の値にする。
func idleReportEventID(r queue.Report) string {
	kind := "\x00autoclose\x00"
	if r.AfterTimeout {
		kind = "\x00autoclose_after_timeout\x00"
	}
	sum := sha256.Sum256([]byte(webhook.EventPaneIdleReport + kind + r.Session + "\x00" + r.PaneID + "\x00" + strconv.FormatInt(r.AcceptedAt.UnixNano(), 10)))
	return "evt_" + hex.EncodeToString(sum[:16])
}

func newIdleReport(r queue.Report) webhook.Payload {
	return webhook.Payload{
		Event: webhook.EventPaneIdleReport, EventID: idleReportEventID(r), Session: r.Session, Pane: r.PaneLocal, PaneID: r.PaneID,
		Note: webhook.NoteOf(r.Note), ReportPath: r.ReportPath, Summary: r.Summary,
		StateChangedAt: r.IdleSince.UTC().Format(time.RFC3339),
		QueueID:        r.QueueID, Status: r.Summary.Status, Closed: r.Closed, CloseReason: r.CloseReason,
		ReportArchive: r.ReportArchive, NoteArchive: r.NoteArchive, NoteArchived: r.NoteArchived, HeldSummary: r.HeldSummary,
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

// IdleReport は自動クローズの判定を pane.idle_report として入れる（ペインごと・受理ごとに 1 件）。
func (s *Sink) IdleReport(r queue.Report) {
	pl := newIdleReport(r)
	s.enqueueBody(r.Session, r.NotifyID, pl.EventID, pl)
}

func (s *Sink) enqueue(event string, e queue.Event) {
	pl := newPayload(event, e)
	s.enqueueBody(e.Session, e.NotifyID, pl.EventID, pl)
}

// enqueueBody は本文を outbox に入れる。notifyID は依頼の通知先 ID（空なら [webhook]・セッションの表の送り先）。
func (s *Sink) enqueueBody(session, notifyID, eventID string, pl any) {
	body, err := json.Marshal(pl)
	if err != nil {
		s.log.Error("webhook の本文を作れませんでした", "event_id", eventID)
		return
	}
	s.n.Enqueue(session, notifyID, eventID, body)
}
