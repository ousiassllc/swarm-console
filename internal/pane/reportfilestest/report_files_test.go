package reportfilestest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

func TestReportPathAndExists(t *testing.T) {
	if got := pane.ReportPath("/r", "work:B2"); got != "/r/work_B2.md" {
		t.Fatalf("got %q", got)
	}
	fsys := panetest.NewMemFS()
	if pane.ReportExists(fsys, "/r", "T1") {
		t.Fatal("無いのに存在扱い")
	}
	fsys.Put("/r/T1.md", "") // 空ファイルも存在扱い
	if !pane.ReportExists(fsys, "/r", "T1") {
		t.Fatal("空ファイルが存在扱いにならない")
	}
}

func TestArchiveReport(t *testing.T) {
	fsys := panetest.NewMemFS()
	now := time.Unix(1700000000, 0)
	if moved, err := pane.ArchiveReport(fsys, "/r", "work:B2", now); err != nil || moved {
		t.Fatalf("ファイルが無いのに moved=%v err=%v", moved, err)
	}
	fsys.Put("/r/work_B2.md", "報告")
	moved, err := pane.ArchiveReport(fsys, "/r", "work:B2", now)
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if mode, ok := fsys.DirMode("/r/archive"); !ok || mode != 0o700 {
		t.Fatalf("archive の権限 %v %v", mode, ok)
	}
	if !fsys.Has("/r/archive/work_B2-1700000000.md") || fsys.Has("/r/work_B2.md") {
		t.Fatalf("files = %v", fsys.Files())
	}
	// 同じ秒に同名があれば -1・-2 を足す。
	for i, want := range []string{"/r/archive/work_B2-1700000000-1.md", "/r/archive/work_B2-1700000000-2.md"} {
		fsys.Put("/r/work_B2.md", "報告"+string(rune('a'+i)))
		if _, err := pane.ArchiveReport(fsys, "/r", "work:B2", now); err != nil {
			t.Fatal(err)
		}
		if !fsys.Has(want) {
			t.Fatalf("%s が無い: %v", want, fsys.Files())
		}
	}
}

// P-30: 最終報告のリンクは辿らない。リンクは「無い」扱いで、アーカイブ先の重複判定にも辿らない。
func TestReportExistsDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, pane.ReportPath(dir, "T1")); err != nil {
		t.Fatal(err)
	}
	if pane.ReportExists(pane.OSReportFS{}, dir, "T1") {
		t.Fatal("リンクを辿って存在扱いにした")
	}
	if err := os.WriteFile(pane.ReportPath(dir, "T2"), []byte("報告"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !pane.ReportExists(pane.OSReportFS{}, dir, "T2") {
		t.Fatal("通常ファイルが存在扱いにならない")
	}
	// アーカイブ先に壊れたリンクがあっても、辿らずに「ある」と見て（Stat なら無いと見て上書きしてしまう）別名にする。
	now := time.Unix(1700000000, 0)
	if err := os.MkdirAll(filepath.Join(dir, "archive"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "archive", "T2-1700000000.md")); err != nil {
		t.Fatal(err)
	}
	if moved, err := pane.ArchiveReport(pane.OSReportFS{}, dir, "T2", now); err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "archive", "T2-1700000000-1.md")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("リンクを上書きせず -1 に移るはず: %v", err)
	}
}

// ReadHead は先頭だけを読み、リンク・ディレクトリ・無いファイルは fs.ErrNotExist（P-30。要点のパースの O_NOFOLLOW）。
func TestOSReportFSReadHead(t *testing.T) {
	dir := t.TempDir()
	fsys := pane.OSReportFS{}
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := fsys.ReadHead(filepath.Join(dir, "a.md"), 4); err != nil || string(got) != "0123" {
		t.Errorf("先頭 4 バイト = %q, %v", got, err)
	}
	if err := os.Symlink(filepath.Join(dir, "a.md"), filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link.md", "none.md", "."} {
		if _, err := fsys.ReadHead(filepath.Join(dir, name), 4); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: err = %v, want ErrNotExist", name, err)
		}
	}
}

