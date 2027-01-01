// Package panelock はペインごとの排他を持つ。
package panelock

import (
	"context"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/clock"
)

// Map はペインごとの排他。同じペインは 1 つずつ、別のペインは並行に進める。再入はできない。
type Map struct {
	mu      sync.Mutex
	entries map[string]*paneLock
}

type paneLock struct {
	ch   chan struct{} // 容量 1。入れた側が保持者
	refs int           // 保持者と待ち手の数（0 になったら map から消す）
}

// New は空の Map を作る。
func New() *Map { return &Map{entries: map[string]*paneLock{}} }

func (m *Map) enter(id string) *paneLock {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.entries[id]
	if !ok {
		l = &paneLock{ch: make(chan struct{}, 1)}
		m.entries[id] = l
	}
	l.refs++
	return l
}

func (m *Map) leave(id string, l *paneLock) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.refs--; l.refs == 0 {
		delete(m.entries, id)
	}
}

// Lock は id の排他を取る。timeout を超えたら apperr.BusyTimeout、ctx が終わったら ctx.Err()。
func (m *Map) Lock(ctx context.Context, clk clock.Clock, id string, timeout time.Duration) (func(), error) {
	l := m.enter(id)
	release := func() {
		<-l.ch
		m.leave(id, l)
	}
	select {
	case l.ch <- struct{}{}:
		return sync.OnceFunc(release), nil
	default:
	}
	select {
	case l.ch <- struct{}{}:
		return sync.OnceFunc(release), nil
	case <-ctx.Done():
		m.leave(id, l)
		return nil, ctx.Err()
	case <-clk.After(timeout):
		m.leave(id, l)
		return nil, apperr.New(apperr.BusyTimeout, "pane", id)
	}
}
