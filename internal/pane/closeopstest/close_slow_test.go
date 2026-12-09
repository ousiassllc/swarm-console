package closeopstest

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// slowClearAgent は終了コマンドでシェルに戻るが、clear の Enter のあと、画面が「プロンプトだけ」になるまで
// delay かかる擬似エージェント（高負荷で描き直しが遅れる。Issue #187）。それまでは前の出力が残った画面。
// delay が負なら片付かない。
func (f *fixture) slowClearAgent(delay time.Duration) {
	var (
		last      string
		clearedAt time.Time
		cleared   bool
		settled   bool
	)
	f.env.Tmux.OnOp(func(o panetest.Op) {
		switch {
		case o.Kind == "literal":
			last = o.Text
		case o.Kind == "keys" && o.Keys[0] == "Enter":
			switch last {
			case "/exit":
				f.becomeShell("終了しました\n" + panetest.ScreenShell())
			case "cd ~":
				f.becomeShell("終了しました\n~ $ ")
			case "clear":
				cleared, clearedAt = true, f.env.Clock.Now()
				f.becomeShell("終了しました\n~ $ ")
			}
		}
	})
	f.env.Tmux.OnCapture(func() {
		if cleared && !settled && delay >= 0 && f.env.Clock.Now().Sub(clearedAt) >= delay {
			settled = true
			f.becomeShell("~ $ ")
		}
	})
}

// 高負荷で clear のあとの画面が accept_timeout（10 秒）を超えて遅れて片付いても、閉じたなら ok: true・メモは履歴に 1 つだけ（Issue #187）。
func TestCloseSlowClearStillClosesAndArchivesOnce(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	f.env.Notes.SetSummary("%0", notes.Summary{From: "agent-b"})
	f.slowClearAgent(f.env.Cfg.AcceptTimeout + 5*time.Second)
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.State != agent.StateShell || !res.NoteArchived {
		t.Fatalf("res = %+v", res)
	}
	if a := f.env.Notes.Archives(); len(a) != 1 || a[0].ClosedBy != notes.ClosedByPaneClose {
		t.Fatalf("archives = %+v", a)
	}
}

// 本当に片付かなかったときは ok: false・メモはペインに残る。そのあとで片付いてから呼び直すと ok: true・note_archived: true で、
// 続けて呼び直してもメモを失わない（2 回目以降も true）。
func TestCloseNeverSettlesKeepsNoteThenRetryArchivesOnce(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	f.env.Notes.SetSummary("%0", notes.Summary{From: "agent-b"})
	f.slowClearAgent(-1)
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || res.NoteArchived || len(f.env.Notes.Archives()) != 0 {
		t.Fatalf("res = %+v archives = %v", res, f.env.Notes.Archives())
	}
	if elapsed := f.env.Clock.Now().Sub(panetest.T0); elapsed < f.env.Cfg.StartTimeout {
		t.Fatalf("上限（%v）より前に諦めた: %v", f.env.Cfg.StartTimeout, elapsed)
	}

	f.closingAgent() // 今度は普通に片付く（ペインはもう shell）
	f.env.Tmux.SetScreen("%0", panetest.ScreenShell())
	for range 2 {
		res, err = run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
		// 1 回目で履歴へ移し、2 回目は移すメモがない（Archive は moved=false）が、閉じた印で note_archived は true のまま。
		if err != nil || !res.OK || !res.NoteArchived {
			t.Fatalf("res = %+v err = %v", res, err)
		}
	}
}

// 終了が accept_timeout（10 秒）を超えて遅れても、start_timeout の範囲で shell に戻れば ok: true・メモは履歴へ移る（Issue #187）。
func TestCloseExitLaterThanAcceptTimeoutStillCloses(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	f.env.Notes.SetSummary("%0", notes.Summary{From: "agent-b"})
	polls := int((f.env.Cfg.AcceptTimeout + 5*time.Second) / (500 * time.Millisecond)) // refreshStep 500 ms
	typed := f.lateExitingAgent(polls)
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.NoteArchived || len(*typed) != 0 || len(f.env.Notes.Archives()) != 1 {
		t.Fatalf("res = %+v typed = %v archives = %v", res, *typed, f.env.Notes.Archives())
	}
}
