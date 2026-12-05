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
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
)

// Issue #180 仕様 3: 控え（最終報告・メモ）が 1 つでも取れなかったら閉じず、closed: false と理由を 1 回だけ通知する。
// 理由はログとペインのメモのログにも残す。決めたあとは対象から外れ、試し直さない。
func TestAutoCloseArchiveFailureDoesNotClose(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason string
	}{
		{"最終報告のコピーに失敗", &archive.Error{Stage: archive.StageReport, Err: errors.New("disk full")}, queue.CloseArchiveReport},
		{"メモの退避に失敗", &archive.Error{Stage: archive.StageNote, Err: errors.New("disk full")}, queue.CloseArchiveNote},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newCloseRig(t)
			g.finish(t)
			g.arch.errs = []error{tc.err}
			g.idleFor(t, queue.IdleConfirm)
			g.setState(finishedAt+time.Hour, agent.StateIdle)
			g.pass(t)
			if g.cl.count() != 0 || g.arch.callCount() != 1 {
				t.Fatalf("控えが取れないのに閉じた・試し直した: 閉じた %v・控え %d 回", g.cl.closed, g.arch.callCount())
			}
			rs := g.Sink.idleReports()
			if len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != tc.reason || rs[0].ReportArchive != "" || rs[0].NoteArchive != "" {
				t.Fatalf("通知 = %+v", rs)
			}
			if lines := g.notes.logLines(); len(lines) != 1 || !strings.Contains(lines[0], tc.reason) || !strings.Contains(lines[0], "pane_close") {
				t.Fatalf("メモのログ = %v", lines)
			}
		})
	}
}

// メモがあるのに、その控えが取れたと確かめられない（控えのパスが無い）ときは、閉じない（note_archived: false を失敗として扱う）。
// 作った最終報告の控えは消す。
func TestAutoCloseNoteNotArchivedIsFailure(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.arch.dropNote = true
	g.idleFor(t, queue.IdleConfirm)
	rs := g.Sink.idleReports()
	if g.cl.count() != 0 || len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != queue.CloseArchiveNote {
		t.Fatalf("閉じた = %v / 通知 = %+v", g.cl.closed, rs)
	}
	if len(g.arch.discarded) != 1 {
		t.Fatalf("作った控えを消していない: %v", g.arch.discarded)
	}
	for _, name := range g.archiveEntries(t) {
		if strings.HasSuffix(name, ".md") {
			t.Fatalf("最終報告の控えが残った: %v", g.archiveEntries(t))
		}
	}
}

// 実ファイルで、archive/ に書けない（archive が通常ファイル）ときも、閉じない。
func TestAutoCloseRealArchiveFailureDoesNotClose(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	if err := os.WriteFile(filepath.Join(g.dir, archive.DirName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	g.idleFor(t, queue.IdleConfirm)
	rs := g.Sink.idleReports()
	if g.cl.count() != 0 || len(rs) != 1 || rs[0].CloseReason != queue.CloseArchiveReport {
		t.Fatalf("archive/ に書けないのに閉じた: %v / 通知 = %+v", g.cl.closed, rs)
	}
}

// 控えを取ったあとに close が失敗したら、控えは消し（元の最終報告はそのまま）、closed: false・close_failed を通知する。
func TestAutoCloseCloseFailureDiscardsArchive(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.cl.err = apperr.New(apperr.TmuxError)
	g.idleFor(t, queue.IdleConfirm)
	rs := g.Sink.idleReports()
	if len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != queue.CloseFailed || len(g.archiveEntries(t)) != 0 || len(g.arch.discarded) != 1 {
		t.Fatalf("通知 = %+v, archive = %v, discard = %d", rs, g.archiveEntries(t), len(g.arch.discarded))
	}
	if _, err := os.Stat(g.reportPath()); err != nil {
		t.Fatalf("元の最終報告が無い: %v", err)
	}
	if lines := g.notes.logLines(); len(lines) != 1 || !strings.Contains(lines[0], queue.CloseFailed) {
		t.Fatalf("メモのログ = %v", lines)
	}
}

// メモが無いペインは、メモの控えを作らず（NoteArchive は空）、最終報告の控えだけで閉じる。
func TestAutoCloseWithoutNote(t *testing.T) {
	g := newCloseRig(t)
	g.notes.note = nil
	g.finish(t)
	g.idleFor(t, queue.IdleConfirm)
	rs := g.Sink.idleReports()
	if len(rs) != 1 || !rs[0].Closed || rs[0].NoteArchive != "" || rs[0].ReportArchive == "" || len(g.archiveEntries(t)) != 1 {
		t.Fatalf("通知 = %+v, archive = %v", rs, g.archiveEntries(t))
	}
}

// 取り直したあとに動き出していて close が invalid_state（working）になったときは、失敗にせず（通知もメモにも書かず）、idle を数え直す。
func TestAutoCloseWorkingLateIsNotAFailure(t *testing.T) {
	g := newCloseRig(t)
	g.finish(t)
	g.cl.err = apperr.New(apperr.InvalidState, "state", string(agent.StateWorking))
	g.idleFor(t, queue.IdleConfirm)
	if g.cl.count() != 1 || len(g.Sink.idleReports()) != 0 || len(g.notes.logLines()) != 0 || len(g.archiveEntries(t)) != 0 {
		t.Fatalf("閉じた = %v / 通知 = %d / メモのログ = %v / archive = %v", g.cl.closed, len(g.Sink.idleReports()), g.notes.logLines(), g.archiveEntries(t))
	}
	g.cl.err = nil
	g.setState(finishedAt+queue.IdleConfirm+time.Second, agent.StateIdle) // idle の数え直しのあとで試す
	g.pass(t)
	g.setState(finishedAt+2*queue.IdleConfirm+time.Second, agent.StateIdle)
	g.pass(t)
	if g.closedCount() != 1 {
		t.Fatal("数え直して 15 秒たったのに閉じない")
	}
}
