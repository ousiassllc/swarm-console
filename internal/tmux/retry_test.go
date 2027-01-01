package tmux

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/tmux/tmuxtest"
)

const (
	busy   = "echo 'error connecting to /tmp/tmux-0/x (Resource temporarily unavailable)' >&2; exit 1"
	exited = "echo 'server exited unexpectedly' >&2; exit 1"
	hang   = "exec sleep 30"
)

func TestListPanesRetriesTransientFailure(t *testing.T) {
	for name, failure := range map[string]string{"busy": busy, "exited": exited, "timeout": hang} {
		t.Run(name, func(t *testing.T) {
			srv := tmuxtest.New(t)
			srv.NewSession("s", 80, 24, sleepCmd)
			bin, calls := tmuxtest.FlakyBinary(t, "list-panes", 2, failure)
			c := New(srv.Socket, WithBinary(bin), WithTimeout(time.Second))
			ps, err := c.ListPanes(context.Background(), []string{"s"})
			if err != nil || len(ps) != 1 || calls() != 3 {
				t.Fatalf("3 回目で読めるはず: %v %+v calls=%d", err, ps, calls())
			}
		})
	}
}

func TestListPanesRetryIsBounded(t *testing.T) {
	bin, calls := tmuxtest.FlakyBinary(t, "list-panes", 100, busy)
	_, err := New("sctest-unused", WithBinary(bin)).ListPanes(context.Background(), []string{"s"})
	assertTmuxError(t, err, "list-panes")
	if calls() != readAttempts {
		t.Fatalf("calls = %d, want %d", calls(), readAttempts)
	}
}

func TestListPanesDoesNotRetryNoServer(t *testing.T) {
	srv := tmuxtest.New(t) // サーバーは立てない
	bin, calls := tmuxtest.FlakyBinary(t, "list-panes", 0, ":")
	_, err := New(srv.Socket, WithBinary(bin)).ListPanes(context.Background(), []string{"s"})
	if !errors.Is(err, ErrNoServer) || calls() != 1 {
		t.Fatalf("1 回で ErrNoServer のはず: %v calls=%d", err, calls())
	}
}

// 書き込みは、一時的な失敗でも呼び直さない（届いていたら二重に送ることになる）。
func TestSendKeysIsNotRetried(t *testing.T) {
	bin, calls := tmuxtest.FlakyBinary(t, "send-keys", 100, exited)
	err := New("sctest-unused", WithBinary(bin)).SendKeys(context.Background(), "%0", "Enter")
	assertTmuxError(t, err, "send-keys")
	if calls() != 1 {
		t.Fatalf("calls = %d, want 1", calls())
	}
}
