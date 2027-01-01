package closerig

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
	"github.com/ousiassllc/swarm-console/internal/queue/autoclose"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
)

// ClosePID・ClosePane は受理する依頼のエージェントの pid とペイン。
const (
	ClosePID  = 4242
	ClosePane = "T1"
)

// CloseRig は dispatch_task が受理した T1 の omp が作業を終えて idle になる流れの土台。
// 時刻は accepted からの経過（at）で進める。閉じる条件は、既定ではすべて満たす（テストは 1 つだけ崩す）。
type CloseRig struct {
	*Rig
	Dir      string // report_dir
	Probe    *panetest.ProbeAdapter
	Notes    *FakeNotes
	Arch     *FakeArchiver
	Cl       *FakeClose
	Closer   *autoclose.Closer
	Accepted time.Time
	Elapsed  time.Duration
	Entry    queue.Entry
}

// 受理からの時刻（既定の流れ）：最終報告が 1 分 30 秒、作業の終わり（idle）が 2 分。
const (
	ReportAt   = 90 * time.Second
	FinishedAt = 2 * time.Minute
)

// DoneReport は状態行が「完了」の最終報告。
const DoneReport = "## 要点\n- 状態: 完了\n- やったこと: 実装した\n- 結果: PR #1・CI 緑\n- 悠太さんに聞きたいこと: なし\n- 次の一手: なし\n\n本文\n"

// NewCloseRig は既定の CloseRig。
func NewCloseRig(t *testing.T) *CloseRig { return NewCloseRigHold(t, 0) }

// NewCloseRigHold は置いた通知を待つ上限（[ops] autoclose_hold_limit）を hold にした CloseRig（0 は既定）。
func NewCloseRigHold(t *testing.T, hold time.Duration) *CloseRig { return NewCloseRigFor(t, hold, "") }

// NewCloseRigFor は通知先 ID（Entry.NotifyID。Issue #195）が notifyID の依頼を受理した CloseRig。
func NewCloseRigFor(t *testing.T, hold time.Duration, notifyID string) *CloseRig {
	t.Helper()
	e := Entry("issue-sweep", 172)
	e.NotifyID = notifyID
	return NewCloseRigEntry(t, hold, e)
}

