package closetest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autoclose"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
)

// Issue #180 仕様 2・3・4: 状態: 完了・受理後の最終報告・入力待ちを 15 秒あけて 2 回・ジョブ行無しなら、
// 最終報告とメモを archive/ に控えてから pane_close と同じ経路で閉じ、pane.idle_report を 1 回だけ（closed: true で）出す。
func TestAutoCloseWhenDoneIdleTwiceWithoutJobs(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	var atClose []string
	g.cl.hook = func(pane.Ref) { atClose = g.archiveEntries(t) } // 閉じる時点で、控えはもうある
	g.idleFor(t, queue.IdleConfirm)

	if g.cl.count() != 1 || g.cl.closed[0] != closePane {
		t.Fatalf("閉じた = %v", g.cl.closed)
	}
	if len(atClose) != 2 {
		t.Fatalf("閉じる時点の archive/ = %v, want 最終報告とメモの 2 つ", atClose)
	}
	rs := g.Sink.idleReports()
	if len(rs) != 1 {
		t.Fatalf("通知 = %d 件, want 1", len(rs))
	}
	r := rs[0]
	if !r.Closed || r.CloseReason != queue.CloseDone || r.Summary.Status != reportsummary.StatusDone || !r.Summary.OK {
		t.Errorf("closed = %v, reason = %q, summary = %+v", r.Closed, r.CloseReason, r.Summary)
	}
	if r.Pane != closePane || r.PaneID != "%1" || r.Repo != "o/r" || r.Skill != "issue-sweep" || len(r.Issues) != 1 || r.Issues[0] != 172 || r.Title != "t" || r.QueueID == "" {
		t.Errorf("report = %+v", r)
	}
	if !r.AcceptedAt.Equal(g.accepted) || !r.IdleSince.Equal(g.accepted.Add(finishedAt)) || r.ReportPath != g.reportPath() {
		t.Errorf("accepted = %v, idle = %v, report_path = %q", r.AcceptedAt, r.IdleSince, r.ReportPath)
	}
	stem := pane.ArchiveStem(closePane, g.accepted.Add(finishedAt+queue.IdleConfirm))
	wantReport := filepath.Join(g.dir, "archive", stem+".md")
	wantNote := filepath.Join(g.dir, "archive", stem+".note.json")
	if r.ReportArchive != wantReport || r.NoteArchive != wantNote {
		t.Errorf("パス = %q, %q; want %q, %q", r.ReportArchive, r.NoteArchive, wantReport, wantNote)
	}
	body, err := os.ReadFile(r.ReportArchive)
	if err != nil || string(body) != doneReport {
		t.Errorf("控えの最終報告 = %q, %v", body, err)
	}
	var nf struct {
		PaneID  string `json:"pane_id"`
		QueueID string `json:"queue_id"`
		Note    struct {
			Repo string `json:"repo"`
		} `json:"note"`
	}
	raw, err := os.ReadFile(r.NoteArchive)
	if err != nil || json.Unmarshal(raw, &nf) != nil || nf.Note.Repo != "o/r" || nf.PaneID != "%1" || nf.QueueID != r.QueueID {
		t.Errorf("控えのメモ = %s, %v", raw, err)
	}
	// 決めたあとは対象から外れ、何度見ても通知は増えない。
	g.setState(finishedAt+time.Hour, agent.StateIdle)
	g.pass(t)
	if len(g.Sink.idleReports()) != 1 || len(g.Targets(g.Reg.get())) != 0 {
		t.Fatalf("決めたあとに通知が増えた・対象に残った: %d", len(g.Sink.idleReports()))
	}
}

// 待てば満たすかもしれない間（入力待ちが 1 回だけ・最終報告がまだ・ジョブ行がある・idle でない）は、閉じず、通知も出さない。
// 崩した条件だけを直すと、同じ流れで閉じる（ほかの条件は満たしていた）。
func TestAutoCloseWaitsUntilReady(t *testing.T) {
	cases := []struct {
		name string
		// idle は 2 回目に idle を見るまでの間（既定は IdleConfirm ちょうど）。
		idle time.Duration
		// state は 2 回目に見せる状態（空なら idle）。
		state   agent.State
		breakIt func(t *testing.T, g *closeRig)
		fix     func(t *testing.T, g *closeRig)
	}{
		{name: "入力待ちの 2 回目が 15 秒に 1 秒足りない", idle: queue.IdleConfirm - time.Second},
		{name: "最終報告が無い", breakIt: func(t *testing.T, g *closeRig) { rm(t, g.reportPath()) }, fix: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "最終報告が受理より前のまま", breakIt: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(-time.Second)) }, fix: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "最終報告が受理と同時刻（後ではない）", breakIt: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted) }, fix: func(t *testing.T, g *closeRig) { g.writeReport(t, g.accepted.Add(time.Nanosecond)) }},
		{name: "最終報告がシンボリックリンク", breakIt: func(t *testing.T, g *closeRig) {
			target := filepath.Join(t.TempDir(), "target.md")
			if err := os.WriteFile(target, []byte(doneReport), 0o600); err != nil {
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
		{name: "最終報告がディレクトリ", breakIt: func(t *testing.T, g *closeRig) {
			rm(t, g.reportPath())
			if err := os.Mkdir(g.reportPath(), 0o700); err != nil {
				t.Fatal(err)
			}
		}, fix: func(t *testing.T, g *closeRig) { rm(t, g.reportPath()); g.writeReport(t, g.accepted.Add(reportAt)) }},
		{name: "バックグラウンドのジョブの行がある", breakIt: func(_ *testing.T, g *closeRig) { g.probe.SetJobs(true) }, fix: func(_ *testing.T, g *closeRig) { g.probe.SetJobs(false) }},
		{name: "質問中（asking）", state: agent.StateAsking},
		{name: "止まっている（stalled）", state: agent.StateStalled},
		{name: "状態が分からない（unknown）", state: agent.StateUnknown},
		{name: "作業中（working）", state: agent.StateWorking},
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
				idle = queue.IdleConfirm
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
			if g.cl.count() != 0 || len(g.Sink.idleReports()) != 0 || len(g.archiveEntries(t)) != 0 || g.arch.callCount() != 0 {
				t.Fatalf("閉じた = %v / 通知 = %d / archive = %v", g.cl.closed, len(g.Sink.idleReports()), g.archiveEntries(t))
			}
			if tc.fix == nil {
				return
			}
			tc.fix(t, g)
			g.setState(finishedAt+idle+time.Minute, agent.StateIdle)
			g.pass(t)
			if g.cl.count() != 1 || g.closedCount() != 1 || len(g.Sink.idleReports()) != 1 {
				t.Fatalf("直したのに閉じない: 閉じた = %v / 通知 = %+v", g.cl.closed, g.Sink.idleReports())
			}
		})
	}
}

