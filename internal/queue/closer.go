package queue

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

const (
	// IdleWindow は、ペインが idle のまま続いたとき完了とみなす時間（Issue #177 決定事項 7。5 分に固定。設定値にしない）。
	// ちょうど 5 分で満たす。ログがこの間止まっていることにも使う。
	IdleWindow = 5 * time.Minute

	// CloseRetryBase は、控えや close に失敗したあと、最初に試し直すまでの間。失敗のたびに倍にして CloseRetryMax まで広げる。
	CloseRetryBase = time.Minute
	// CloseRetryMax は、失敗が続いたときの試し直しの間の上限。
	CloseRetryMax = 30 * time.Minute
	// CloseMaxFailures は、控えや close の失敗がこの回数続いたら、そのペインはあきらめる（サーバーを起動し直すか、新しく受理されるまで試さない）。
	CloseMaxFailures = 5

	// judgeInterval は、4 条件のうち 5 分 idle 以外を満たさなかったとき、次に確かめ直すまでの間（ログ・記録・画面を、スナップショットのたびに読まない）。
	judgeInterval = 30 * time.Second

	// jobScreenLines はバックグラウンドのジョブの表示を探す、画面の下からの行数。
	jobScreenLines = 60
)

// 自動クローズしなかった理由（ログの reason）。完了の 4 条件のどれが満たされなかったか（P-129 の表）。
const (
	whyNotIdle       = "not_idle"              // (4) 質問中（asking）・止まっている（stalled）・unknown など、idle でない
	whyUnverified    = "unverified_pane"       // 別のペインかもしれない（tmux サーバー・エージェントの pid が受理後と違う・分からない）
	whyReportStale   = "report_not_updated"    // (2) 受理のあとに最終報告が更新されていない（無い・リンク・通常ファイルでない）
	whyUnobservable  = "unobservable"          // (3) エージェントのログ・記録・画面を読む手段が無い
	whyLogUnreadable = "log_unobservable"      // (3) ログに作業の行が読めない
	whyLogActive     = "log_active"            // (3) ログが 5 分以内に動いた
	whyTurnRunning   = "turn_running"          // (3) 会話の記録の最後が番の途中（ツールの実行中を含む）
	whyTurnUnread    = "transcript_unreadable" // (3) 会話の記録が読めない
	whyJobs          = "background_jobs"       // (3) バックグラウンドのジョブが動いている
	whyScreen        = "screen_unreadable"     // (3) 画面を読めない
	whyErrored       = "errored"               // (4) 会話の記録の最後が中断・失敗（正常な最終の応答でない）
)

// 自動クローズに失敗した理由（ログの reason。ペインのメモのログにも出す固定の文）。
const (
	reasonArchiveReport = "archive_report_failed"
	reasonArchiveNote   = "archive_note_failed"
	reasonCloseFailed   = "close_failed"
	reasonRefresh       = "refresh_failed"
)

// NoteSource は自動クローズが使うメモ側の口（notes.Store のうち使う部分）。
type NoteSource interface {
	Get(paneID string) (*notes.Note, bool)
	// Log は note_log と同じ検証で 1 行足す（閉じられなかった理由を、ペインのメモのログに残す）。
	Log(ctx context.Context, paneID, text string) (int, error)
}

// CloserOptions は NewCloser の設定。
type CloserOptions struct {
	Scheduler *Scheduler               // 必須
	Panes     pane.Registry            // 必須
	Adapters  map[string]agent.Adapter // 必須。完了の判定に使うログ・記録・画面のプローブ（アダプタ名 → アダプタ）
	ReportDir string                   // 必須。最終報告（reports/<位置>.md）と archive/ の置き場
	Notes     NoteSource               // 必須
	Close     CloseFunc                // 必須。ClosePane
	Archiver  Archiver                 // nil なら FileArchiver{ReportDir}
	Lstat     func(string) (fs.FileInfo, error)
	Logger    *slog.Logger
}

