package queuetest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// Issue #177 決定事項 7: 完了の 4 条件をすべて満たしたときだけ、dispatch_task が受理したペインを自動クローズする。

// 4 条件をすべて満たすと、最終報告とメモを archive/ に控えてから、pane_close と同じ経路で閉じる（控え → 閉じる の順）。
func TestAutoCloseWhenAllFourConditionsHold(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	var atClose []string
	g.cl.hook = func(pane.Ref) { atClose = g.archiveEntries(t) } // 閉じる時点で、控えはもうある
	g.idleFor(t, queue.IdleWindow)

	if g.cl.count() != 1 || g.cl.closed[0] != closePane {
		t.Fatalf("閉じた = %v", g.cl.closed)
	}
	if len(atClose) != 2 {
		t.Fatalf("閉じる時点の archive/ = %v, want 最終報告とメモの 2 つ", atClose)
	}
	evs := g.Sink.closedEvents()
	if len(evs) != 1 {
		t.Fatalf("queue.closed = %d", len(evs))
	}
	ev := evs[0]
	if ev.Pane != closePane || ev.PaneID != "%1" || ev.Repo != "o/r" || ev.Skill != "issue-sweep" || len(ev.Issues) != 1 || ev.Issues[0] != 172 || ev.Title != "t" {
		t.Errorf("event = %+v", ev)
	}
	stem := pane.ArchiveStem(closePane, g.accepted.Add(finishedAt+queue.IdleWindow))
	wantReport := filepath.Join(g.dir, "archive", stem+".md")
	wantNote := filepath.Join(g.dir, "archive", stem+".note.json")
	if ev.ReportArchive != wantReport || ev.NoteArchive != wantNote {
		t.Errorf("パス = %q, %q; want %q, %q", ev.ReportArchive, ev.NoteArchive, wantReport, wantNote)
	}
	body, err := os.ReadFile(ev.ReportArchive)
	if err != nil || string(body) != "## 要点\n完了しました\n" {
		t.Errorf("控えの最終報告 = %q, %v", body, err)
	}
	if _, err := os.Stat(g.reportPath()); err != nil {
		t.Errorf("元の最終報告は控えを取っても残る（移すのは close）: %v", err)
	}
	var nf struct {
		PaneID  string `json:"pane_id"`
		QueueID string `json:"queue_id"`
		Note    struct {
			Repo  string   `json:"repo"`
			Items []string `json:"items"`
		} `json:"note"`
	}
	raw, err := os.ReadFile(ev.NoteArchive)
	if err != nil || json.Unmarshal(raw, &nf) != nil || nf.Note.Repo != "o/r" || nf.PaneID != "%1" || nf.QueueID != ev.QueueID {
		t.Errorf("控えのメモ = %s, %v", raw, err)
	}
	for _, p := range []string{ev.ReportArchive, ev.NoteArchive} {
		if m := fileMode(t, p); m != 0o600 {
			t.Errorf("%s の権限 = %o", p, m)
		}
	}
	if m := fileMode(t, filepath.Join(g.dir, "archive")); m != 0o700 {
		t.Errorf("archive/ の権限 = %o", m)
	}
}

