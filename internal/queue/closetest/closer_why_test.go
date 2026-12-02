package closetest

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// 閉じなかった理由（why）は、serve の既定のログレベル（INFO）で見える。DEBUG 止まりだと、完了したのに閉じないペインの原因が分からない。
func TestAutoCloseLogsWhyAtInfo(t *testing.T) {
	g := newCloseRig(t)
	var buf bytes.Buffer
	g.closer = queue.NewCloser(queue.CloserOptions{
		Scheduler: g.Scheduler, Panes: g.Reg, Adapters: map[string]agent.Adapter{"omp": g.probe}, ReportDir: g.dir,
		Notes: g.notes, Close: g.cl.close, Archiver: g.arch,
		Logger: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})),
	})
	g.finish(t)
	g.probe.SetJobs(true)
	g.idleFor(t, queue.IdleWindow)

	if g.closedCount() != 0 {
		t.Fatalf("ジョブがあるのに閉じた: %v", g.cl.closed)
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