// Closer は dispatch_task が受理して完了したペインを自動で閉じる（Issue #177 決定事項 7）。
//
// 完了とみなすのは、次の 4 条件をすべて満たすときだけ。どれか 1 つでも満たさない・観測できないときは、止まっているペインも含め閉じない。
//  1. 5 分 idle（IdleWindow。固定）。idle を見始めたスナップショットから数え、idle でなくなったら（working・asking・stalled・unknown…）数え直す。
//     サーバーを起動し直したときは、最初に idle を見たところから数え直す（早すぎるクローズはデータを失うので、足りない側に倒す）。
//  2. 受理のあとに reports/<位置>.md が更新されている（通常ファイルで、更新時刻が受理より後。リンクは辿らない）。
//  3. omp のログが 5 分以上止まり（WorkProbe）、会話の記録の最後が番の途中でなく（OutcomeProbe）、画面にバックグラウンドのジョブが無い（JobProbe）。
//  4. 質問中（asking）・止まっている（stalled）ではなく、会話の記録の最後がエラー・中断でない。
//
// 閉じる前に最終報告を archive/ にコピーし、メモを archive/ に書き出す（Archiver）。どちらかが失敗したら閉じない。
// 閉じるのは pane_close と同じ経路（CloseFunc。git は使わない。worktree とブランチは残る）。閉じたら queue.closed を出し、
// ペインが空きになるので、順番待ちのランナーが次を流す。
type Closer struct {
	s        *Scheduler
	panes    pane.Registry
	adapters map[string]agent.Adapter
	dir      string
	notes    NoteSource
	close    CloseFunc
	archiver Archiver
	lstat    func(string) (fs.FileInfo, error)
	log      *slog.Logger

	trigger chan struct{} // スナップショットを観測した印（容量 1）
	wg      sync.WaitGroup

	progress map[string]*progress // ペイン ID → 経過。loop の goroutine だけが触る
}

var _ pane.SnapshotObserver = (*Closer)(nil)

// progress は 1 つの対象（ペイン・依頼）の、サーバーのメモリにだけある経過。
type progress struct {
	queueID    string
	acceptedAt time.Time
	idleSince  time.Time // 0 は idle でない（数えていない）
	failures   int
	retryAt    time.Time
	judgeAfter time.Time // この時刻より前は、条件を確かめ直さない
	lastReason string
	gaveUp     bool
}

// NewCloser は自動クローズを作る。Start で動かし、Observe を pane.Deps.Observer の 1 つにする（Registry を作る側で束ねる）。
func NewCloser(o CloserOptions) *Closer {
	c := &Closer{
		s: o.Scheduler, panes: o.Panes, adapters: o.Adapters, dir: o.ReportDir, notes: o.Notes, close: o.Close,
		archiver: o.Archiver, lstat: o.Lstat, log: o.Logger,
		trigger: make(chan struct{}, 1), progress: map[string]*progress{},
	}
	if c.archiver == nil {
		c.archiver = FileArchiver{ReportDir: o.ReportDir}
	}
	if c.lstat == nil {
		c.lstat = os.Lstat
	}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	return c
}

// Observe はスナップショットを作るたびに呼ばれる。通信も待ちもせず、印を付けるだけ（Observe の中で Registry を呼ばない）。
func (c *Closer) Observe(*pane.Snapshot) {
	select {
	case c.trigger <- struct{}{}:
	default:
	}
}

// Start は自動クローズを動かし、終了を待つ関数を返す。ctx が終わると新しく閉じ始めるのをやめ、閉じている最中のペインの終了を待ってから wait が戻る
// （閉じる操作は ctx で中断しない。半端に入力した行を残さないため。1 つずつ lock_timeout などの上限で終わる）。
func (c *Closer) Start(ctx context.Context) (wait func()) {
	c.wg.Go(func() { c.loop(ctx) })
	return c.wg.Wait
}

func (c *Closer) loop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.trigger:
		}
		if ctx.Err() != nil {
			return
		}
		if err := c.Pass(ctx); err != nil && ctx.Err() == nil {
			c.log.Warn("自動クローズの対象を調べられませんでした", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-c.s.clk.After(errorBackoff):
			}
		}
	}
}

// Pass は最新のスナップショットで、自動クローズの対象を 1 つずつ調べる（Start のループの 1 回分。Start と同時には呼ばない。テストが直接呼ぶ）。
func (c *Closer) Pass(ctx context.Context) error {
	snap, err := c.panes.Current(ctx)
	if err != nil {
		return err
	}
	live := map[string]bool{}
	for _, t := range c.s.Targets(snap) {
		if ctx.Err() != nil {
			return nil
		}
		live[t.Pane] = true
		c.consider(ctx, snap, t)
	}
	for id := range c.progress {
		if !live[id] {
			delete(c.progress, id)
		}
	}
	return nil
}

