package panelock

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// lockTimeout は config の lock_timeout の既定と同じ。
const lockTimeout = 60 * time.Second

type lockFixture struct {
	clk   *clock.Fake
	locks *Map
}

func newFixture() *lockFixture {
	return &lockFixture{clk: clock.NewFake(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)), locks: New()}
}

func (f *lockFixture) Lock(ctx context.Context, id string) (func(), error) {
	return f.locks.Lock(ctx, f.clk, id, lockTimeout)
}

func TestLockSamePaneWaitsForRelease(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	unlock1, err := f.Lock(ctx, "%0")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan func(), 1)
	go func() {
		u, err := f.Lock(ctx, "%0")
		if err != nil {
			t.Error(err)
		}
		got <- u
	}()
	testutil.Eventually(t, "2 つ目が lock_timeout の待ちに入る", func() bool { return f.clk.Waiters() == 1 })
	select {
	case <-got:
		t.Fatal("先頭が解放される前に進んだ")
	default:
	}
	unlock1()
	unlock1() // 二重解放しても壊れない
	u2 := testutil.Recv(t, got, "2 つ目のロックが取れる")
	u2()
	// 全員が解放したらエントリは残らない。
	f.locks.mu.Lock()
	defer f.locks.mu.Unlock()
	if n := len(f.locks.entries); n != 0 {
		t.Fatalf("ロックのエントリが %d 個残っている", n)
	}
}

func TestLockBusyTimeout(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	unlock, _ := f.Lock(ctx, "%0")
	defer unlock()
	errc := make(chan error, 1)
	go func() { _, err := f.Lock(ctx, "%0"); errc <- err }()
	testutil.Eventually(t, "待機に入る", func() bool { return f.clk.Waiters() == 1 })
	f.clk.Advance(59 * time.Second)
	select {
	case err := <-errc:
		t.Fatalf("lock_timeout 前に返った: %v", err)
	default:
	}
	f.clk.Advance(time.Second)
	err := testutil.Recv(t, errc, "lock_timeout で Lock が戻る")
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.BusyTimeout {
		t.Fatalf("err = %v", err)
	}
	// タイムアウトした待ち手は数に残らない: 先頭が解放すれば取れる。
	unlock()
	u, err := f.Lock(ctx, "%0")
	if err != nil {
		t.Fatal(err)
	}
	u()
}

func TestLockDifferentPanesRunConcurrently(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	u1, err := f.Lock(ctx, "%0")
	if err != nil {
		t.Fatal(err)
	}
	defer u1()
	u2, err := f.Lock(ctx, "%1")
	if err != nil {
		t.Fatalf("別のペインが待たされた: %v", err)
	}
	u2()
	if f.clk.Waiters() != 0 {
		t.Fatal("待たずに取れるはず")
	}
}

func TestLockContextCancel(t *testing.T) {
	f := newFixture()
	unlock, _ := f.Lock(context.Background(), "%0")
	defer unlock()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { _, err := f.Lock(ctx, "%0"); errc <- err }()
	testutil.Eventually(t, "待機に入る", func() bool { return f.clk.Waiters() == 1 })
	cancel()
	if err := testutil.Recv(t, errc, "キャンセルで Lock が戻る"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestLockManyContendersNoDeadlock(t *testing.T) {
	f := newFixture()
	const n = 20
	done := make(chan struct{}, n)
	counter := 0
	for range n {
		go func() {
			u, err := f.Lock(context.Background(), "%0")
			if err != nil {
				t.Error(err)
				done <- struct{}{}
				return
			}
			counter++ // 排他が効いていれば -race が文句を言わない
			u()
			done <- struct{}{}
		}()
	}
	for range n {
		testutil.Recv(t, done, "競合した Lock が終わる")
	}
	if counter != n {
		t.Fatalf("counter = %d", counter)
	}
}
