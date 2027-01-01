package closetest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
	"github.com/ousiassllc/swarm-console/internal/queue/autoclose"
)

const (
	closePID  = 4242
	closePane = "T1"
)

// fakeNotes は autoclose.NoteSource。メモと、残されたログの行を持つ。
type fakeNotes struct {
	mu   sync.Mutex
	note *notes.Note
	logs []string
}

func (n *fakeNotes) Get(string) (*notes.Note, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.note == nil {
		return nil, false
	}
	c := *n.note
	return &c, true
}

func (n *fakeNotes) Log(_ context.Context, _, text string) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.logs = append(n.logs, text)
	return len(n.logs), nil
}

func (n *fakeNotes) logLines() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.logs)
}

// fakeArchiver は archive.Archiver。呼び出しを数え、errs の順に失敗を返す（尽きたら成功。成功のときは inner に任せる）。
// dropNote なら、成功してもメモの控えのパスを返さない（控えが取れたと確かめられない）。
type fakeArchiver struct {
	mu        sync.Mutex
	inner     archive.Archiver
	errs      []error
	dropNote  bool
	calls     int
	discarded []archive.Result
}

func (a *fakeArchiver) Archive(ctx context.Context, req archive.Request) (archive.Result, error) {
	a.mu.Lock()
	a.calls++
	var err error
	if len(a.errs) > 0 {
		err, a.errs = a.errs[0], a.errs[1:]
	}
	drop := a.dropNote
	a.mu.Unlock()
	if err != nil {
		return archive.Result{}, err
	}
	res, err := a.inner.Archive(ctx, req)
	if drop {
		res.Note = ""
	}
	return res, err
}

func (a *fakeArchiver) Discard(res archive.Result) error {
	a.mu.Lock()
	a.discarded = append(a.discarded, res)
	a.mu.Unlock()
	return a.inner.Discard(res)
}

func (a *fakeArchiver) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

// closeRig は dispatch_task が受理した T1 の omp が作業を終えて idle になる流れの土台。
// 時刻は accepted からの経過（at）で進める。閉じる条件は、既定ではすべて満たす（テストは 1 つだけ崩す）。
type closeRig struct {
	*rig
	dir      string // report_dir
	probe    *panetest.ProbeAdapter
	notes    *fakeNotes
	arch     *fakeArchiver
	cl       *fakeClose
	closer   *autoclose.Closer
	accepted time.Time
	elapsed  time.Duration
	entry    queue.Entry
}

// 受理からの時刻（既定の流れ）：最終報告が 1 分 30 秒、作業の終わり（idle）が 2 分。
const (
	reportAt   = 90 * time.Second
	finishedAt = 2 * time.Minute
)

// doneReport は状態行が「完了」の最終報告。
const doneReport = "## 要点\n- 状態: 完了\n- やったこと: 実装した\n- 結果: PR #1・CI 緑\n- 悠太さんに聞きたいこと: なし\n- 次の一手: なし\n\n本文\n"

func newCloseRig(t *testing.T) *closeRig { return newCloseRigHold(t, 0) }

// newCloseRigHold は置いた通知を待つ上限（[ops] autoclose_hold_limit）を hold にした closeRig（0 は既定）。
func newCloseRigHold(t *testing.T, hold time.Duration) *closeRig { return newCloseRigFor(t, hold, "") }

// newCloseRigFor は通知先 ID（Entry.NotifyID。Issue #195）が notifyID の依頼を受理した closeRig。
func newCloseRigFor(t *testing.T, hold time.Duration, notifyID string) *closeRig {
	t.Helper()
	e := entry("issue-sweep", 172)
	e.NotifyID = notifyID
	return newCloseRigEntry(t, hold, e)
}

// newCloseRigEntry は依頼 e を受理した closeRig。
func newCloseRigEntry(t *testing.T, hold time.Duration, e queue.Entry) *closeRig {
	t.Helper()
	r := newRigHold(t, map[string]agent.State{closePane: agent.StateShell}, hold)
	r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	g := &closeRig{rig: r, dir: filepath.Join(t.TempDir(), "reports"), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{note: &notes.Note{Repo: "o/r", Items: []string{"#172"}, Log: []notes.LogEntry{}}}}
	if err := os.MkdirAll(g.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	g.cl = &fakeClose{rig: r}
	g.arch = &fakeArchiver{inner: archive.FileArchiver{ReportDir: g.dir}}
	g.closer = g.newCloser(nil)
	g.entry = e
	g.accept(t)
	return g
}

// newCloser は g の部品で Closer を作り直す（opts で設定を足す）。
func (g *closeRig) newCloser(edit func(*autoclose.CloserOptions)) *autoclose.Closer {
	o := autoclose.CloserOptions{
		Scheduler: g.Scheduler, Panes: g.Reg, Adapters: map[string]agent.Adapter{"omp": g.probe}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
	}
	if edit != nil {
		edit(&o)
	}
	return autoclose.NewCloser(o)
}

// accept は g.entry を T1 に流して受理させる（omp が起動して working になる）。
func (g *closeRig) accept(t *testing.T) {
	t.Helper()
	sub := mustSubmit(t, g.rig, g.entry, true)
	if sub.Claim == nil {
		t.Fatal("T1 を予約できません")
	}
	snd := newSender(g.rig)
	if ok, err := g.Run(context.Background(), *sub.Claim, snd.send, nil); err != nil || !ok {
		t.Fatalf("Run = %v, %v", ok, err)
	}
	g.accepted = g.Clk.Now()
	g.elapsed = 0
	g.Reg.edit(closePane, func(p *pane.PaneState) { p.Agent, p.AgentPID = "omp", closePID })
}

// setState は受理から at 後の時刻に、T1 を state にした新しいスナップショットを作る。
func (g *closeRig) setState(at time.Duration, state agent.State) {
	g.Clk.Advance(at - g.elapsed)
	g.elapsed = at
	g.Reg.set(g.Clk.Now(), map[string]agent.State{closePane: state})
}

// finish は既定の流れ（状態: 完了の最終報告）を整える。条件を崩すテストは、このあとで書き換える。
func (g *closeRig) finish(t *testing.T) {
	t.Helper()
	g.writeReport(t, g.accepted.Add(reportAt))
}

func (g *closeRig) reportPath() string { return pane.ReportPath(g.dir, closePane) }

func (g *closeRig) writeReport(t *testing.T, mtime time.Time) {
	t.Helper()
	g.writeReportBody(t, doneReport, mtime)
}

func (g *closeRig) writeReportBody(t *testing.T, body string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(g.reportPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(g.reportPath(), mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func (g *closeRig) pass(t *testing.T) {
	t.Helper()
	if err := g.closer.Pass(context.Background()); err != nil {
		t.Fatalf("Pass: %v", err)
	}
}

// idleFor は受理から finishedAt に idle になり、そこから d 後のスナップショットで 1 回確かめる（idle を 2 回見る）。
func (g *closeRig) idleFor(t *testing.T, d time.Duration) {
	t.Helper()
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+d, agent.StateIdle)
	g.pass(t)
}

// closedCount は閉じた（closed: true）通知の数。
func (g *closeRig) closedCount() int {
	n := 0
	for _, r := range g.Sink.idleReports() {
		if r.Closed {
			n++
		}
	}
	return n
}

func (g *closeRig) archiveEntries(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(g.dir, archive.DirName))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}