// progressOf は t の経過。別の依頼（queue_id・受理時刻が違う）になっていれば、数え直す。
func (c *Closer) progressOf(t Target) *progress {
	if pr := c.progress[t.Pane]; pr != nil && pr.queueID == t.QueueID && pr.acceptedAt.Equal(t.AcceptedAt) {
		return pr
	}
	pr := &progress{queueID: t.QueueID, acceptedAt: t.AcceptedAt}
	c.progress[t.Pane] = pr
	return pr
}

// consider は 1 つの対象について、idle の経過を進め、4 条件が満たされていれば閉じる。
func (c *Closer) consider(ctx context.Context, snap *pane.Snapshot, t Target) {
	pr := c.progressOf(t)
	p, ok := snap.Find(t.Pane)
	// 受理より前のスナップショット・ペインが見えない・idle でない間は、数えない（idle の連続が切れたので数え直す）。
	if !ok || !snap.At.After(t.AcceptedAt) || p.State != agent.StateIdle {
		pr.idleSince = time.Time{}
		return
	}
	if pr.idleSince.IsZero() {
		pr.idleSince = snap.At
	}
	now := c.s.clk.Now()
	if pr.gaveUp || now.Before(pr.retryAt) || now.Before(pr.judgeAfter) || snap.At.Sub(pr.idleSince) < IdleWindow {
		return
	}
	if why := c.judge(ctx, snap, t, p); why != "" {
		pr.judgeAfter = now.Add(judgeInterval)
		c.log.Debug("自動クローズの条件を満たしていません", "queue_id", t.QueueID, "pane", p.LocalPos(), "why", why)
		return
	}
	c.closeOne(ctx, t, pr)
}

// judge は idle の経過（5 分）以外の条件を、snap のペイン p で確かめる。満たしていれば ""、そうでなければ満たしていない理由。
// 読めないものは満たしていないとする。
func (c *Closer) judge(ctx context.Context, snap *pane.Snapshot, t Target, p *pane.PaneState) string {
	// (4) 質問中・止まっている・unknown などは閉じない。
	if p.State != agent.StateIdle {
		return whyNotIdle
	}
	// 受理したときのペインのままか。
	if snap.ServerStart == "" || snap.ServerStart != t.ServerStart || p.AgentPID == 0 || p.AgentPID != t.AgentPID {
		return whyUnverified
	}
	// (2) 受理のあとに最終報告が更新されている。Lstat はリンクを辿らない（P-30）。
	fi, err := c.lstat(pane.ReportPath(c.dir, t.PanePos))
	if err != nil || !fi.Mode().IsRegular() || !fi.ModTime().After(t.AcceptedAt) {
		return whyReportStale
	}
	ad := c.adapters[p.Agent]
	wp, okLog := ad.(agent.WorkProbe)
	op, okTurn := ad.(agent.OutcomeProbe)
	jp, okJob := ad.(agent.JobProbe)
	if !okLog || !okTurn || !okJob {
		return whyUnobservable
	}
	// (3) ログが IdleWindow 以上止まっている。
	last, ok := wp.LastWork(p.AgentPID, t.AcceptedAt)
	if !ok {
		return whyLogUnreadable
	}
	if snap.At.Sub(last) < IdleWindow {
		return whyLogActive
	}
	// (3)(4) 会話の記録の最後が、正常な最終の応答。番の途中（ツールの実行中を含む）・エラー・中断は閉じない。
	_, out, ok := op.Outcome(p.AgentPID, t.AcceptedAt)
	switch {
	case !ok:
		return whyTurnUnread
	case out == agent.OutcomeRunning:
		return whyTurnRunning
	case out != agent.OutcomeDone:
		return whyErrored
	}
	// (3) バックグラウンドのジョブが無い。
	tail, err := c.panes.Tail(ctx, pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}, jobScreenLines, true)
	if err != nil {
		return whyScreen
	}
	if jp.BackgroundJobs(agent.NewScreen(pane.SplitLines(tail.Text))) {
		return whyJobs
	}
	return ""
}

