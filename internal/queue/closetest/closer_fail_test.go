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
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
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
			g := closerig.NewCloseRig(t)
			g.Finish(t)
			g.Arch.Errs = []error{tc.err}
			g.IdleFor(t, queue.IdleConfirm)
			g.SetState(closerig.FinishedAt+time.Hour, agent.StateIdle)
			g.Pass(t)
			if g.Cl.Count() != 0 || g.Arch.CallCount() != 1 {
				t.Fatalf("控えが取れないのに閉じた・試し直した: 閉じた %v・控え %d 回", g.Cl.Closed, g.Arch.CallCount())
			}
			rs := g.Sink.IdleReports()
			if len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != tc.reason || rs[0].ReportArchive != "" || rs[0].NoteArchive != "" {
				t.Fatalf("通知 = %+v", rs)
			}
			if lines := g.Notes.LogLines(); len(lines) != 1 || !strings.Contains(lines[0], tc.reason) || !strings.Contains(lines[0], "pane_close") {
				t.Fatalf("メモのログ = %v", lines)
			}
		})
	}
}

// メモがあるのに、その控えが取れたと確かめられない（控えのパスが無い）ときは、閉じない（note_archived: false を失敗として扱う）。
// 作った最終報告の控えは消す。
func TestAutoCloseNoteNotArchivedIsFailure(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.Arch.DropNote = true
	g.IdleFor(t, queue.IdleConfirm)
	rs := g.Sink.IdleReports()
	if g.Cl.Count() != 0 || len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != queue.CloseArchiveNote {
		t.Fatalf("閉じた = %v / 通知 = %+v", g.Cl.Closed, rs)
	}
	if len(g.Arch.Discarded) != 1 {
		t.Fatalf("作った控えを消していない: %v", g.Arch.Discarded)
	}
	for _, name := range g.ArchiveEntries(t) {
		if strings.HasSuffix(name, ".md") {
			t.Fatalf("最終報告の控えが残った: %v", g.ArchiveEntries(t))
		}
	}
}

// 実ファイルで、archive/ に書けない（archive が通常ファイル）ときも、閉じない。
func TestAutoCloseRealArchiveFailureDoesNotClose(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	if err := os.WriteFile(filepath.Join(g.Dir, archive.DirName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	g.IdleFor(t, queue.IdleConfirm)
	rs := g.Sink.IdleReports()
	if g.Cl.Count() != 0 || len(rs) != 1 || rs[0].CloseReason != queue.CloseArchiveReport {
		t.Fatalf("archive/ に書けないのに閉じた: %v / 通知 = %+v", g.Cl.Closed, rs)
	}
}

// 控えを取ったあとに close が失敗したら、控えは消し（元の最終報告はそのまま）、closed: false・close_failed を通知する。
func TestAutoCloseCloseFailureDiscardsArchive(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.Cl.Err = apperr.New(apperr.TmuxError)
	g.IdleFor(t, queue.IdleConfirm)
	rs := g.Sink.IdleReports()
	if len(rs) != 1 || rs[0].Closed || rs[0].CloseReason != queue.CloseFailed || len(g.ArchiveEntries(t)) != 0 || len(g.Arch.Discarded) != 1 {
		t.Fatalf("通知 = %+v, archive = %v, discard = %d", rs, g.ArchiveEntries(t), len(g.Arch.Discarded))
	}
	if _, err := os.Stat(g.ReportPath()); err != nil {
		t.Fatalf("元の最終報告が無い: %v", err)
	}
	if lines := g.Notes.LogLines(); len(lines) != 1 || !strings.Contains(lines[0], queue.CloseFailed) {
		t.Fatalf("メモのログ = %v", lines)
	}
}

// メモが無いペインは、メモの控えを作らず（NoteArchive は空）、最終報告の控えだけで閉じる。
func TestAutoCloseWithoutNote(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Notes.Note = nil
	g.Finish(t)
	g.IdleFor(t, queue.IdleConfirm)
	rs := g.Sink.IdleReports()
	if len(rs) != 1 || !rs[0].Closed || rs[0].NoteArchive != "" || rs[0].ReportArchive == "" || len(g.ArchiveEntries(t)) != 1 {
		t.Fatalf("通知 = %+v, archive = %v", rs, g.ArchiveEntries(t))
	}
}

// 取り直したあとに動き出していて close が invalid_state（working）になったときは、失敗にせず（通知もメモにも書かず）、idle を数え直す。
func TestAutoCloseWorkingLateIsNotAFailure(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	g.Cl.Err = apperr.New(apperr.InvalidState, "state", string(agent.StateWorking))
	g.IdleFor(t, queue.IdleConfirm)
	if g.Cl.Count() != 1 || len(g.Sink.IdleReports()) != 0 || len(g.Notes.LogLines()) != 0 || len(g.ArchiveEntries(t)) != 0 {
		t.Fatalf("閉じた = %v / 通知 = %d / メモのログ = %v / archive = %v", g.Cl.Closed, len(g.Sink.IdleReports()), g.Notes.LogLines(), g.ArchiveEntries(t))
	}
	g.Cl.Err = nil
	g.SetState(closerig.FinishedAt+queue.IdleConfirm+time.Second, agent.StateIdle) // idle の数え直しのあとで試す
	g.Pass(t)
	g.SetState(closerig.FinishedAt+2*queue.IdleConfirm+time.Second, agent.StateIdle)
	g.Pass(t)
	if g.ClosedCount() != 1 {
		t.Fatal("数え直して 15 秒たったのに閉じない")
	}
}