// 4 条件のうち 1 つだけ満たさないときは閉じない（止まっているペインも含む）。直せば、同じ流れで閉じる。
func TestAutoCloseNeedsEveryCondition(t *testing.T) {
	cases := []struct {
		name string
		// idle はそのときの idle の経過（既定は 5 分ちょうど）。
		idle time.Duration
		// state は idle の代わりに見せる状態（空なら idle）。
		state agent.State
		// break は 1 つだけ条件を崩す。fix は崩した条件だけを直す（直したあと、閉じることを確かめる）。
		breakIt func(t *testing.T, g *closeRig)
		fix     func(t *testing.T, g *closeRig)
	}{
		{name: "(1) idle が 5 分に 1 秒足りない", idle: queue.IdleWindow - time.Second},
		{name: "(2) 最終報告が無い", breakIt: func(t *testing.T, g *closeRig) { rm(t, g.reportPath()) }, fix: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "(2) 最終報告が受理より前のまま", breakIt: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(-time.Second)) }, fix: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "(2) 最終報告が受理と同時刻（後ではない）", breakIt: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted) }, fix: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(time.Nanosecond)) }},
		{name: "(2) 最終報告がシンボリックリンク", breakIt: func(t *testing.T, g *closeRig) {
			target := filepath.Join(t.TempDir(), "target.md")
			if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(target, g.accepted.Add(reportAt), g.accepted.Add(reportAt)); err != nil {
				t.Fatal(err)
			}
			rm(t, g.reportPath())
			if err := os.Symlink(target, g.reportPath()); err != nil {
				t.Fatal(err)
			}
		}, fix: func(t *testing.T, g *closeRig) { rm(t, g.reportPath()); g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "(2) 最終報告がディレクトリ", breakIt: func(t *testing.T, g *closeRig) {
			rm(t, g.reportPath())
			if err := os.Mkdir(g.reportPath(), 0o700); err != nil {
				t.Fatal(err)
			}
		}, fix: func(t *testing.T, g *closeRig) { rm(t, g.reportPath()); g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "(3) ログが 5 分以内に動いている", breakIt: func(_ *testing.T, g *closeRig) {
			g.probe.AddWork(closePID, g.accepted.Add(finishedAt+time.Second)) // 判定の時刻（2m+5m）から 4 分 59 秒前
		}, fix: func(*testing.T, *closeRig) {}}, // 1 分あとには、ログの最後から 5 分以上たつ
		{name: "(3) ログに作業の行が読めない", breakIt: func(_ *testing.T, g *closeRig) { g.probe = replaceProbe(g) }, fix: func(_ *testing.T, g *closeRig) {
			g.probe.AddWork(closePID, g.accepted.Add(lastWorkAt))
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeDone)
		}},
		{name: "(3) 会話の記録の最後が番の途中（ツールの実行中）", breakIt: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeRunning)
		}, fix: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeDone)
		}},
		{name: "(3) 会話の記録が読めない", breakIt: func(_ *testing.T, g *closeRig) { g.probe = replaceProbe(g, withWork) }, fix: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeDone)
		}},
		{name: "(3) バックグラウンドのジョブが動いている", breakIt: func(_ *testing.T, g *closeRig) { g.probe.SetJobs(true) }, fix: func(_ *testing.T, g *closeRig) { g.probe.SetJobs(false) }},
		{name: "(4) 会話の記録の最後がエラー", breakIt: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeError)
		}, fix: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeDone)
		}},
		{name: "(4) 会話の記録の最後が中断", breakIt: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeAborted)
		}, fix: func(_ *testing.T, g *closeRig) {
			g.probe.SetOutcome(closePID, g.accepted.Add(finishedAt), agent.OutcomeDone)
		}},
		{name: "(4) 質問中（asking）", state: agent.StateAsking},
		{name: "(4) 止まっている（stalled）", state: agent.StateStalled},
		{name: "(4) 状態が分からない（unknown）", state: agent.StateUnknown},
		{name: "(3) 作業中（working）", state: agent.StateWorking},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			if tc.breakIt != nil {
				tc.breakIt(t, g)
			}
			idle := tc.idle
			if idle == 0 {
				idle = queue.IdleWindow
			}
			if tc.state != "" {
				g.setState(finishedAt, agent.StateIdle)
				g.pass(t)
				g.setState(finishedAt+idle, tc.state)
				g.pass(t)
				g.setState(finishedAt+idle+time.Hour, tc.state)
				g.pass(t)
			} else {
				g.idleFor(t, idle)
			}
			if g.cl.count() != 0 || g.closedCount() != 0 || len(g.archiveEntries(t)) != 0 || g.arch.callCount() != 0 {
				t.Fatalf("閉じた = %v / queue.closed = %d / archive = %v", g.cl.closed, g.closedCount(), g.archiveEntries(t))
			}
			if tc.fix == nil {
				return
			}
			// 崩した条件だけを直すと、同じ流れで閉じる（ほかの条件は満たしていた）。
			tc.fix(t, g)
			g.setState(finishedAt+idle+time.Minute, agent.StateIdle)
			g.pass(t)
			if g.cl.count() != 1 || g.closedCount() != 1 {
				t.Fatalf("直したのに閉じない: 閉じた = %v / queue.closed = %d", g.cl.closed, g.closedCount())
			}
		})
	}
}

