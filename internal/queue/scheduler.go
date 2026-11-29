package queue

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"sync"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/store"
)

const (
	fileVersion = 1
	fileMode    = 0o600
	// dispatchOwner は、queue_id を持たない通常の dispatch がペインを予約するときの持ち主の印。
	dispatchOwner = ""
)

// Options は New の設定。
type Options struct {
	Path   string        // queue.json の場所（必須）
	Clock  clock.Clock   // nil なら clock.Real
	Panes  pane.Registry // 必須。空きと作業中の判定に使うスナップショット
	Events EventSink     // nil なら LogSink
	Logger *slog.Logger  // nil なら捨てる
	// 以下はテスト用の差し込み。nil なら本番の既定（NewID・store.WriteFileAtomic）。
	NewID func() (string, error)
	Write func(path string, data []byte, perm os.FileMode) error
}

// Scheduler は順番待ちの状態と、ペインの予約（空き→予約中→作業中）を 1 つのロックで持つ。
// ロックの中でするのは状態の切り替えと queue.json の書き込みだけで、tmux の操作・スナップショットの取得は外で行う
// （予約をロック内で確定 → ロックを離して送信 → 結果をロック内で反映）。
// 既存の dispatch（ペイン指定）も Guard で同じロックの対象になる。
type Scheduler struct {
	clk    clock.Clock
	log    *slog.Logger
	panes  pane.Registry
	events EventSink
	path   string
	newID  func() (string, error)
	write  func(string, []byte, os.FileMode) error

	mu       sync.Mutex
	entries  []*Entry          // 作った順。waiting・starting・failed
	active   []active          // 受理済み（ペインが作業中）の重複判定用
	closable []closable        // 受理したペインが idle に戻った依頼（自動クローズの対象。ペインごとに 1 件）
	reserved map[string]string // ペイン ID → 予約の持ち主（queue_id。通常の dispatch は dispatchOwner）
	restored []string          // queue.json から読んだ starting の queue_id（Reconcile が 1 度だけ片付ける）

	wake chan struct{} // 待ちを流せるかもしれない変化があった印（容量 1。まとめて 1 回）
}

// fileData は queue.json の中身（ER §2.5）。
type fileData struct {
	Version int      `json:"version"`
	Entries []*Entry `json:"entries"`
	Active  []active `json:"active"`
	// Closable は自動クローズの対象。再起動しても、idle に戻ったペインを閉じ忘れない（idle の経過時間は持たず、起動し直したら数え直す）。
	Closable []closable `json:"closable"`
}

