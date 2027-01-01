package closetest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// 閉じる前の控え（FileArchiver。Issue #177 決定事項 7）：パスはサーバーが組み立て、リンクは辿らず、上書きしない。

var archiveAt = time.Date(2026, 11, 29, 10, 5, 0, 0, time.UTC)

func archiveSetup(t *testing.T) (archive.FileArchiver, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(pane.ReportPath(dir, "T1"), []byte("report body"), 0o600); err != nil {
		t.Fatal(err)
	}
	return archive.FileArchiver{ReportDir: dir}, dir
}

func req(note *notes.Note) archive.Request {
	return archive.Request{PaneID: "%1", Pos: "T1", QueueID: "q_" + strings.Repeat("a", 32), At: archiveAt, Note: note}
}

// 最終報告は archive/<位置>-<unix 秒>.md（0600）にコピー（元は残る）、archive/ は 0700。位置の `:` は `_`（P-11）。
func TestFileArchiverCopiesReportAndWritesNote(t *testing.T) {
	a, dir := archiveSetup(t)
	res, err := a.Archive(context.Background(), req(&notes.Note{Repo: "o/r", Log: []notes.LogEntry{}}))
	if err != nil {
		t.Fatal(err)
	}
	stem := pane.ArchiveStem("T1", archiveAt)
	if res.Report != filepath.Join(dir, "archive", stem+".md") || res.Note != filepath.Join(dir, "archive", stem+".note.json") {
		t.Fatalf("res = %+v", res)
	}
	if b, _ := os.ReadFile(res.Report); string(b) != "report body" {
		t.Errorf("控え = %q", b)
	}
	if b, err := os.ReadFile(pane.ReportPath(dir, "T1")); err != nil || string(b) != "report body" {
		t.Errorf("元の最終報告 = %q, %v", b, err)
	}
	for p, want := range map[string]os.FileMode{res.Report: 0o600, res.Note: 0o600, filepath.Join(dir, "archive"): 0o700} {
		if got := closerig.FileMode(t, p); got != want {
			t.Errorf("%s = %o, want %o", p, got, want)
		}
	}
	if got := pane.ArchiveStem("work:T1", archiveAt); strings.ContainsAny(got, ":/") {
		t.Errorf("stem = %q", got)
	}
}

// 同じ名前がすでにあっても上書きせず、-1・-2… の別名にする。
func TestFileArchiverNeverOverwrites(t *testing.T) {
	a, dir := archiveSetup(t)
	stem := pane.ArchiveStem("T1", archiveAt)
	if err := os.MkdirAll(filepath.Join(dir, "archive"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "archive", stem+".md")
	if err := os.WriteFile(old, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := a.Archive(context.Background(), req(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Report != filepath.Join(dir, "archive", stem+"-1.md") || res.Note != "" {
		t.Errorf("res = %+v", res)
	}
	if b, _ := os.ReadFile(old); string(b) != "old" { //nolint:gosec // テストの一時ディレクトリ内の固定名
		t.Errorf("既存の控えが書き換わった: %q", b)
	}
	res2, err := a.Archive(context.Background(), req(nil))
	if err != nil || res2.Report != filepath.Join(dir, "archive", stem+"-2.md") {
		t.Errorf("2 回目 = %+v, %v", res2, err)
	}
}

// 最終報告がシンボリックリンクなら、リンク先を読まず、控えも作らない。
func TestFileArchiverDoesNotFollowReportSymlink(t *testing.T) {
	a, dir := archiveSetup(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pane.ReportPath(dir, "T1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, pane.ReportPath(dir, "T1")); err != nil {
		t.Fatal(err)
	}
	_, err := a.Archive(context.Background(), req(nil))
	var ae *archive.Error
	if err == nil || !errors.As(err, &ae) || ae.Stage != archive.StageReport {
		t.Fatalf("err = %v", err)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "archive")); len(es) != 0 {
		t.Errorf("控えができた: %v", es)
	}
}

// archive/ がシンボリックリンクなら、辿って書かず、エラーにする。
func TestFileArchiverRejectsArchiveSymlink(t *testing.T) {
	a, dir := archiveSetup(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "archive")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Archive(context.Background(), req(nil)); err == nil {
		t.Fatal("リンクの archive/ に書いた")
	}
	if es, _ := os.ReadDir(outside); len(es) != 0 {
		t.Errorf("リンク先に書いた: %v", es)
	}
}

// メモの控えが書けなかったら、先に作った最終報告の控えも消す（片方だけ残さない）。
func TestFileArchiverNoteFailureRemovesReportCopy(t *testing.T) {
	a, dir := archiveSetup(t)
	stem := pane.ArchiveStem("T1", archiveAt)
	if err := os.MkdirAll(filepath.Join(dir, "archive", stem+".note.json"), 0o700); err != nil { // 同じ名前のメモの控えが書けない
		t.Fatal(err)
	}
	_, err := a.Archive(context.Background(), req(&notes.Note{Log: []notes.LogEntry{}}))
	var ae *archive.Error
	if err == nil || !errors.As(err, &ae) || ae.Stage != archive.StageNote {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "archive", stem+".md")); !os.IsNotExist(err) {
		t.Errorf("最終報告の控えが残っている: %v", err)
	}
}

// 上限を超える最終報告は控えず（閉じない側）、作りかけも残さない。
func TestFileArchiverRejectsHugeReport(t *testing.T) {
	a, dir := archiveSetup(t)
	f, err := os.OpenFile(pane.ReportPath(dir, "T1"), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(archive.MaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := a.Archive(context.Background(), req(nil)); err == nil {
		t.Fatal("上限を超えた最終報告を控えた")
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "archive")); len(es) != 0 {
		t.Errorf("作りかけが残っている: %v", es)
	}
}

// Discard は控えだけを消す。
func TestFileArchiverDiscard(t *testing.T) {
	a, dir := archiveSetup(t)
	res, err := a.Archive(context.Background(), req(&notes.Note{Log: []notes.LogEntry{}}))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Discard(res); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "archive")); len(es) != 0 {
		t.Errorf("残っている: %v", es)
	}
	if _, err := os.Stat(pane.ReportPath(dir, "T1")); err != nil {
		t.Errorf("元の最終報告が消えた: %v", err)
	}
	if err := a.Discard(res); err != nil { // 2 回目は何もしない
		t.Errorf("2 回目: %v", err)
	}
}