// 受理したときと別のペイン（tmux サーバーの再起動で ID が使い回された・利用者がエージェントを起動し直した）かもしれないときは、閉じない。
// 対象はそのペインについては外れ、新しい依頼が受理されるまで戻らない。
func TestAutoCloseDoesNotCloseAnotherPane(t *testing.T) {
	for name, change := range map[string]func(g *closeRig){
		"tmux サーバーが起動し直された": func(g *closeRig) { g.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-2" }) },
		"エージェントの pid が違う": func(g *closeRig) {
			g.Reg.edit(closePane, func(p *pane.PaneState) { p.AgentPID = closePID + 1 })
			g.probe.AddWork(closePID+1, g.accepted.Add(lastWorkAt))
			g.probe.SetOutcome(closePID+1, g.accepted.Add(finishedAt), agent.OutcomeDone)
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.setState(finishedAt, agent.StateIdle)
			g.pass(t) // 対象になる
			change(g)
			for _, d := range []time.Duration{queue.IdleWindow, 2 * queue.IdleWindow, time.Hour} {
				g.setState(finishedAt+d, agent.StateIdle)
				g.pass(t)
			}
			if g.cl.count() != 0 || g.arch.callCount() != 0 {
				t.Fatalf("別のペインかもしれないのに閉じた: %v", g.cl.closed)
			}
		})
	}
}

func rm(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

type probeOpt int

const withWork probeOpt = iota

// replaceProbe は ProbeAdapter を、まだ何も読めない新しいものに替える（opts で作業の行だけ戻す）。
func replaceProbe(g *closeRig, opts ...probeOpt) *panetest.ProbeAdapter {
	p := panetest.NewProbeAdapter("omp")
	for _, o := range opts {
		if o == withWork {
			p.AddWork(closePID, g.accepted.Add(lastWorkAt))
		}
	}
	g.closer = queue.NewCloser(queue.CloserOptions{
		Scheduler: g.Scheduler, Panes: g.Reg, Adapters: map[string]agent.Adapter{"omp": p}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
	})
	return p
}

// idle の経過は 5 分ちょうどで満たす（4 分 59 秒では満たさない）。起点は idle を最初に見たスナップショット。
func TestAutoCloseIdleBoundary(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	for _, d := range []time.Duration{time.Second, time.Minute, queue.IdleWindow - time.Second, queue.IdleWindow - time.Nanosecond} {
		g.setState(finishedAt+d, agent.StateIdle)
		g.pass(t)
		if g.cl.count() != 0 {
			t.Fatalf("idle %s で閉じた", d)
		}
	}
	g.setState(finishedAt+queue.IdleWindow, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatalf("idle 5 分ちょうどで閉じない")
	}
}

// idle の間に working へ戻ったら数え直す（working の前の idle は数えない）。
func TestAutoCloseIdleResetsWhenWorkingAgain(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+4*time.Minute, agent.StateIdle)
	g.pass(t)
	g.setState(finishedAt+4*time.Minute+time.Second, agent.StateWorking) // 続きを始めた
	g.pass(t)
	restart := finishedAt + 4*time.Minute + 10*time.Second
	g.setState(restart, agent.StateIdle)
	g.pass(t)
	g.setState(restart+queue.IdleWindow-time.Second, agent.StateIdle) // 最初の idle からは 9 分あるが、数え直しなので足りない
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("working をはさんだのに、前の idle から数えて閉じた")
	}
	g.setState(restart+queue.IdleWindow, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatal("数え直して 5 分たったのに閉じない")
	}
}

