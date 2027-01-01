package queue

import (
	"log/slog"
	"slices"
	"time"

	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
)

// Event は流れ始め（queue.started）・failed（queue.failed）のときに出す通知の中身。
// 依頼の識別（queue_id・repo・skill・issues か pr・title）とペインだけを持つ。comment・task・note は載せない
// （webhook に載るので。NFR-SEC-18）。
type Event struct {
	QueueID   string
	NotifyID  string // 依頼の通知先 ID（空ならデフォルトの送り先。Issue #195）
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
	At        time.Time
}

func eventOf(e *Entry, ref pane.Ref, at time.Time) Event {
	local := ref.Local
	if local == "" {
		local = e.PaneLocal
	}
	return Event{
		QueueID: e.ID, NotifyID: e.NotifyID, Session: e.Session, Pane: ref.Pos, PaneLocal: local, PaneID: ref.ID,
		Repo: e.Repo, Skill: e.Skill, Issues: append([]int(nil), e.Issues...), PR: e.PR, Title: e.Title, At: at,
	}
}

const (
	// IdleConfirm は、入力待ち（idle）を 2 回続けて見るときの間（Issue #180 仕様 2。15 秒あけて 2 回）。
	// idle を見始めたスナップショットから数え、ちょうど 15 秒で満たす。その間に idle 以外を見たら数え直す。
	IdleConfirm = 15 * time.Second

	// DefaultHoldLimit は webhook が置いた pane.idle_report を決めるのを待つ上限の既定（[ops] autoclose_hold_limit。Options.HoldLimit が 0 のとき）。過ぎたら閉じずに外し、wait_timeout で出す。
	DefaultHoldLimit = 5 * time.Minute

	// ErrorBackoff は自動クローズ・順番待ちの自動消化が、失敗したあと次の観測まで待つ間（失敗が続いて tmux を叩き続けないため）。
	ErrorBackoff = 5 * time.Second
)

// 自動クローズが閉じた・閉じなかった理由（Report.CloseReason。pane.idle_report の close_reason。固定の語）。
const (
	CloseDone          = "done"                  // 状態: 完了・入力待ちを 2 回・ジョブ無しで、控えを取って閉じた（closed: true はこれだけ）
	CloseStatusPending = "status_pending"        // 状態: 判断待ち。開けたまま
	CloseStatusFailed  = "status_failed"         // 状態: 失敗。開けたまま
	CloseStatusMissing = "status_missing"        // 要点が読めない・状態行が無い
	CloseStatusUnknown = "status_unknown"        // 状態行が固定の 3 つ以外
	CloseUnobservable  = "unobservable"          // 画面のジョブ行を読めないエージェント（omp 以外）
	CloseArchiveReport = "archive_report_failed" // 最終報告の控えが取れなかった
	CloseArchiveNote   = "archive_note_failed"   // メモの控えが取れなかった（メモがあるのに控えが無いときも）
	CloseFailed        = "close_failed"          // pane_close が失敗した
	CloseSuperseded    = "superseded"            // 置いた通知を決める前に対象から外れた（次の依頼・手の dispatch・shell・消えた・別のペイン。動き出しただけでは出さない）。開けたまま
	CloseWaitTimeout   = "wait_timeout"          // 置いた通知を保留の上限（Options.HoldLimit）たっても決められない（ジョブ行が残る・idle が続かない）。通知だけ出し、対象には残す
)

