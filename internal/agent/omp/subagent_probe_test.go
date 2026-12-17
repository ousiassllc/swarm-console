package omp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Issue #220: Subagents は pid の omp が開いているセッションの記録と同じ名前のフォルダを読む。セッションを開いていない pid は nil。
func TestSubagentsOfOpenSession(t *testing.T) {
	g := newSessRig(t)
	main, now := filepath.Join(g.dir, "2026-11-20T11-00-00-000Z_aaaa.jsonl"), time.Now()
	g.write(main, msg(ts(1), "user", ""))
	g.open(100, 3, main)
	sub := filepath.Join(g.dir, "2026-11-20T11-00-00-000Z_aaaa", "Fix.jsonl")
	if err := os.MkdirAll(filepath.Dir(sub), 0o750); err != nil {
		t.Fatal(err)
	}
	g.write(sub, `{"type":"session","timestamp":"`+now.Add(-time.Minute).Format(time.RFC3339Nano)+`","parentSession":"`+main+`"}`,
		`{"type":"message","timestamp":"`+now.Add(-time.Second).Format(time.RFC3339Nano)+`","message":{"role":"assistant","stopReason":"toolUse"}}`)
	if got := g.a.Subagents(100, now); len(got) != 1 || got[0].ID != "Fix" || got[0].State != agent.SubagentRunning {
		t.Fatalf("Subagents(100) = %+v, want 動いている Fix 1 件", got)
	}
	if got := g.a.Subagents(999, now); got != nil {
		t.Errorf("セッションを開いていない pid = %+v, want nil", got)
	}
}