// closeOne は t のペインを予約し、最新の状態で条件を確かめ直してから、控えを取って閉じる。
// 控え（最終報告・メモ）が両方取れたときだけ閉じる。失敗したら閉じず、理由を残して、間を空けて試し直す。
func (c *Closer) closeOne(ctx context.Context, t Target, pr *progress) {
	release, ok := c.s.BeginClose(t)
	if !ok { // 新しい依頼が受理された・別の予約が入った
		return
	}
	defer release()
	ctx = context.WithoutCancel(ctx) // 閉じ始めたら、終了でも最後までやる

	fresh, err := c.panes.Refresh(ctx)
	if err != nil {
		c.fail(ctx, t, pr, reasonRefresh, err)
		return
	}
	p, ok := fresh.Find(t.Pane)
	if !ok || p.State != agent.StateIdle {
		pr.idleSince = time.Time{} // 取り直したら idle でなかった。数え直す
		return
	}
	if why := c.judge(ctx, fresh, t, p); why != "" {
		c.log.Debug("自動クローズの条件を満たしていません（取り直し）", "queue_id", t.QueueID, "pane", p.LocalPos(), "why", why)
		return
	}

	var note *notes.Note
	if n, ok := c.notes.Get(p.ID); ok {
		note = n
	}
	at := c.s.clk.Now()
	res, err := c.archiver.Archive(ctx, ArchiveRequest{PaneID: p.ID, Pos: t.PanePos, QueueID: t.QueueID, At: at, Note: note})
	if err != nil {
		reason := reasonArchiveReport
		if ae := (*ArchiveError)(nil); errors.As(err, &ae) && ae.Stage == StageNote {
			reason = reasonArchiveNote
		}
		c.fail(ctx, t, pr, reason, err)
		return
	}
	if err := c.close(ctx, pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}); err != nil {
		if derr := c.archiver.Discard(res); derr != nil {
			c.log.Warn("閉じられなかったペインの控えを消せませんでした", "queue_id", t.QueueID, "err", derr)
		}
		if workingLate(err) { // 取り直したあとに動き出した。失敗ではなく、数え直す
			pr.idleSince = time.Time{}
			c.log.Info("自動クローズの直前にペインが動き出したため、閉じませんでした", "queue_id", t.QueueID, "pane", p.LocalPos())
			return
		}
		c.fail(ctx, t, pr, reasonCloseFailed, err)
		return
	}
	c.s.Closed(t)
	delete(c.progress, t.Pane)
	c.s.events.Closed(Event{
		QueueID: t.QueueID, Session: t.Session, Pane: p.ReportPos(), PaneLocal: p.LocalPos(), PaneID: p.ID,
		Repo: t.Repo, Skill: t.Skill, Issues: append([]int(nil), t.Issues...), PR: t.PR, Title: t.Title,
		ReportArchive: res.Report, NoteArchive: res.Note, At: at,
	})
}

// fail は閉じられなかったことを残す。ログ（コードと次の試行まで）と、ペインのメモのログ（理由が前回と違うときだけ。固定の文）。
// 間は 1 分から倍にして 30 分まで、CloseMaxFailures 回続いたらあきらめる（無限に試さない）。
func (c *Closer) fail(ctx context.Context, t Target, pr *progress, reason string, err error) {
	pr.failures++
	delay := min(CloseRetryBase<<(pr.failures-1), CloseRetryMax)
	pr.retryAt = c.s.clk.Now().Add(delay)
	c.log.Warn("自動クローズできませんでした", "queue_id", t.QueueID, "pane", t.PanePos, "reason", reason,
		"code", string(apperr.As(err).Code), "err", err, "failures", pr.failures, "retry_in", delay.String())
	text := "自動クローズを見送りました（" + reason + "）。" + delay.String() + " あとにやり直します"
	if pr.failures >= CloseMaxFailures {
		pr.gaveUp = true
		text = "自動クローズをあきらめました（" + reason + "）。pane_close で手で閉じてください"
		c.log.Warn("自動クローズをあきらめました", "queue_id", t.QueueID, "pane", t.PanePos, "reason", reason)
	}
	if pr.lastReason == reason && !pr.gaveUp {
		return
	}
	pr.lastReason = reason
	if _, lerr := c.notes.Log(ctx, t.Pane, text); lerr != nil {
		c.log.Warn("自動クローズの理由をペインのメモに残せませんでした", "queue_id", t.QueueID, "err", lerr)
	}
}
