package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

const (
	// ArchiveDirName は控えを置く、report_dir の下のフォルダ名（pane_close・dispatch が古い最終報告を移す先と同じ。P-11）。
	ArchiveDirName = "archive"
	// MaxArchiveBytes は控える最終報告の大きさの上限。超えたら控えられず（閉じず）、理由はログとペインのメモのログに残る。
	MaxArchiveBytes = 16 << 20

	archiveDirMode  = 0o700
	archiveFileMode = 0o600
	// archiveNameTries は同じ名前がすでにあるとき、-1・-2… と別名を試す回数の上限。
	archiveNameTries = 100
)

// ArchiveStage は ArchiveError.Stage。どちらも、閉じる前の控えが取れなかったこと。
const (
	StageReport = "report" // 最終報告を archive/ へコピーできなかった
	StageNote   = "note"   // メモを archive/ へ書き出せなかった
)

// ArchiveRequest は閉じる前の控えの依頼。
type ArchiveRequest struct {
	PaneID  string
	Pos     string // 最終報告のファイル名になる位置（Target.PanePos）
	QueueID string
	At      time.Time
	Note    *notes.Note // メモが無ければ nil（メモの控えは作らない）
}

// ArchiveResult は控えのパス。サーバーが組み立てたものだけ（最終報告・メモの中身ではない）。
type ArchiveResult struct {
	Report string
	Note   string // メモが無ければ ""
}

// ArchiveError は控えが取れなかったこと。Stage は StageReport か StageNote。
type ArchiveError struct {
	Stage string
	Err   error
}

func (e *ArchiveError) Error() string {
	return "queue: 控え（" + e.Stage + "）を作れません: " + e.Err.Error()
}
func (e *ArchiveError) Unwrap() error { return e.Err }

// Archiver は閉じる前に、最終報告とメモを控える（Issue #177 決定事項 7）。
// 控えは両方そろったときだけ成功とし、片方だけが残らないようにする（失敗したら作ったものを消す）。
type Archiver interface {
	Archive(ctx context.Context, req ArchiveRequest) (ArchiveResult, error)
	// Discard は Archive で作った控えを消す（そのあと閉じられなかったとき。元の最終報告はそのまま残っているので、控えを溜めない）。
	Discard(res ArchiveResult) error
}

// FileArchiver は report_dir の下の archive/ に控えを置く Archiver。
//
// パスはサーバーが組み立てる（<report_dir>/archive/<位置>-<unix 秒>[-n].md と同じ名前の .note.json）。入力から組み立てたパスは使わない。
// archive/ は 0700、ファイルは 0600。コピー元の最終報告・コピー先は、どちらもシンボリックリンクを辿らない
// （元は O_NOFOLLOW で開いて通常ファイルだけを読む。先は O_EXCL で作り、同じ名前があれば上書きせず -1・-2… の別名にする）。
// archive/ 自体がリンクや通常ファイルなら、使わずエラーにする。git は使わない。
type FileArchiver struct{ ReportDir string }

var _ Archiver = FileArchiver{}

// Archive は最終報告を archive/<位置>-<unix 秒>.md へコピーし、メモがあれば同じ名前の .note.json に書き出す。
func (a FileArchiver) Archive(_ context.Context, req ArchiveRequest) (ArchiveResult, error) {
	dir, err := a.ensureDir()
	if err != nil {
		return ArchiveResult{}, &ArchiveError{Stage: StageReport, Err: err}
	}
	var res ArchiveResult
	if res.Report, err = copyReport(pane.ReportPath(a.ReportDir, req.Pos), dir, pane.ArchiveStem(req.Pos, req.At)); err != nil {
		return ArchiveResult{}, &ArchiveError{Stage: StageReport, Err: err}
	}
	if req.Note == nil {
		return res, nil
	}
	if res.Note, err = writeNote(res.Report, req); err != nil {
		_ = os.Remove(res.Report)
		return ArchiveResult{}, &ArchiveError{Stage: StageNote, Err: err}
	}
	return res, nil
}

// Discard は res のファイルを消す（無ければ何もしない）。
func (a FileArchiver) Discard(res ArchiveResult) error {
	var errs []error
	for _, p := range []string{res.Report, res.Note} {
		if p == "" {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ensureDir は archive/ を（無ければ 0700 で）用意して返す。リンク・通常ファイルなら使わない。
func (a FileArchiver) ensureDir() (string, error) {
	dir := filepath.Join(a.ReportDir, ArchiveDirName)
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(dir, archiveDirMode); err != nil {
			return "", fmt.Errorf("archive を作れません: %w", err)
		}
		return dir, nil
	case err != nil:
		return "", fmt.Errorf("archive を調べられません: %w", err)
	case !fi.IsDir():
		return "", errors.New("archive がディレクトリではありません（リンクは辿りません）")
	}
	return dir, nil
}

// copyReport は src（最終報告）を dir/<stem>.md へコピーしてそのパスを返す。src は通常ファイルだけ（リンクは辿らない）。
func copyReport(src, dir, stem string) (string, error) {
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // report_dir 配下の固定形式のパス（pane.ReportPath）
	if err != nil {
		return "", fmt.Errorf("最終報告を開けません: %w", err)
	}
	defer func() { _ = in.Close() }()
	st, err := in.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("最終報告が通常のファイルではありません")
	}
	out, path, err := createExclusive(dir, stem, ".md")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(in, MaxArchiveBytes+1))
	if err == nil && n > MaxArchiveBytes {
		err = fmt.Errorf("最終報告が上限（%d バイト）を超えています", MaxArchiveBytes)
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// noteFile は archive/ に書き出すメモの形。メモは notes.json の現行メモと同じ項目。
type noteFile struct {
	PaneID     string     `json:"pane_id"`
	Pos        string     `json:"pos"`
	QueueID    string     `json:"queue_id"`
	ArchivedAt string     `json:"archived_at"`
	Note       notes.Note `json:"note"`
}

// writeNote は最終報告の控え（reportPath）と同じ名前の .note.json にメモを書き出してそのパスを返す。
func writeNote(reportPath string, req ArchiveRequest) (string, error) {
	body, err := json.MarshalIndent(noteFile{
		PaneID: req.PaneID, Pos: req.Pos, QueueID: req.QueueID, ArchivedAt: req.At.UTC().Format(time.RFC3339), Note: *req.Note,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	stem := reportPath[:len(reportPath)-len(".md")]
	f, err := os.OpenFile(stem+".note.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, archiveFileMode) //nolint:gosec // 最終報告の控えと同じ、サーバーが組み立てた名前
	if err != nil {
		return "", err
	}
	_, err = f.Write(append(body, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// createExclusive は dir/<stem><ext> を新しく（O_EXCL。リンクは辿らない）作る。同じ名前があれば stem-1・stem-2… を試す。
func createExclusive(dir, stem, ext string) (*os.File, string, error) {
	for i := 0; i < archiveNameTries; i++ {
		name := stem + ext
		if i > 0 {
			name = stem + "-" + strconv.Itoa(i) + ext
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, archiveFileMode) //nolint:gosec // サーバーが組み立てた名前
		if err == nil {
			return f, path, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("archive の名前が尽きました")
}