// Issue #180 仕様 1・7: 状態行が「完了」でない（判断待ち・失敗・無い・ほかの値・要点が読めない）ときは、開けたまま閉じない。
// 閉じないと決めた通知（closed: false と理由）を 1 回だけ出し、対象から外す（何度見ても、通知は増えない）。「結果」の自由文は読まない。
func TestAutoCloseKeepsPaneOpenUnlessStatusDone(t *testing.T) {
	block := func(status string) string {
		return "## 要点\n" + status + "- やったこと: a\n- 結果: 完了しました。CI 緑\n- 悠太さんに聞きたいこと: なし\n- 次の一手: なし\n"
	}
	for _, tc := range []struct {
		name, body, reason, status string
	}{
		{"判断待ち", block("- 状態: 判断待ち\n"), queue.CloseStatusPending, "判断待ち"},
		{"失敗", block("- 状態: 失敗\n"), queue.CloseStatusFailed, "失敗"},
		{"状態行が無い（結果に完了と書いてあっても）", block(""), queue.CloseStatusMissing, ""},
		{"固定の 3 つ以外", block("- 状態: 完了（たぶん）\n"), queue.CloseStatusUnknown, "完了（たぶん）"},
		{"要点が無い", "状態: 完了\n本文だけ\n", queue.CloseStatusMissing, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newCloseRig(t)
			g.writeReportBody(t, tc.body, g.accepted.Add(reportAt))
			g.idleFor(t, queue.IdleConfirm)
			g.setState(finishedAt+time.Hour, agent.StateIdle)
			g.pass(t)
			if g.cl.count() != 0 || g.arch.callCount() != 0 || len(g.archiveEntries(t)) != 0 {
				t.Fatalf("閉じた = %v / archive = %v", g.cl.closed, g.archiveEntries(t))
			}
			rs := g.Sink.idleReports()
			if len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != tc.reason || rs[0].Summary.Status != tc.status || rs[0].ReportArchive != "" {
				t.Fatalf("通知 = %+v", rs)
			}
			if len(g.Targets(g.Reg.get())) != 0 {
				t.Fatal("閉じないと決めたのに対象に残った")
			}
		})
	}
}

// ジョブ行を読めないエージェント（JobProbe を持たない）のペインは、閉じない（閉じないと決めて通知する）。
func TestAutoCloseUnobservableAgentKeepsOpen(t *testing.T) {
	g := newCloseRig(t)
	g.closer = g.newCloser(func(o *autoclose.CloserOptions) { o.Adapters = map[string]agent.Adapter{} })
	g.finish(t)
	g.idleFor(t, queue.IdleConfirm)
	rs := g.Sink.idleReports()
	if g.cl.count() != 0 || len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != queue.CloseUnobservable {
		t.Fatalf("閉じた = %v / 通知 = %+v", g.cl.closed, rs)
	}
}

// 受理したときと別のペイン（tmux サーバーの再起動で ID が使い回された・利用者がエージェントを起動し直した）かもしれないときは、閉じない。
func TestAutoCloseDoesNotCloseAnotherPane(t *testing.T) {
	for name, change := range map[string]func(g *closeRig){
		"tmux サーバーが起動し直された": func(g *closeRig) { g.Reg.editSnap(func(s *pane.Snapshot) { s.ServerStart = "srv-2" }) },
		"エージェントの pid が違う":   func(g *closeRig) { g.Reg.edit(closePane, func(p *pane.PaneState) { p.AgentPID = closePID + 1 }) },
	} {
		t.Run(name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.setState(finishedAt, agent.StateIdle)
			g.pass(t) // 対象になる
			change(g)
			for _, d := range []time.Duration{queue.IdleConfirm, 2 * queue.IdleConfirm, time.Hour} {
				g.setState(finishedAt+d, agent.StateIdle)
				g.pass(t)
			}
			if g.cl.count() != 0 || g.arch.callCount() != 0 || len(g.Sink.idleReports()) != 0 {
				t.Fatalf("別のペインかもしれないのに閉じた・通知した: %v", g.cl.closed)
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
