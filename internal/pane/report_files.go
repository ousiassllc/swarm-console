package pane

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ReportFS は最終報告ファイルの出入り（ER §7）。テストではメモリ上の実装に差し替える。
// Lstat はシンボリックリンクを辿らない（P-30。リンク先の有無・更新時刻を見せない）。
type ReportFS interface {
	Lstat(path string) (fs.FileInfo, error)
	// ReadHead は最終報告ファイルの先頭を最大 limit バイト読む（要点のパース用）。通常のファイルでなければ（無い・リンク・ディレクトリ）
	// fs.ErrNotExist を返す。
	ReadHead(path string, limit int) ([]byte, error)
	MkdirAll(path string, perm os.FileMode) error
	Rename(oldPath, newPath string) error
}

// OSReportFS は os パッケージによる ReportFS。
type OSReportFS struct{}

// Lstat は os.Lstat（リンクを辿らない）。
func (OSReportFS) Lstat(path string) (fs.FileInfo, error) { return os.Lstat(path) }

// ReadHead は ReadReportHead（リンクは辿らない。P-30）。
func (OSReportFS) ReadHead(path string, limit int) ([]byte, error) {
	data, _, ok, err := ReadReportHead(path, limit)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data, nil
}

// ReadReportHead は最終報告ファイルの先頭を最大 limit バイト読み、更新時刻を返す。通常ファイルでなければ（無い・リンク・ディレクトリ）ok=false。
// エージェントが書く場所なので、リンクをたどって別のファイルを読まない（O_NOFOLLOW。P-30）。FIFO などで固まらないよう O_NONBLOCK で開く。
func ReadReportHead(path string, limit int) (data []byte, mtime time.Time, ok bool, err error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // report_dir 配下の固定形式のパス
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ELOOP) {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if !st.Mode().IsRegular() {
		return nil, time.Time{}, false, nil
	}
	data, err = io.ReadAll(io.LimitReader(f, int64(limit)))
	if err != nil {
		return nil, time.Time{}, false, err
	}
	return data, st.ModTime(), true, nil
}

// MkdirAll は os.MkdirAll。
func (OSReportFS) MkdirAll(path string, perm os.FileMode) error { return os.MkdirAll(path, perm) }

// Rename は os.Rename。
func (OSReportFS) Rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }

// reportBase は位置をファイル名にしたもの。位置の `:` は `_`（P-11）。パスを抜け出せる `/` も `_` にする。
func reportBase(pos string) string {
	return strings.NewReplacer(":", "_", "/", "_", `\`, "_").Replace(pos)
}

// ReportPath は最終報告ファイルのパス（<dir>/<位置>.md）。
func ReportPath(dir, pos string) string {
	return filepath.Join(dir, reportBase(pos)+".md")
}

// ReportExists は最終報告ファイルが（空でも）通常ファイルとしてあるか。シンボリックリンクは「無い」（P-30）。
func ReportExists(f ReportFS, dir, pos string) bool {
	fi, err := f.Lstat(ReportPath(dir, pos))
	return err == nil && fi.Mode().IsRegular()
}

// ArchiveStem は archive/ に置くファイル名の拡張子の前（<位置>-<unix 秒>）。ArchiveReport と、自動クローズの控え（P-129）が同じ規則を使う。
func ArchiveStem(pos string, now time.Time) string {
	return reportBase(pos) + "-" + strconv.FormatInt(now.Unix(), 10)
}

// ArchiveReport は古い最終報告ファイルを <dir>/archive/<位置>-<unix 秒>.md へ移す（P-11）。
// ディレクトリは 0700 で作り、同名があれば拡張子の前に -1・-2… を足す。ファイルが無ければ moved=false。
func ArchiveReport(f ReportFS, dir, pos string, now time.Time) (moved bool, err error) {
	if !ReportExists(f, dir, pos) {
		return false, nil
	}
	archive := filepath.Join(dir, "archive")
	if err := f.MkdirAll(archive, 0o700); err != nil {
		return false, fmt.Errorf("pane: アーカイブ先を作れません: %w", err)
	}
	stem := ArchiveStem(pos, now)
	dst := filepath.Join(archive, stem+".md")
	for i := 1; ; i++ {
		if _, err := f.Lstat(dst); err != nil {
			break
		}
		dst = filepath.Join(archive, stem+"-"+strconv.Itoa(i)+".md")
	}
	if err := f.Rename(ReportPath(dir, pos), dst); err != nil {
		return false, fmt.Errorf("pane: 最終報告を移せません: %w", err)
	}
	return true, nil
}
