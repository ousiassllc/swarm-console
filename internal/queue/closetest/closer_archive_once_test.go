package closetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// Issue #182: 自動クローズが閉じる前に置いた控えを、pane_close（実際の ArchiveReportTo）が置き換える。
// 閉じたあとの archive/ に最終報告は 1 つだけで、pane.idle_report の report_archive のパスがそのファイル、権限は 0600。
func TestAutoCloseLeavesOneReportArchive(t *testing.T) {
	g := closerig.NewCloseRig(t)
	g.Finish(t)
	if err := os.Chmod(g.ReportPath(), 0o644); err != nil { //nolint:gosec // エージェントが書いた最終報告の権限（0644）を再現する
		t.Fatal(err)
	}
	var gotRef pane.Ref
	g.Cl.Hook = func(ref pane.Ref) { // pane_close の最終報告の移動
		gotRef = ref
		if _, err := pane.ArchiveReportTo(pane.OSReportFS{}, g.Dir, ref.Pos, ref.ReportArchive); err != nil {
			t.Errorf("ArchiveReportTo: %v", err)
		}
	}
	g.IdleFor(t, queue.IdleConfirm)

	rs := g.Sink.IdleReports()
	if len(rs) != 1 || !rs[0].Closed {
		t.Fatalf("通知 = %+v", rs)
	}
	if gotRef.ReportArchive == "" || gotRef.ReportArchive != rs[0].ReportArchive {
		t.Fatalf("pane_close に渡した控え = %q, 通知の report_archive = %q", gotRef.ReportArchive, rs[0].ReportArchive)
	}
	var mds []string
	for _, n := range g.ArchiveEntries(t) {
		if strings.HasSuffix(n, ".md") {
			mds = append(mds, n)
		}
	}
	if len(mds) != 1 || filepath.Join(g.Dir, "archive", mds[0]) != rs[0].ReportArchive {
		t.Fatalf("archive/ の最終報告 = %v, want %s だけ", mds, rs[0].ReportArchive)
	}
	st, err := os.Stat(rs[0].ReportArchive)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("控えの権限 = %v, %v; want 0600", st, err)
	}
	if _, err := os.Lstat(g.ReportPath()); !os.IsNotExist(err) {
		t.Errorf("元の最終報告が残っている: %v", err)
	}
}

// Issue #183: 閉じた通知の note_archived は pane_close の note_archived（メモを履歴へ移したか）と同じ。
func TestAutoCloseReportsNoteArchived(t *testing.T) {
	for _, tc := range []struct {
		name     string
		noteKept bool
		want     bool
	}{
		{name: "履歴へ移せた", want: true},
		{name: "履歴へ移せなかった（控えは取れている）", noteKept: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := closerig.NewCloseRig(t)
			g.Cl.NoteKept = tc.noteKept
			g.Finish(t)
			g.IdleFor(t, queue.IdleConfirm)
			rs := g.Sink.IdleReports()
			if len(rs) != 1 || !rs[0].Closed || rs[0].NoteArchive == "" {
				t.Fatalf("通知 = %+v", rs)
			}
			if rs[0].NoteArchived != tc.want {
				t.Errorf("NoteArchived = %v, want %v", rs[0].NoteArchived, tc.want)
			}
		})
	}
}

// メモが無いペインを閉じたときと、閉じなかったときは note_archived: false（note_archive も ""）。
func TestAutoCloseNoteArchivedFalseWithoutNoteOrWhenKept(t *testing.T) {
	t.Run("メモが無い", func(t *testing.T) {
		g := closerig.NewCloseRig(t)
		g.Notes.Note = nil
		g.Cl.NoteKept = true // メモが無ければ pane_close も false を返す
		g.Finish(t)
		g.IdleFor(t, queue.IdleConfirm)
		rs := g.Sink.IdleReports()
		if len(rs) != 1 || !rs[0].Closed || rs[0].NoteArchive != "" || rs[0].NoteArchived {
			t.Fatalf("通知 = %+v", rs)
		}
	})
	t.Run("閉じなかった", func(t *testing.T) {
		g := closerig.NewCloseRig(t)
		g.WriteReportBody(t, strings.Replace(closerig.DoneReport, "完了", "判断待ち", 1), g.Accepted.Add(closerig.ReportAt))
		g.IdleFor(t, queue.IdleConfirm)
		rs := g.Sink.IdleReports()
		if len(rs) != 1 || rs[0].Closed || rs[0].NoteArchived || g.Cl.Count() != 0 {
			t.Fatalf("通知 = %+v", rs)
		}
	})
}
