// Package sweepstatus は issue-sweep・refine-sweep が作業フォルダのメインのリポジトリの .sweep/ に残すファイルを読んで、
// スイープの進み具合（sweep_status。Issue #200）にまとめる。読むだけで書かない。
//
// 読むのは .sweep/ の state.json・queue.txt・metrics.jsonl の 3 つだけ（許可リスト）。.sweep/ はリンクでないディレクトリ、
// 3 つはその中の一般ファイルだけ（リンクで外へ出ない。os.Root）。無い・読めない・形が違うときは「無い」（Found: false）として返す。
package sweepstatus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	sweepDir     = ".sweep"
	maxSmallFile = 64 << 10 // state.json・queue.txt の読む上限
	// MaxMetricsLines は metrics.jsonl を末尾から読む行数の上限。
	MaxMetricsLines = 1000
	maxMetricsBytes = 1 << 20 // 末尾から読むバイト数の上限（1,000 行に十分）
	gitTimeout      = 5 * time.Second
)

// Done は終わったバッチ 1 件（metrics.jsonl の 1 行）。
type Done struct {
	Issues []int  `json:"issues"`
	Status string `json:"status"`
	PR     *int   `json:"pr"`
	At     string `json:"at"`
}

// Detail は .sweep/ から読めたときの中身。state.json にない項目は null。
type Detail struct {
	Phase          string  `json:"phase"`
	Mode           *string `json:"mode"`
	Parallel       *int    `json:"parallel"`
	QueueTotal     *int    `json:"queue_total"`
	ProcessedCount *int    `json:"processed_count"`
	Queue          [][]int `json:"queue"` // queue.txt の残り（進める順。1 行 1 バッチ）
	Done           []Done  `json:"done"`  // metrics.jsonl のうち state.json の started_at 以後の行（古い順）
	PR             *int    `json:"pr"`    // --single-pr の最後の PR（まだ無ければ null）
	UpdatedAt      *string `json:"updated_at"`
}

// Status は sweep_status の応答。.sweep/ が無い・読めない・形が違うときは Found が false で、Detail は nil。
type Status struct {
	OK    bool `json:"ok"`
	Found bool `json:"found"`
	*Detail
}

// Read は cwd（作業フォルダ）のメインのリポジトリの .sweep/ を読む。メインのリポジトリは git rev-parse --git-common-dir の親
// （スキル側の SWEEP_DIR と同じ決め方。worktree の cwd でもメインのリポジトリを指す）。
// state.json の started_at が notBefore より前なら、前のスイープの残りなので「無い」とする（ゼロなら見ない）。
func Read(ctx context.Context, cwd string, notBefore time.Time) Status {
	notFound := Status{OK: true}
	main, ok := mainRepo(ctx, cwd)
	if !ok {
		return notFound
	}
	d, ok := readDir(filepath.Join(main, sweepDir), notBefore)
	if !ok {
		return notFound
	}
	return Status{OK: true, Found: true, Detail: d}
}

// mainRepo は cwd の git の共通ディレクトリ（メインのリポジトリの .git）の親を返す。git のリポジトリでなければ ok は false。
func mainRepo(ctx context.Context, cwd string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", cwd, "rev-parse", "--path-format=absolute", "--git-common-dir") //nolint:gosec // 引数は固定。cwd は dispatch_task が検証済みの作業フォルダ
	cmd.Env = append(gitFreeEnv(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")                                           // GIT_DIR などが -C cwd を上書きして別のリポジトリを指さないように
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	common := strings.TrimSpace(string(out))
	if !filepath.IsAbs(common) {
		return "", false
	}
	return filepath.Dir(filepath.Clean(common)), true
}

// gitFreeEnv は GIT_ で始まる変数を除いた環境変数。
func gitFreeEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
}

type stateFile struct {
	Phase          *string `json:"phase"`
	Mode           *string `json:"mode"`
	Parallel       *int    `json:"parallel"`
	QueueTotal     *int    `json:"queue_total"`
	ProcessedCount *int    `json:"processed_count"`
	StartedAt      *string `json:"started_at"`
	PRNumber       *int    `json:"pr_number"`
	UpdatedAt      *string `json:"updated_at"`
}

type metricsRow struct {
	TS       *string `json:"ts"`
	Issues   []int   `json:"issues"`
	Status   *string `json:"status"`
	PRNumber *int    `json:"pr_number"`
	Source   string  `json:"source"`
}

var queueLineRE = regexp.MustCompile(`^[0-9]+(?:,[0-9]+)*$`)

// readDir は dir（.sweep/）の 3 つのファイルを読む。dir がリンク・ディレクトリでない、state.json が無い・壊れている、queue.txt の形が違うときは ok が false。
// queue.txt・metrics.jsonl が無いのは「空」（スイープが終わったあと・まだ 1 バッチも終わっていない）。
func readDir(dir string, notBefore time.Time) (*Detail, bool) {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return nil, false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer func() { _ = root.Close() }()

	raw, err := readFile(root, "state.json", maxSmallFile)
	if err != nil {
		return nil, false
	}
	var st stateFile
	if json.Unmarshal(raw, &st) != nil || st.Phase == nil || *st.Phase == "" || st.StartedAt == nil {
		return nil, false
	}
	since, err := time.Parse(time.RFC3339, *st.StartedAt)
	if err != nil || since.Before(notBefore) {
		return nil, false
	}
	d := &Detail{
		Phase: *st.Phase, Mode: st.Mode, Parallel: st.Parallel, QueueTotal: st.QueueTotal, ProcessedCount: st.ProcessedCount,
		Queue: [][]int{}, Done: []Done{}, PR: st.PRNumber, UpdatedAt: st.UpdatedAt,
	}
	if d.Queue, err = readQueue(root); err != nil {
		return nil, false
	}
	if d.Done, err = readDone(root, since); err != nil {
		return nil, false
	}
	return d, true
}

// openRegular は root の中の name を、一般ファイルのときだけ開く（FIFO は開いた時点で書き手を待って止まるので、開く前に種類を見る）。無ければ os.ErrNotExist。
func openRegular(root *os.Root, name string) (*os.File, error) {
	fi, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("sweepstatus: 一般ファイルではありません")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0) // 確かめたあとに FIFO へ差し替えられても、書き手を待って止まらない
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, errors.New("sweepstatus: 一般ファイルではありません")
	}
	return f, nil
}

