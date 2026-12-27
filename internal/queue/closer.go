package queue

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
)

const (
	// IdleConfirm は、入力待ち（idle）を 2 回続けて見るときの間（Issue #180 仕様 2。15 秒あけて 2 回）。
	// idle を見始めたスナップショットから数え、ちょうど 15 秒で満たす。その間に idle 以外を見たら数え直す。
	IdleConfirm = 15 * time.Second

	// judgeInterval は、まだ閉じられない（最終報告が無い・ジョブ行がある…）とき、次に確かめ直すまでの間
	// （最終報告・画面を、スナップショットのたびに読まない）。
	judgeInterval = IdleConfirm

	// DefaultHoldLimit は webhook が置いた pane.idle_report を決めるのを待つ上限の既定（[ops] autoclose_hold_limit。Options.HoldLimit が 0 のとき）。過ぎたら閉じずに外し、wait_timeout で出す。
	DefaultHoldLimit = 5 * time.Minute

	// ErrorBackoff は自動クローズ・順番待ちの自動消化が、失敗したあと次の観測まで待つ間（失敗が続いて tmux を叩き続けないため）。
	ErrorBackoff = 5 * time.Second

	// jobScreenLines はバックグラウンドのジョブの表示を探す、画面の下からの行数。
	jobScreenLines = 60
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
	Adapters  map[string]agent.Adapter // 必須。画面のジョブ行の判定に使うアダプタ（アダプタ名 → アダプタ）
	ReportDir string                   // 必須。最終報告（reports/<位置>.md）と archive/ の置き場
	Notes     NoteSource               // 必須
	Close     CloseFunc                // 必須。ClosePane
	Archiver  archive.Archiver         // nil なら archive.FileArchiver{ReportDir}
	// ReadReport は最終報告の先頭と更新時刻を読む（リンクは辿らない）。nil なら pane.ReadReportHead。
	ReadReport func(path string, limit int) (data []byte, mtime time.Time, ok bool, err error)
	Logger     *slog.Logger
}

// Closer は dispatch_task・dispatch が受理して終わったペインを自動で閉じる（Issue #180）。
//
// 閉じるのは、次をすべて満たすときだけ（どれか 1 つでも満たさない・観測できないときは閉じない）。
//  1. 最終報告の「## 要点」の状態行が「状態: 完了」（「結果」などの自由文は読まない）。
//  2. 最終報告が受理より後に書かれている。
//  3. 入力待ち（idle）を 15 秒あけて 2 回続けて見る（IdleConfirm）。
//  4. 画面の下 60 行にバックグラウンドのジョブの行が無い（agent.JobProbe）。
//
// 閉じるときは、最終報告を archive/ に控え → メモを archive/ に控え → 両方そろったのを確かめる → pane_close と同じ経路で閉じる、の順。
// どれかが失敗したら閉じない。閉じるかどうかを決めたら、そのペインについて pane.idle_report を 1 回だけ出し（EventSink.IdleReport）、
// 自動クローズの対象から外す。状態が「判断待ち」「失敗」・状態行が無いときは、閉じない通知だけを出して開けたままにする。
// 最終報告がまだ無い・ジョブ行があるなど、待てば満たすかもしれない間は、決めずに確かめ直す。
// webhook が置いた通知は、決める前に外れた・保留の上限（Options.HoldLimit）たっても決まらないとき、Scheduler.FlushHeldReports が閉じずに 1 回だけ出す。
type Closer struct {
	s          *Scheduler
	panes      pane.Registry
	adapters   map[string]agent.Adapter
	dir        string
	notes      NoteSource
	close      CloseFunc
	archiver   archive.Archiver
	readReport func(string, int) ([]byte, time.Time, bool, error)
	log        *slog.Logger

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
	judgeAfter time.Time // この時刻より前は、条件を確かめ直さない
}

// NewCloser は自動クローズを作る。Start で動かし、Observe を pane.Deps.Observer の 1 つにする（Registry を作る側で束ねる）。
func NewCloser(o CloserOptions) *Closer {
	c := &Closer{
		s: o.Scheduler, panes: o.Panes, adapters: o.Adapters, dir: o.ReportDir, notes: o.Notes, close: o.Close,
		archiver: o.Archiver, readReport: o.ReadReport, log: o.Logger,
		trigger: make(chan struct{}, 1), progress: map[string]*progress{},
	}
	if c.archiver == nil {
		c.archiver = archive.FileArchiver{ReportDir: o.ReportDir}
	}
	if c.readReport == nil {
		c.readReport = pane.ReadReportHead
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
			case <-c.s.clk.After(ErrorBackoff):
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
	// 決める前に対象から外れたペインの、置いていた通知を出す（次の依頼・手の dispatch・作業中になった・保留の上限切れ）。
	c.s.FlushHeldReports()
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

// consider は 1 つの対象について、idle の経過を進め、15 秒あけて 2 回 idle を見たら条件を確かめて、閉じるかどうかを決める。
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
	if now.Before(pr.judgeAfter) || snap.At.Sub(pr.idleSince) < IdleConfirm {
		return
	}
	v := c.judge(ctx, snap, t, p)
	switch {
	case v.wait != "":
		pr.judgeAfter = now.Add(judgeInterval)
		c.log.Info("自動クローズの条件を満たしていません", "queue_id", t.QueueID, "pane", p.LocalPos(), "why", v.wait)
	case v.keep != "":
		c.settle(t, p, pr, v, archive.Result{}, false, false)
	default:
		c.closeOne(ctx, t, pr)
	}
}
