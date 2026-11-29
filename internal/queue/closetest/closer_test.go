package closetest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/queue"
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