// Report は自動クローズの対象のペインについて、閉じるかどうかを決めたあとに 1 回だけ出す通知（pane.idle_report。Issue #180 仕様 4）。
// 最終報告の本文は持たない（要点の summary とパスだけ）。
type Report struct {
	Event                             // 依頼の識別とペイン（Reason・At は使わない。At は決めた時刻）
	AcceptedAt  time.Time             // 受理した時刻（通知の event_id に混ぜる）
	IdleSince   time.Time             // 入力待ちを見始めた時刻（state_changed_at）
	Closed      bool                  // 閉じたか
	CloseReason string                // Close… の固定の語
	Summary     reportsummary.Summary // 最終報告の「## 要点」（各値 1,000 字まで）
	ReportPath  string                // 最終報告のパス
	Note        *notes.Summary        // メモの要約（無ければ nil）
	// ReportArchive・NoteArchive は閉じる前に控えを置いたパス（サーバーが組み立てたものだけ）。閉じなかったとき・メモが無いときは ""。
	ReportArchive string
	NoteArchive   string
	// NoteArchived は pane_close の note_archived と同じ意味（閉じたときの pane_close が、メモを履歴へ移したか）。
	// 閉じなかったとき・メモが無いとき・履歴へ移せなかったときは false（Issue #183）。
	NoteArchived bool
	HeldSummary  *reportsummary.Summary // superseded のときだけ、置いたときの要点（そのとき Summary は状態 superseded の空の要点。完了と読めない）
	AfterTimeout bool                   // wait_timeout の通知を出したあとの通知（event_id を変える）
}

// HeldReport は webhook が置いた pane.idle_report の中身。決める前に外れたら、これで出す（最終報告は次の dispatch で移るので、置いた時点の要点を持つ）。
type HeldReport struct {
	IdleSince  time.Time             `json:"idle_since"`
	ReportPath string                `json:"report_path"`
	Summary    reportsummary.Summary `json:"summary"`
	HeldAt     time.Time             `json:"held_at"` // 置いたスナップショットの時刻（保留の上限の起点。動き出して idle に戻ったら数え直す）
	PaneLocal  string                `json:"pane_local"`
	Note       *notes.Summary        `json:"note,omitempty"`
}

// pendingReport は対象から外れた、置いていた通知の出す待ち（FlushHeldReports が出す）。
type pendingReport struct {
	closable
	Reason    string    `json:"reason"`
	DroppedAt time.Time `json:"dropped_at"`
}

func (p *pendingReport) report() Report {
	h := p.Held
	r := Report{Event: Event{QueueID: p.QueueID, NotifyID: p.NotifyID, Session: p.Session, Pane: p.PanePos, PaneLocal: h.PaneLocal, PaneID: p.Pane, Repo: p.Repo,
		Skill: p.Skill, Issues: slices.Clone(p.Issues), PR: p.PR, Title: p.Title, At: p.DroppedAt}, AcceptedAt: p.AcceptedAt,
		IdleSince: h.IdleSince, CloseReason: p.Reason, Summary: h.Summary, ReportPath: h.ReportPath, Note: h.Note}
	if p.Reason == CloseSuperseded { // 置いたときの「完了」はもう言えない。要点は HeldSummary に分ける
		held := h.Summary
		r.Summary, r.HeldSummary = reportsummary.Summary{OK: true, Status: CloseSuperseded}, &held
	}
	return r
}

// EventSink は Scheduler が状態を切り替えたときに呼ぶ通知の出口。呼び出しはロックの外で行う。
type EventSink interface {
	Started(Event)     // 予約して送り始めた（starting になった）
	Failed(Event)      // failed になった
	IdleReport(Report) // 自動クローズの対象のペインについて、閉じるかどうかを決めた（閉じた・閉じなかった）
}

// Sinks は複数の出口へ順に通知する EventSink。
func Sinks(sinks ...EventSink) EventSink { return multiSink(sinks) }

type multiSink []EventSink

func (m multiSink) Started(e Event) { m.each(func(s EventSink) { s.Started(e) }) }

func (m multiSink) Failed(e Event) { m.each(func(s EventSink) { s.Failed(e) }) }

func (m multiSink) IdleReport(r Report) { m.each(func(s EventSink) { s.IdleReport(r) }) }

func (m multiSink) each(f func(EventSink)) {
	for _, s := range m {
		f(s)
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

// IdleReport は自動クローズの判定をログに出す（パスと固定の語だけ。最終報告・メモの中身・状態行の文は出さない）。
func (l LogSink) IdleReport(r Report) {
	l.Logger.Info("自動クローズの判定", "queue_id", r.QueueID, "pane", r.Pane, "closed", r.Closed, "reason", r.CloseReason,
		"report_archive", r.ReportArchive, "note_archive", r.NoteArchive, "note_archived", r.NoteArchived)
}