// サーバーを起動し直したら、idle の経過は最初に見たところから数え直す（実際には何分も idle でも、足りない側に倒す）。
// 自動クローズの対象は queue.json に残るので、起動し直しても閉じ忘れない。
func TestAutoCloseRestartCountsIdleAgain(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t) // 対象に移り、queue.json に書かれる
	g.setState(finishedAt+10*time.Minute, agent.StateIdle)

	g.reopen(t)
	g.closer = queue.NewCloser(queue.CloserOptions{
		Scheduler: g.Scheduler, Panes: g.Reg, Adapters: map[string]agent.Adapter{"omp": g.probe}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
	})
	g.pass(t) // 起動後の最初の idle
	if g.cl.count() != 0 {
		t.Fatal("起動し直した直後に、起動前の idle を数えて閉じた")
	}
	g.setState(finishedAt+10*time.Minute+queue.IdleWindow-time.Second, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("起動後 5 分に足りないのに閉じた")
	}
	g.setState(finishedAt+10*time.Minute+queue.IdleWindow, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 1 {
		t.Fatal("起動後 5 分たったのに閉じない")
	}
}

// 控え（最終報告・メモ）が 1 つでも取れなかったら閉じない。理由はログとペインのメモのログに残し、間を空けて試し直し、あきらめる。
func TestAutoCloseArchiveFailureDoesNotClose(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason string
	}{
		{"最終報告のコピーに失敗", &queue.ArchiveError{Stage: queue.StageReport, Err: errors.New("disk full")}, "archive_report_failed"},
		{"メモの退避に失敗", &queue.ArchiveError{Stage: queue.StageNote, Err: errors.New("disk full")}, "archive_note_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.arch.errs = []error{tc.err}
			g.idleFor(t, queue.IdleWindow)
			if g.cl.count() != 0 || g.closedCount() != 0 {
				t.Fatalf("控えが取れないのに閉じた: %v", g.cl.closed)
			}
			lines := g.notes.logLines()
			if len(lines) != 1 || !strings.Contains(lines[0], tc.reason) || !strings.Contains(lines[0], queue.CloseRetryBase.String()) {
				t.Fatalf("メモのログ = %v", lines)
			}
			// 間を空けるまでは、スナップショットが来ても試さない。
			g.setState(finishedAt+queue.IdleWindow+queue.CloseRetryBase-time.Second, agent.StateIdle)
			g.pass(t)
			if g.arch.callCount() != 1 {
				t.Fatalf("間を空けずに試し直した: %d 回", g.arch.callCount())
			}
			// 間が空いたら試し直し、今度は成功して閉じる（控えを取り直す）。
			g.setState(finishedAt+queue.IdleWindow+queue.CloseRetryBase, agent.StateIdle)
			g.pass(t)
			if g.arch.callCount() != 2 || g.cl.count() != 1 || g.closedCount() != 1 {
				t.Fatalf("試し直し: 控え %d 回・閉じた %v", g.arch.callCount(), g.cl.closed)
			}
		})
	}
}

