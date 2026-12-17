package omp

import (
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/omp/subagents"
)

// Subagents は pid の omp が開いているセッションの記録と同じ名前のフォルダから、サブエージェントの一覧を作る（Issue #220）。
func (a *adapter) Subagents(pid int, now time.Time) []agent.Subagent {
	if main := a.sessionFile(pid); main != "" {
		return a.subs.List(main, subagents.ProcessStart(a.procDir, pid), now)
	}
	return nil
}
