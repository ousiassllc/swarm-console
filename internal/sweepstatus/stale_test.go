package sweepstatus_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/sweepstatus"
)

// started_at が notBefore より前（前のスイープの残り）なら found:false。同じ時刻・あとなら読む。
func TestNotBeforeRejectsLeftoverState(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", iterating)
	started, err := time.Parse(time.RFC3339, startedAt)
	if err != nil {
		t.Fatal(err)
	}
	wantNotFound(t, sweepstatus.Read(t.Context(), dir, started.Add(time.Second)))
	for _, nb := range []time.Time{started, started.Add(-time.Hour)} {
		if got := sweepstatus.Read(t.Context(), dir, nb); !got.Found {
			t.Errorf("notBefore=%v: %+v", nb, got)
		}
	}
}

// サーバーが GIT_DIR 付きで起動されていても、cwd のリポジトリの .sweep/ を読む（別のリポジトリを指さない）。
func TestGitDirEnvDoesNotRedirect(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", iterating)
	other := newRepo(t)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	if got := read(t, dir); !got.Found || got.Detail == nil || got.Phase != "iterating" {
		t.Fatalf("Read = %+v", got)
	}
}

// .sweep/ の 3 つのファイルが FIFO でも、開いて止まらずに found:false（書き手を待たない）。
func TestFIFOIsNotOpened(t *testing.T) {
	dir := newRepo(t)
	put(t, dir, "state.json", iterating)
	if err := os.Remove(filepath.Join(dir, ".sweep", "state.json")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".sweep", "state.json"), 0o600); err != nil {
		t.Skipf("mkfifo できません: %v", err)
	}
	done := make(chan sweepstatus.Status, 1)
	go func() { done <- read(t, dir) }()
	select {
	case got := <-done:
		wantNotFound(t, got)
	case <-time.After(10 * time.Second):
		t.Fatal("FIFO を開いて止まりました")
	}
}
