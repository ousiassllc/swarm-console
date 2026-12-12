// Package sweeptests は同じ repo のスイープの直列化（#199）・front（#201）・plugin_dir（#203）・Lookup（#200）・pr-batch の重複（#202）を
// queue.Scheduler の公開 API だけで確かめる。queuetest の道具のうち要るものだけを写している。
package sweeptests_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

var t0 = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

// panes は固定のスナップショットを返す pane.Registry。状態はテストが書き換える。
type panes struct {
	mu   sync.Mutex
	snap *pane.Snapshot
}

var _ pane.Registry = (*panes)(nil)

func (r *panes) Current(context.Context) (*pane.Snapshot, error) { return r.get(), nil }
func (r *panes) Refresh(context.Context) (*pane.Snapshot, error) { return r.get(), nil }
func (r *panes) Tail(context.Context, pane.Ref, int, bool) (pane.Tail, error) {
	return pane.Tail{}, nil
}
func (r *panes) Card(context.Context, pane.Ref) (*agent.Card, error) { return nil, nil }

func (r *panes) get() *pane.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snap
}

// layout は T1..T4・B1..B4 を上段・下段に並べた位置順（T1→B4）のペイン。states に無い位置は working。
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
	return &pane.Snapshot{At: t0, Panes: ps}
}

// sink は通知を捨てる（queue.EventSink）。
type sink struct{}

func (sink) IdleReport(queue.Report) {}
func (sink) Started(queue.Event)     {}
func (sink) Failed(queue.Event)      {}

type rig struct {
	*queue.Scheduler
	Reg  *panes
	Clk  *clock.Fake
	Path string
}

func newRig(t *testing.T, states map[string]agent.State) *rig {
	t.Helper()
	r := &rig{Reg: &panes{snap: layout("0", states)}, Clk: clock.NewFake(t0), Path: filepath.Join(t.TempDir(), "state", "queue.json")}
	r.reopen(t)
	return r
}

// reopen は同じファイルから Scheduler を開き直す（再起動）。
func (r *rig) reopen(t *testing.T) {
	t.Helper()
	s, err := queue.New(queue.Options{Path: r.Path, Clock: r.Clk, Panes: r.Reg, Events: sink{}})
	if err != nil {
		t.Fatal(err)
	}
	r.Scheduler = s
}

// entry はテスト用の依頼。スイープ系は Issue 番号ごとに別の repo にする（同じ repo にしたいときは sweepOn）。
func entry(skill string, issues ...int) queue.Entry {
	repo := "o/r"
	if queue.IsSweepSkill(skill) {
		repo += fmt.Sprint(slices.Sorted(slices.Values(issues)))
	}
	return queue.Entry{
		Session: "0", Repo: repo, Skill: skill, Issues: issues, Title: "t", Agent: "omp", Cwd: "/w", Profile: "sweep",
		Command: "/" + skill, Task: "task",
	}
}

func all(string) bool { return true }

func mustSubmit(t *testing.T, r *rig, e queue.Entry, wait bool) queue.Submission {
	t.Helper()
	sub, err := r.Submit(context.Background(), e, wait)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return sub
}

func sendOK(context.Context, queue.Claim) (bool, error) { return true, nil }

func notAccepted(context.Context, queue.Claim) (bool, error) { return false, nil }

func codeOf(err error) apperr.Code {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func detail(t *testing.T, err error, key string) any {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("apperr ではありません: %v", err)
	}
	return ae.Details[key]
}