// 失敗が続いたら、間を倍にして上限まで空け、CloseMaxFailures 回であきらめる（無限に試さない）。メモには理由が変わったときと、あきらめたときだけ書く。
func TestAutoCloseGivesUpAfterRepeatedFailures(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.arch.errs = make([]error, 100)
	for i := range g.arch.errs {
		g.arch.errs[i] = &queue.ArchiveError{Stage: queue.StageReport, Err: errors.New("boom")}
	}
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t)
	at := finishedAt + queue.IdleWindow
	delay := queue.CloseRetryBase
	for i := 1; i <= queue.CloseMaxFailures; i++ {
		g.setState(at, agent.StateIdle)
		g.pass(t)
		if g.arch.callCount() != i {
			t.Fatalf("%d 回目: 控えの試行 = %d", i, g.arch.callCount())
		}
		at += delay
		delay = min(delay*2, queue.CloseRetryMax)
	}
	g.setState(at+24*time.Hour, agent.StateIdle) // あきらめたあとは、何時間たっても試さない
	g.pass(t)
	if g.arch.callCount() != queue.CloseMaxFailures || g.cl.count() != 0 {
		t.Fatalf("あきらめたあとに試した: %d 回", g.arch.callCount())
	}
	lines := g.notes.logLines()
	if len(lines) != 2 || !strings.Contains(lines[1], "あきらめ") || !strings.Contains(lines[1], "pane_close") {
		t.Fatalf("メモのログ = %v", lines)
	}
}

