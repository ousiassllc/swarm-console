package toolcalls

import (
	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/omp/transcript"
)

// Probe は pid の omp が開いているセッションの記録を読む agent.ToolCallProbe。
// ProcDir は /proc、SessionsDir は omp のセッションの記録の置き場（どちらも空なら本番の場所。テストだけが替える）。
type Probe struct {
	ProcDir     string
	SessionsDir string
}

var _ agent.ToolCallProbe = Probe{}

// Probes は pane_tool_calls・pane_tool_output が使う、エージェント名（アダプタ名）ごとの読み取り。今は omp だけ（Issue #227）。
// claude・codex は載せない（unsupported_agent）。後から足すときはここに入れる。
func Probes() map[string]agent.ToolCallProbe {
	return map[string]agent.ToolCallProbe{"omp": Probe{}}
}

func (p Probe) file(pid int) string { return transcript.SessionFile(p.ProcDir, p.SessionsDir, pid) }

// ToolCalls は pid の記録の、ツール呼び出しを新しいほうから返す。記録が無ければ空のページ（List）。
func (p Probe) ToolCalls(pid, limit, before int) (agent.ToolCallPage, error) {
	return List(p.file(pid), limit, before)
}

// ToolOutput は pid の記録から id のツール呼び出し（結果の本文つき）を返す。無ければ ok=false（Output）。
func (p Probe) ToolOutput(pid int, id string) (agent.ToolCall, string, bool, error) {
	return Output(p.file(pid), id)
}
