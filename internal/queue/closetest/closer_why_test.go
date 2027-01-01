package closetest

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autoclose"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// 閉じなかった理由（why）は、serve の既定のログレベル（INFO）で見える。DEBUG 止まりだと、完了したのに閉じないペインの原因が分からない。
func TestAutoCloseLogsWhyAtInfo(t *testing.T) {
	g := closerig.NewCloseRig(t)
	var buf bytes.Buffer
	g.Closer = g.NewCloser(func(o *autoclose.CloserOptions) {
		o.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	})
	g.Finish(t)
	g.Probe.SetJobs(true)
	g.IdleFor(t, queue.IdleConfirm)

	if g.ClosedCount() != 0 {
		t.Fatalf("ジョブがあるのに閉じた: %v", g.Cl.Closed)
	}
	var found bool
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=INFO") && strings.Contains(l, "why=background_jobs") {
			found = true
		}
	}
	if !found {
		t.Fatalf("INFO で why=background_jobs が出ていません: %q", buf.String())
	}
}
