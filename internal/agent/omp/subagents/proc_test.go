package subagents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// プロセスの起動時刻は btime + starttime/100。comm に空白・括弧があっても、最後の `) ` の後ろから数える（starttime は 22 番目）。
func TestProcessStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "100"), 0o750); err != nil {
		t.Fatal(err)
	}
	fields := make([]string, 20) // state（3 番目）から starttime（22 番目）まで
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[19] = fmt.Sprint(1250 * clockTicks)
	stat := fmt.Sprintf("100 (omp (x) y) %s\n", strings.Join(fields, " "))
	if err := os.WriteFile(filepath.Join(dir, "100", "stat"), []byte(stat), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte("cpu 1 2 3\nbtime 1000000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := ProcessStart(dir, 100), time.Unix(1000000+1250, 0); !got.Equal(want) {
		t.Errorf("ProcessStart = %v, want %v", got, want)
	}
	if got := ProcessStart(dir, 999); !got.IsZero() {
		t.Errorf("プロセスが無いのに = %v", got)
	}
}