// readFile は root の中の name（一般ファイルだけ）を最大 max バイト読む。超えたらエラー。
func readFile(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("sweepstatus: ファイルが大きすぎます")
	}
	return data, nil
}

// readQueue は queue.txt（1 行 1 バッチ。例 12,13,14）を進める順の配列にする。無ければ空。空行は読み飛ばし、形が違う行があればエラー。
func readQueue(root *os.Root) ([][]int, error) {
	raw, err := readFile(root, "queue.txt", maxSmallFile)
	if errors.Is(err, os.ErrNotExist) {
		return [][]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := [][]int{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !queueLineRE.MatchString(line) {
			return nil, errors.New("sweepstatus: queue.txt の形が違います")
		}
		var batch []int
		for p := range strings.SplitSeq(line, ",") {
			n, err := strconv.Atoi(p)
			if err != nil {
				return nil, err
			}
			batch = append(batch, n)
		}
		out = append(out, batch)
	}
	return out, nil
}

// readDone は metrics.jsonl の末尾 MaxMetricsLines 行のうち、ts が since 以後の行を古い順に返す。無ければ空。
// 読めない行（途中で切れた先頭行・追記の途中・形が違う行）と、source が refine で始まる行（refine の記録）は読み飛ばす。
func readDone(root *os.Root, since time.Time) ([]Done, error) {
	lines, err := tailLines(root, "metrics.jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return []Done{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Done{}
	for _, line := range lines {
		var r metricsRow
		if json.Unmarshal(line, &r) != nil || r.TS == nil || r.Status == nil || r.Issues == nil || strings.HasPrefix(r.Source, "refine") {
			continue
		}
		if ts, err := time.Parse(time.RFC3339, *r.TS); err != nil || ts.Before(since) {
			continue
		}
		out = append(out, Done{Issues: r.Issues, Status: *r.Status, PR: r.PRNumber, At: *r.TS})
	}
	return out, nil
}

// tailLines は name の末尾（最大 maxMetricsBytes バイト）から、最後の MaxMetricsLines 行（空行を除く）を返す。
// 末尾から読んだときの先頭の行は途中で切れているので捨てる。
func tailLines(root *os.Root, name string) ([][]byte, error) {
	f, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	cut := fi.Size() > maxMetricsBytes
	if cut {
		if _, err := f.Seek(fi.Size()-maxMetricsBytes, io.SeekStart); err != nil {
			return nil, err
		}
	}
	sc := bufio.NewScanner(io.LimitReader(f, maxMetricsBytes))
	sc.Buffer(make([]byte, 0, 64<<10), maxMetricsBytes)
	var lines [][]byte
	for first := true; sc.Scan(); first = false {
		if first && cut {
			continue
		}
		if b := bytes.TrimSpace(sc.Bytes()); len(b) > 0 {
			lines = append(lines, bytes.Clone(b))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(lines) > MaxMetricsLines {
		lines = lines[len(lines)-MaxMetricsLines:]
	}
	return lines, nil
}