// New は opts.Path の queue.json を開く。無ければ空で始める。壊れていれば queue.json.corrupt-<時刻> に退避して空で始める
// （notes.json と同じ。NFR-AVL-3）。
func New(opts Options) (*Scheduler, error) {
	if opts.Path == "" || opts.Panes == nil {
		return nil, errors.New("queue: Path と Panes が必要です")
	}
	s := &Scheduler{
		clk: opts.Clock, log: opts.Logger, panes: opts.Panes, events: opts.Events, path: opts.Path,
		newID: opts.NewID, write: opts.Write, reserved: map[string]string{}, wake: make(chan struct{}, 1),
	}
	if s.clk == nil {
		s.clk = clock.Real{}
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.events == nil {
		s.events = LogSink{Logger: s.log}
	}
	if s.newID == nil {
		s.newID = NewID
	}
	if s.write == nil {
		s.write = store.WriteFileAtomic
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Wake は、待ちを流せるかもしれない変化（待ちが入った・取り消された・ペインの予約が解けたなど）を知らせる。
// 変化がまとまっても 1 回だけ届く。順番待ちの自動消化（Runner）が、スナップショットの観測と一緒に待つ。
func (s *Scheduler) Wake() <-chan struct{} { return s.wake }

func (s *Scheduler) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Claimable は snap のうえで、順番待ちのどれかを今すぐ流せる（空きペインがある）か。ClaimNext の前の安い確認（Refresh しない）。
// 受理済みの記録のうちペインが空いたものは、ここで外れる（ペインが空いたことを、まず知るための入口）。
func (s *Scheduler) Claimable(snap *pane.Snapshot) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(snap)
	for _, e := range s.entries {
		if e.State == StateWaiting && s.freePaneLocked(snap, e.Session, e.Agent) != nil {
			return true
		}
	}
	return false
}

func (s *Scheduler) load() error {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("queue: 読み込み失敗: %w", err)
	}
	d, perr := parseData(raw)
	if perr != nil {
		dest, qerr := s.quarantine()
		if qerr != nil {
			return qerr
		}
		s.log.Warn("queue.json が壊れているため退避して空で開始します", "path", s.path, "moved_to", dest, "reason", perr.Error())
		return nil
	}
	s.entries, s.active, s.closable = d.Entries, d.Active, d.Closable
	for _, e := range s.entries {
		if e.State == StateStarting {
			s.reserved[e.Pane] = e.ID
			s.restored = append(s.restored, e.ID)
		}
	}
	return nil
}

// parseData は queue.json を読み、形を検査する。読めない・版が違う・不正な件があるときはエラー（退避の対象）。
func parseData(raw []byte) (fileData, error) {
	var d fileData
	if err := json.Unmarshal(raw, &d); err != nil {
		return fileData{}, err
	}
	if d.Version != fileVersion {
		return fileData{}, fmt.Errorf("未対応の version %d", d.Version)
	}
	seen := map[string]bool{}
	for _, e := range d.Entries {
		if e == nil || e.ID == "" || seen[e.ID] {
			return fileData{}, errors.New("queue_id が不正です")
		}
		seen[e.ID] = true
		switch e.State {
		case StateWaiting:
		case StateStarting:
			if e.Pane == "" {
				return fileData{}, errors.New("starting に pane がありません")
			}
		case StateFailed:
			if e.FailedAt == nil {
				return fileData{}, errors.New("failed に failed_at がありません")
			}
		default:
			return fileData{}, fmt.Errorf("未知の state %q", e.State)
		}
	}
	return d, nil
}

// quarantine は壊れたファイルを .corrupt-<時刻> へ移す。同名があれば連番を付ける。
func (s *Scheduler) quarantine() (string, error) {
	base := s.path + ".corrupt-" + s.clk.Now().Format("20060102T150405")
	dest := base
	for i := 1; ; i++ {
		if _, err := os.Lstat(dest); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dest = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.Rename(s.path, dest); err != nil {
		return "", fmt.Errorf("queue: 壊れたファイルを退避できません: %w", err)
	}
	return dest, nil
}

// saveLocked は現在の状態を書き出す。
func (s *Scheduler) saveLocked() error {
	d := fileData{Version: fileVersion, Entries: s.entries, Active: s.active, Closable: s.closable}
	if d.Entries == nil {
		d.Entries = []*Entry{}
	}
	if d.Active == nil {
		d.Active = []active{}
	}
	if d.Closable == nil {
		d.Closable = []closable{}
	}
	b, err := json.MarshalIndent(&d, "", "  ")
	if err != nil {
		return apperr.Wrap(apperr.Internal, err)
	}
	if err := s.write(s.path, append(b, '\n'), fileMode); err != nil {
		return apperr.Wrap(apperr.Internal, err)
	}
	return nil
}

// saveBestEffortLocked は、すでに事実になった変更（送信済み・期限切れ・ペインの状態の反映）の書き出し。
// 失敗しても状態は戻せないので、ログに残して続ける（次の変更で書き直される）。
func (s *Scheduler) saveBestEffortLocked() {
	if err := s.saveLocked(); err != nil {
		s.log.Warn("queue.json を書けませんでした", "err", err)
	}
}

// expireLocked は 7 日を過ぎた failed を消す（書き出しはしない）。消したら true。
func (s *Scheduler) expireLocked() bool {
	now := s.clk.Now()
	changed := false
	kept := s.entries[:0]
	for _, e := range s.entries {
		if e.State == StateFailed && !now.Before(e.FailedAt.Add(FailedRetention)) {
			changed = true
			continue
		}
		kept = append(kept, e)
	}
	clear(s.entries[len(kept):])
	s.entries = kept
	return changed
}

// refreshLocked は時間とペインで決まる後始末を行い、変わったら書き出す。failed を 7 日で消し、
// 受理済みの記録のうちペインが idle・shell に戻った（または消えた）ものを外す。idle に戻ったものは、自動クローズの対象
// （closable）に移す（shell に戻った・消えたものは移さない。閉じるものが無い）。自動クローズの対象のうち、別のペインになったものも外す。
// 書き込みを伴うので、読むだけのツール（queue_list・queue_get。/report にも出る）からは呼ばない。
func (s *Scheduler) refreshLocked(snap *pane.Snapshot) {
	changed := s.expireLocked()
	keptActive := s.active[:0]
	for _, a := range s.active {
		fate, p := fateOf(snap, a)
		if fate == fateBusy {
			keptActive = append(keptActive, a)
			continue
		}
		changed = true
		if fate == fateIdle {
			s.addClosableLocked(snap, a, p)
		}
	}
	clear(s.active[len(keptActive):])
	s.active = keptActive
	if s.pruneClosableLocked(snap) {
		changed = true
	}
	if changed {
		s.saveBestEffortLocked()
	}
}

// fate は受理済みの記録のペインが、いまどうなっているか。
type fate int

const (
	fateBusy fate = iota // まだ作業中（記録を残す）
	fateIdle             // idle に戻った（自動クローズの対象にして、記録は外す）
	fateGone             // shell に戻った・消えた（記録を外す）
)

// fateOf は受理済みの記録のペインの状態を見る。idle・shell に戻ったか、ペインが消えたときだけ外す
// （unknown など判定できない状態は外さない）。受理より前に取ったスナップショットは古いので、その時点の状態は信じない（残す）。
func fateOf(snap *pane.Snapshot, a active) (fate, *pane.PaneState) {
	if !snap.At.After(a.AcceptedAt) {
		return fateBusy, nil
	}
	p, ok := snap.Find(a.Pane)
	if !ok {
		return fateGone, nil
	}
	switch p.State {
	case agent.StateIdle:
		return fateIdle, p
	case agent.StateShell:
		return fateGone, nil
	}
	return fateBusy, nil
}

// addClosableLocked は idle に戻った a を自動クローズの対象にする（同じペインの古い記録は置き換える）。
// エージェントの pid・tmux サーバーの起動時刻が分からないペインは、別のペインと取り違えないと確かめられないので対象にしない。
func (s *Scheduler) addClosableLocked(snap *pane.Snapshot, a active, p *pane.PaneState) {
	s.dropClosableLocked(a.Pane)
	if p == nil || p.Agent == "" || p.AgentPID == 0 || snap.ServerStart == "" {
		return
	}
	s.closable = append(s.closable, closable{active: a, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}

func (s *Scheduler) dropClosableLocked(paneID string) {
	s.closable = slices.DeleteFunc(s.closable, func(c closable) bool { return c.Pane == paneID })
}

// pruneClosableLocked は自動クローズの対象のうち、閉じるものが無くなった（shell に戻った・ペインが消えた・エージェントが無くなった）、
// または別のペイン（tmux サーバーの再起動・エージェントの起動し直し）になったものを外す。変わったら true。
// ペインの一覧が空のスナップショットは、tmux に繋がらなかっただけかもしれないので、消えたとは見ない。
func (s *Scheduler) pruneClosableLocked(snap *pane.Snapshot) bool {
	n := len(s.closable)
	s.closable = slices.DeleteFunc(s.closable, func(c closable) bool {
		if !snap.At.After(c.AcceptedAt) {
			return false
		}
		p, ok := snap.Find(c.Pane)
		switch {
		case !ok:
			return len(snap.Panes) > 0
		case p.State == agent.StateShell || p.Agent == "":
			return true
		case snap.ServerStart != "" && snap.ServerStart != c.ServerStart:
			return true
		case p.AgentPID != 0 && p.AgentPID != c.AgentPID:
			return true
		}
		return false
	})
	return len(s.closable) != n
}

func (s *Scheduler) entryLocked(id string) (*Entry, int) {
	for i, e := range s.entries {
		if e.ID == id {
			return e, i
		}
	}
	return nil, -1
}

func (s *Scheduler) removeLocked(i int) {
	s.entries = append(s.entries[:i], s.entries[i+1:]...)
}
