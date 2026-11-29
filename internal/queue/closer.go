package queue

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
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
