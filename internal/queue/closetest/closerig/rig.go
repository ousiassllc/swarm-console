// Package closerig は internal/queue/closetest の土台。偽の Registry・偽の時計・偽の CloseFunc と、
// 受理した依頼のペインが idle になる流れ（CloseRig）を持つ。
package closerig

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// T0 は偽の時計の開始時刻。
var T0 = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

// panes は固定のスナップショットを返す pane.Registry。状態はテストが書き換える。
type panes struct {
	mu   sync.Mutex
	snap *pane.Snapshot
	tail string // Tail が返す画面の文字
}

var _ pane.Registry = (*panes)(nil)

func (r *panes) Current(context.Context) (*pane.Snapshot, error) { return r.Get(), nil }
func (r *panes) Refresh(context.Context) (*pane.Snapshot, error) { return r.Get(), nil }
func (r *panes) Tail(context.Context, pane.Ref, int, bool) (pane.Tail, error) {
	return pane.Tail{Text: r.tail}, nil
}
func (r *panes) Card(context.Context, pane.Ref) (*agent.Card, error) { return nil, nil }

func (r *panes) Get() *pane.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snap
}

// Set は states の位置のペインの状態を変え、スナップショットの時刻を at にして差し替える。
func (r *panes) Set(at time.Time, states map[string]agent.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.At = at
	next.Panes = append([]pane.PaneState(nil), r.snap.Panes...)
	for i := range next.Panes {
		if st, ok := states[next.Panes[i].Pos]; ok {
			next.Panes[i].State = st
		}
	}
	r.snap = &next
}

// Edit は pos のペインを fn で書き換える（時刻は変えない）。
func (r *panes) Edit(pos string, fn func(*pane.PaneState)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.Panes = append([]pane.PaneState(nil), r.snap.Panes...)
	for i := range next.Panes {
		if next.Panes[i].Pos == pos {
			fn(&next.Panes[i])
		}
	}
	r.snap = &next
}

func (r *panes) EditSnap(fn func(*pane.Snapshot)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	fn(&next)
	r.snap = &next
}

// layout は T1..T4・B1..B4 を位置順に並べたペイン。states に無い位置は working。
func layout(session string, states map[string]agent.State) *pane.Snapshot {
	var ps []pane.PaneState
	id := 1
	for _, row := range []string{"T", "B"} {
		for col := 1; col <= 4; col++ {
			pos := row + string(rune('0'+col))
			st, ok := states[pos]
			if !ok {
				st = agent.StateWorking
			}
			ag := "omp"
			if st == agent.StateShell {
				ag = ""
			}
			ps = append(ps, pane.PaneState{ID: "%" + string(rune('0'+id)), Pos: pos, Session: session, State: st, Agent: ag, Cwd: "/w"})
			id++
		}
	}
	return &pane.Snapshot{At: T0, Panes: ps}
}

// sink は通知を記録する（queue.EventSink）。
type sink struct {
	mu      sync.Mutex
	reports []queue.Report
	order   []string
}

// Started は出た順だけを記録する。
func (s *sink) Started(queue.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = append(s.order, "started")
}

// Order は queue.started（started）と pane.idle_report（idle_report）が出た順。
func (s *sink) Order() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}
func (*sink) Failed(queue.Event) {}

func (s *sink) IdleReport(r queue.Report) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reports = append(s.reports, r)
	s.order = append(s.order, "idle_report")
}

// IdleReports は自動クローズが出した通知（閉じた・閉じなかった）。
func (s *sink) IdleReports() []queue.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]queue.Report(nil), s.reports...)
}

// Rig は Scheduler と偽の部品の一式。
type Rig struct {
	*queue.Scheduler
	Reg  *panes
	Clk  *clock.Fake
	Path string
	Sink *sink
	// Exclude は Reopen で Scheduler に渡す、自動クローズの対象から外すペイン（config の [autoclose]）。
	Exclude func(session, local string) bool
	// HoldLimit は Reopen で Scheduler に渡す、置いた通知を待つ上限（config の [ops] autoclose_hold_limit）。0 は既定。
	HoldLimit time.Duration
}