// Issue #182: 自動クローズが置いた控えの場所へ最終報告を移して置き換え、新しい archive/ ファイルは足さない。権限は 0600。
func TestArchiveReportToReplacesCopy(t *testing.T) {
	fsys := panetest.NewMemFS()
	dst := "/r/archive/T1-1700000000.md"
	if moved, err := pane.ArchiveReportTo(fsys, "/r", "T1", dst); err != nil || moved {
		t.Fatalf("最終報告が無いのに moved=%v err=%v", moved, err)
	}
	fsys.Put(dst, "控え")
	if moved, err := pane.ArchiveReportTo(fsys, "/r", "T1", dst); err != nil || moved || !fsys.Has(dst) {
		t.Fatalf("最終報告が無いとき控えはそのまま: moved=%v err=%v", moved, err)
	}
	fsys.Put("/r/T1.md", "報告")
	moved, err := pane.ArchiveReportTo(fsys, "/r", "T1", dst)
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if got := fsys.Files(); len(got) != 1 || got[0] != dst {
		t.Fatalf("files = %v, want %s だけ", got, dst)
	}
	if mode := fsys.Mode(dst); mode != pane.ReportArchiveMode {
		t.Fatalf("mode = %v, want 0600", mode)
	}
}

// 控えの場所が archive/ の直下の .md でなければ、何も移さない（サーバーが組み立てたパス以外を受けない）。
func TestArchiveReportToRejectsOtherPlaces(t *testing.T) {
	for _, dst := range []string{"/r/T1.md", "/r/archive/sub/T1.md", "/r/archive/T1.note.json", "/etc/archive/T1.md", "/r/archive/../T1-1.md"} {
		fsys := panetest.NewMemFS()
		fsys.Put("/r/T1.md", "報告")
		if moved, err := pane.ArchiveReportTo(fsys, "/r", "T1", dst); err == nil || moved || !fsys.Has("/r/T1.md") {
			t.Errorf("%s: moved=%v err=%v files=%v", dst, moved, err, fsys.Files())
		}
	}
}

// 実ファイル：0644 の最終報告を 0600 の控えの上へ移すと、中身は最終報告、権限は 0600、元は消える。控えがリンクでもリンクを辿らず置き換える。
func TestOSReportFSArchiveReportToMode(t *testing.T) {
	dir := t.TempDir()
	archiveDir := filepath.Join(dir, "archive")
	if err := os.Mkdir(archiveDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(archiveDir, "T1-1700000000.md")
	if err := os.WriteFile(dst, []byte("控え"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pane.ReportPath(dir, "T1"), []byte("報告"), 0o644); err != nil { //nolint:gosec // エージェントが書く最終報告の権限（0644）を再現する
		t.Fatal(err)
	}
	moved, err := pane.ArchiveReportTo(pane.OSReportFS{}, dir, "T1", dst)
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	body, err := os.ReadFile(dst) //nolint:gosec // t.TempDir() の下のテスト用パス
	st, serr := os.Stat(dst)
	if err != nil || serr != nil || string(body) != "報告" || st.Mode().Perm() != 0o600 {
		t.Fatalf("body=%q mode=%v err=%v %v", body, st, err, serr)
	}
	if _, err := os.Lstat(pane.ReportPath(dir, "T1")); !os.IsNotExist(err) {
		t.Fatalf("元の最終報告が残っている: %v", err)
	}

	// Chmod は通常ファイルだけ（リンクを辿って別のファイルの権限を変えない）。
	target := filepath.Join(dir, "other")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(target, nil, 0o644); err != nil { //nolint:gosec // 権限が変わらないことを見るための 0644
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := (pane.OSReportFS{}).Chmod(link, 0o600); err == nil {
		t.Error("リンクの Chmod が通った")
	}
	if st, err := os.Stat(target); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("リンク先の権限が変わった: %v %v", st, err)
	}
}
