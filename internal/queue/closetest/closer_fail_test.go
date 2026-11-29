package closetest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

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