// NewCloseRigEntry は依頼 e を受理した CloseRig。
func NewCloseRigEntry(t *testing.T, hold time.Duration, e queue.Entry) *CloseRig {
	t.Helper()
	r := newRigHold(t, map[string]agent.State{ClosePane: agent.StateShell}, hold)
	r.Reg.EditSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	g := &CloseRig{Rig: r, Dir: filepath.Join(t.TempDir(), "reports"), Probe: panetest.NewProbeAdapter("omp"), Notes: &FakeNotes{Note: &notes.Note{Repo: "o/r", Items: []string{"#172"}, Log: []notes.LogEntry{}}}}
	if err := os.MkdirAll(g.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	g.Cl = &FakeClose{Rig: r}
	g.Arch = &FakeArchiver{Inner: archive.FileArchiver{ReportDir: g.Dir}}
	g.Closer = g.NewCloser(nil)
	g.Entry = e
	g.Accept(t)
	return g
}

// NewCloser は g の部品で Closer を作り直す（opts で設定を足す）。
func (g *CloseRig) NewCloser(edit func(*autoclose.CloserOptions)) *autoclose.Closer {
	o := autoclose.CloserOptions{
		Scheduler: g.Scheduler, Panes: g.Reg, Adapters: map[string]agent.Adapter{"omp": g.Probe}, ReportDir: g.Dir,
		Notes: g.Notes, Close: g.Cl.Close, Archiver: g.Arch,
	}
	if edit != nil {
		edit(&o)
	}
	return autoclose.NewCloser(o)
}

// Accept は g.entry を T1 に流して受理させる（omp が起動して working になる）。
func (g *CloseRig) Accept(t *testing.T) {
	t.Helper()
	sub := MustSubmit(t, g.Rig, g.Entry, true)
	if sub.Claim == nil {
		t.Fatal("T1 を予約できません")
	}
	snd := NewSender(g.Rig)
	if ok, err := g.Run(context.Background(), *sub.Claim, snd.Send, nil); err != nil || !ok {
		t.Fatalf("Run = %v, %v", ok, err)
	}
	g.Accepted = g.Clk.Now()
	g.Elapsed = 0
	g.Reg.Edit(ClosePane, func(p *pane.PaneState) { p.Agent, p.AgentPID = "omp", ClosePID })
}

// SetState は受理から at 後の時刻に、T1 を state にした新しいスナップショットを作る。
func (g *CloseRig) SetState(at time.Duration, state agent.State) {
	g.Clk.Advance(at - g.Elapsed)
	g.Elapsed = at
	g.Reg.Set(g.Clk.Now(), map[string]agent.State{ClosePane: state})
}

// Finish は既定の流れ（状態: 完了の最終報告）を整える。条件を崩すテストは、このあとで書き換える。
func (g *CloseRig) Finish(t *testing.T) {
	t.Helper()
	g.WriteReport(t, g.Accepted.Add(ReportAt))
}

// ReportPath は T1 の最終報告のパス。
func (g *CloseRig) ReportPath() string { return pane.ReportPath(g.Dir, ClosePane) }

// WriteReport は「完了」の最終報告を mtime の時刻で書く。
func (g *CloseRig) WriteReport(t *testing.T, mtime time.Time) {
	t.Helper()
	g.WriteReportBody(t, DoneReport, mtime)
}

// WriteReportBody は body を最終報告として mtime の時刻で書く。
func (g *CloseRig) WriteReportBody(t *testing.T, body string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(g.ReportPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(g.ReportPath(), mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// Pass は Closer を 1 回動かす。
func (g *CloseRig) Pass(t *testing.T) {
	t.Helper()
	if err := g.Closer.Pass(context.Background()); err != nil {
		t.Fatalf("Pass: %v", err)
	}
}

// IdleFor は受理から FinishedAt に idle になり、そこから d 後のスナップショットで 1 回確かめる（idle を 2 回見る）。
func (g *CloseRig) IdleFor(t *testing.T, d time.Duration) {
	t.Helper()
	g.SetState(FinishedAt, agent.StateIdle)
	g.Pass(t)
	g.SetState(FinishedAt+d, agent.StateIdle)
	g.Pass(t)
}

// ClosedCount は閉じた（closed: true）通知の数。
func (g *CloseRig) ClosedCount() int {
	n := 0
	for _, r := range g.Sink.IdleReports() {
		if r.Closed {
			n++
		}
	}
	return n
}

// ArchiveEntries は archive の下の名前。
func (g *CloseRig) ArchiveEntries(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(g.Dir, archive.DirName))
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

// Hold は webhook が T1 の pane.idle_report を置く（いまのスナップショットで HoldsIdleReport を呼ぶ）。置けなければ失敗。返すのは置いたときの対象（queue_id を比べるため）。
func (g *CloseRig) Hold(t *testing.T) queue.Target {
	t.Helper()
	snap := g.Reg.Get()
	p, _ := snap.Find(ClosePane)
	h := queue.HeldReport{IdleSince: snap.At, ReportPath: g.ReportPath(), Summary: reportsummary.FromBytes([]byte(DoneReport))}
	if !g.HoldsIdleReport(snap, p, h) {
		t.Fatal("対象の T1 の通知を置けません")
	}
	ts := g.Targets(snap)
	if len(ts) != 1 {
		t.Fatalf("対象 = %+v", ts)
	}
	return ts[0]
}

// WantHeldReport は置いていた通知が、閉じずに reason で 1 回だけ出たことを確かめる。wait_timeout は中身が置いたときのまま。superseded は状態を superseded にして完了と読めないようにし、置いたときの要点は HeldSummary に分ける。
func (g *CloseRig) WantHeldReport(t *testing.T, held queue.Target, reason string) {
	t.Helper()
	rs := g.Sink.IdleReports()
	if len(rs) != 1 {
		t.Fatalf("通知 = %d 件, want 1: %+v", len(rs), rs)
	}
	r := rs[0]
	if r.Closed || r.CloseReason != reason || r.QueueID != held.QueueID || !r.AcceptedAt.Equal(held.AcceptedAt) {
		t.Errorf("closed = %v, reason = %q, queue_id = %q (want %q)", r.Closed, r.CloseReason, r.QueueID, held.QueueID)
	}
	held0 := reportsummary.FromBytes([]byte(DoneReport))
	wantSummary, wantHeld := held0, (*reportsummary.Summary)(nil)
	if reason == queue.CloseSuperseded {
		wantSummary, wantHeld = reportsummary.Summary{OK: true, Status: "superseded"}, &held0
	}
	if r.Summary != wantSummary || r.ReportPath != g.ReportPath() || !r.IdleSince.Equal(g.Accepted.Add(FinishedAt)) {
		t.Errorf("summary = %+v, report_path = %q, idle = %v", r.Summary, r.ReportPath, r.IdleSince)
	}
	if (r.HeldSummary == nil) != (wantHeld == nil) || (wantHeld != nil && *r.HeldSummary != *wantHeld) {
		t.Errorf("held_summary = %+v, want %+v", r.HeldSummary, wantHeld)
	}
	if r.Session != "0" || r.Pane != ClosePane || r.PaneLocal != ClosePane || r.PaneID != "%1" || r.Repo != "o/r" || r.Skill != "issue-sweep" || r.Title != "t" {
		t.Errorf("report = %+v", r)
	}
	if g.Cl.Count() != 0 || g.Arch.CallCount() != 0 {
		t.Errorf("閉じた = %v / 控え = %d", g.Cl.Closed, g.Arch.CallCount())
	}
}