// NewRig は states のペインを持つ Rig。
func NewRig(t *testing.T, states map[string]agent.State) *Rig { return newRigHold(t, states, 0) }

func newRigHold(t *testing.T, states map[string]agent.State, hold time.Duration) *Rig {
	t.Helper()
	r := &Rig{Reg: &panes{snap: layout("0", states)}, Clk: clock.NewFake(T0), Path: filepath.Join(t.TempDir(), "state", "queue.json"), Sink: &sink{}, HoldLimit: hold}
	r.Reopen(t)
	return r
}

// Reopen は同じファイルから Scheduler を開き直す（再起動）。
func (r *Rig) Reopen(t *testing.T) {
	t.Helper()
	s, err := queue.New(queue.Options{Path: r.Path, Clock: r.Clk, Panes: r.Reg, Events: r.Sink, Exclude: r.Exclude, HoldLimit: r.HoldLimit})
	if err != nil {
		t.Fatal(err)
	}
	r.Scheduler = s
}

// Entry は skill の依頼の見本。
func Entry(skill string, issues ...int) queue.Entry {
	return queue.Entry{
		Session: "0", Repo: "o/r", Skill: skill, Issues: issues, Title: "t", Agent: "omp", Cwd: "/w", Profile: "sweep",
		Command: "/" + skill, Task: "task",
	}
}

// MustSubmit は e を積み、失敗ならテストを止める。
func MustSubmit(t *testing.T, r *Rig, e queue.Entry, wait bool) queue.Submission {
	t.Helper()
	sub, err := r.Submit(context.Background(), e, wait)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return sub
}

// FileMode は path の権限。
func FileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// Sender は SendFunc の代わり。送った依頼とペインを記録し、受理してペインを working にする。
type Sender struct {
	rig *Rig
	Got chan SentCall
}

// SentCall は Sender が記録した 1 回の送信。
type SentCall struct {
	Issue     int
	Pos       string
	PaneState agent.State
}

// NewSender は r に送る Sender。
func NewSender(r *Rig) *Sender { return &Sender{rig: r, Got: make(chan SentCall, 64)} }

// Send は SendFunc の実装。
func (s *Sender) Send(_ context.Context, c queue.Claim) (bool, error) {
	s.rig.Reg.Set(s.rig.Clk.Now(), map[string]agent.State{c.Ref.Pos: agent.StateWorking})
	call := SentCall{Pos: c.Ref.Pos, PaneState: c.PaneState}
	if len(c.Entry.Issues) > 0 {
		call.Issue = c.Entry.Issues[0]
	}
	s.Got <- call
	return true, nil
}

// FakeClose は CloseFunc の代わり。閉じたペインを記録し、閉じたあとは shell にする。
type FakeClose struct {
	Rig *Rig

	mu     sync.Mutex
	Closed []string
	Err    error
	Hook   func(ref pane.Ref)
	// noteKept は true のとき、閉じたがメモを履歴へ移せなかった結果（note_archived: false）を返す。
	NoteKept bool
}

// Close は CloseFunc の実装。
func (c *FakeClose) Close(_ context.Context, ref pane.Ref) (pane.CloseResult, error) {
	c.mu.Lock()
	c.Closed = append(c.Closed, ref.Pos)
	err, hook := c.Err, c.Hook
	c.mu.Unlock()
	if hook != nil {
		hook(ref)
	}
	if err != nil {
		return pane.CloseResult{}, err
	}
	c.Rig.Reg.Set(c.Rig.Clk.Now(), map[string]agent.State{ref.Pos: agent.StateShell})
	return pane.CloseResult{OK: true, State: agent.StateShell, NoteArchived: !c.NoteKept}, nil
}

// Count は閉じた回数。
func (c *FakeClose) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.Closed)
}