// 実ファイルで、archive/ に書けない（archive が通常ファイル）ときも、閉じない。
func TestAutoCloseRealArchiveFailureDoesNotClose(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.arch.inner = queue.FileArchiver{ReportDir: g.dir}
	if err := os.WriteFile(filepath.Join(g.dir, queue.ArchiveDirName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	g.idleFor(t, queue.IdleWindow)
	if g.cl.count() != 0 || g.closedCount() != 0 {
		t.Fatal("archive/ に書けないのに閉じた")
	}
	if lines := g.notes.logLines(); len(lines) != 1 || !strings.Contains(lines[0], "archive_report_failed") {
		t.Fatalf("メモのログ = %v", lines)
	}
}

// 控えを取ったあとに close が失敗したら、控えは消し（元の最終報告はそのまま）、失敗として間を空ける。
func TestAutoCloseCloseFailureDiscardsArchive(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.cl.err = apperr.New(apperr.TmuxError)
	g.idleFor(t, queue.IdleWindow)
	if g.closedCount() != 0 || len(g.archiveEntries(t)) != 0 || len(g.arch.discarded) != 1 {
		t.Fatalf("queue.closed = %d, archive = %v, discard = %d", g.closedCount(), g.archiveEntries(t), len(g.arch.discarded))
	}
	if _, err := os.Stat(g.reportPath()); err != nil {
		t.Fatalf("元の最終報告が無い: %v", err)
	}
	if lines := g.notes.logLines(); len(lines) != 1 || !strings.Contains(lines[0], "close_failed") {
		t.Fatalf("メモのログ = %v", lines)
	}
}

// メモが無いペインは、メモの控えを作らず（NoteArchive は空）、最終報告の控えだけで閉じる。
func TestAutoCloseWithoutNote(t *testing.T) {
	g := newCloseRig(t)
	g.notes.note = nil
	g.finish(t)
	g.idleFor(t, queue.IdleWindow)
	evs := g.Sink.closedEvents()
	if len(evs) != 1 || evs[0].NoteArchive != "" || evs[0].ReportArchive == "" || len(g.archiveEntries(t)) != 1 {
		t.Fatalf("events = %+v, archive = %v", evs, g.archiveEntries(t))
	}
}

// dispatch_task が受理していないペイン（手で dispatch した・ユーザーが開いている）は、4 条件が揃って見えても閉じない。
func TestAutoCloseIgnoresPanesNotAcceptedByQueue(t *testing.T) {
	r := newRig(t, map[string]agent.State{closePane: agent.StateIdle})
	r.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-1" })
	r.Reg.edit(closePane, func(p *pane.PaneState) { p.AgentPID = closePID })
	g := &closeRig{rig: r, dir: t.TempDir(), probe: panetest.NewProbeAdapter("omp"), notes: &fakeNotes{}}
	g.cl = &closer{rig: r}
	g.probe.AddWork(closePID, t0.Add(-time.Hour))
	g.probe.SetOutcome(closePID, t0.Add(-time.Hour), agent.OutcomeDone)
	g.arch = &fakeArchiver{inner: queue.FileArchiver{ReportDir: g.dir}}
	g.closer = queue.NewCloser(queue.CloserOptions{
		Scheduler: r.Scheduler, Panes: r.Reg, Adapters: map[string]agent.Adapter{"omp": g.probe}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
	})
	g.writeReport(t, t0)
	for _, at := range []time.Duration{time.Minute, 10 * time.Minute, time.Hour} {
		r.Clk.Advance(at)
		r.Reg.set(r.Clk.Now(), nil)
		g.pass(t)
	}
	if g.cl.count() != 0 || g.arch.callCount() != 0 {
		t.Fatalf("dispatch_task を通っていないペインを閉じた: %v", g.cl.closed)
	}
}

// 同じペインに次の依頼が受理されたら、前の依頼の自動クローズの対象は外れ、新しい依頼の完了まで閉じない（idle の経過も新しい依頼のものだけ）。
func TestAutoCloseTargetIsReplacedByNextAcceptance(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	g.pass(t) // 前の依頼が対象になる
	// idle の T1 に、次の依頼が流れて受理される（idle のペインは空きとして再利用される）。
	g.entry = entry("issue-sweep", 173)
	g.Clk.Advance(time.Minute)
	g.accept(t)
	g.setState(finishedAt+time.Hour, agent.StateIdle) // 新しい依頼の最終報告は更新されていない（前の依頼のものは受理より前）
	g.pass(t)
	g.setState(finishedAt+2*time.Hour, agent.StateIdle)
	g.pass(t)
	if g.cl.count() != 0 {
		t.Fatal("新しい依頼の最終報告が更新されていないのに閉じた")
	}
}

// 閉じている間、そのペインは予約中（closing）で、dispatch（ペイン指定）も順番待ちの流し込みも入れない。閉じたあとは空き（shell）になり、
// 順番待ちが流れる。重複キーは idle に戻った時点で外れているので、閉じたあとの同じ依頼は新しく受け付ける。
func TestAutoCloseReservesPaneThenQueueFlows(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	next := entry("issue-sweep", 200)
	var guardErr error
	var waiting queue.Submission
	g.cl.hook = func(ref pane.Ref) {
		_, guardErr = g.Guard(context.Background(), ref)
		var err error
		waiting, err = g.Submit(context.Background(), next, true)
		if err != nil {
			t.Errorf("Submit: %v", err)
		}
	}
	snd := newSender(g.rig)
	run := queue.NewRunner(g.Scheduler, g.Reg, snd.send, g.cl.close, nil)
	g.idleFor(t, queue.IdleWindow)

	if g.cl.count() != 1 {
		t.Fatal("閉じていない")
	}
	if ae := apperr.As(guardErr); ae.Code != apperr.InvalidState || ae.Details["state"] != "closing" {
		t.Errorf("閉じている間の Guard = %v", guardErr)
	}
	if waiting.Claim != nil {
		t.Error("閉じている最中のペインに、順番待ちが流れ込んだ")
	}
	// 閉じ終わって予約が解けると、ランナーが待ちを T1 へ流す。
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	run.Observe(g.Reg.get())
	call := testutil.Recv(t, snd.got, "待ちが流れる")
	if call.Issue != 200 || call.Pos != closePane || call.PaneState != agent.StateShell {
		t.Fatalf("流れた = %+v", call)
	}
	// 閉じたあと、前の依頼と同じ依頼は、重複にならず受け付ける。
	if _, err := g.Submit(context.Background(), g.entry, true); err != nil {
		t.Fatalf("閉じたあとの同じ依頼: %v", err)
	}
}

// Start のループ：スナップショットの観測（Observe）だけで動き、閉じ、終了で goroutine を残さない。
func TestAutoCloseRunsFromObservationsAndStops(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	ctx, cancel := context.WithCancel(context.Background())
	wait := g.closer.Start(ctx)
	defer func() { cancel(); wait() }()
	for _, d := range []time.Duration{0, queue.IdleWindow} {
		g.setState(finishedAt+d, agent.StateIdle)
		g.closer.Observe(g.Reg.get())
		if d == 0 {
			// 対象に移って数え始めたことを、queue.json で待つ。
			testutil.Eventually(t, "idle の数え始め", func() bool {
				b, _ := os.ReadFile(g.Path)
				return strings.Contains(string(b), `"closable": [`) && strings.Contains(string(b), "srv-1")
			})
		}
	}
	testutil.Eventually(t, "自動クローズされる", func() bool { return g.closedCount() == 1 })
	cancel()
	wait() // 戻れば goroutine は残っていない（-race で確かめる）
}

// 取り直したあとに動き出していて close が invalid_state（working）になったときは、失敗として数えず（間も空けず・メモにも書かず）、idle を数え直す。
func TestAutoCloseWorkingLateIsNotAFailure(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.cl.err = apperr.New(apperr.InvalidState, "state", string(agent.StateWorking))
	g.idleFor(t, queue.IdleWindow)
	if g.cl.count() != 1 || g.closedCount() != 0 || len(g.notes.logLines()) != 0 || len(g.archiveEntries(t)) != 0 {
		t.Fatalf("閉じた = %v / queue.closed = %d / メモのログ = %v / archive = %v", g.cl.closed, g.closedCount(), g.notes.logLines(), g.archiveEntries(t))
	}
	g.cl.err = nil
	g.setState(finishedAt+queue.IdleWindow+time.Second, agent.StateIdle) // 間を空けずに、idle の数え直しのあとで試す
	g.pass(t)
	g.setState(finishedAt+2*queue.IdleWindow+time.Second, agent.StateIdle)
	g.pass(t)
	if g.closedCount() != 1 {
		t.Fatal("数え直して 5 分たったのに閉じない")
	}
}

// 受理したペインが shell に戻った（エージェントが終わった）・ペインが消えたときは、閉じるものが無いので対象にならない。
func TestAutoCloseTargetsOnlyIdlePanes(t *testing.T) {
	for name, set := range map[string]func(g *closeRig){
		"shell": func(g *closeRig) { g.setState(finishedAt, agent.StateShell) },
		"消えた": func(g *closeRig) {
			g.Clk.Advance(finishedAt - g.elapsed)
			g.Reg.editSnap(func(s *pane.Snapshot) {
				s.At = g.Clk.Now()
				s.Panes = s.Panes[1:] // T1 を除く
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			set(g)
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("targets = %+v", got)
			}
			g.setState(finishedAt+time.Hour, agent.StateIdle) // あとで idle のエージェントが現れても、前の依頼のものではない
			if got := g.Targets(g.Reg.get()); len(got) != 0 {
				t.Fatalf("targets = %+v", got)
			}
		})
	}
}

// idle に戻った受理済みのペインは、対象に移って queue.json に残り（再起動しても閉じ忘れない）、重複キーは外れる。
func TestAutoCloseTargetIsPersisted(t *testing.T) {
	g := newCloseRig(t)
	g.setState(finishedAt, agent.StateIdle)
	got := g.Targets(g.Reg.get())
	if len(got) != 1 || got[0].Pane != "%1" || got[0].QueueID == "" || got[0].ServerStart != "srv-1" || got[0].AgentPID != closePID || !got[0].AcceptedAt.Equal(g.accepted) {
		t.Fatalf("targets = %+v", got)
	}
	g.reopen(t)
	if again := g.Targets(g.Reg.get()); len(again) != 1 || again[0].QueueID != got[0].QueueID {
		t.Fatalf("再起動のあと: %+v", again)
	}
}
