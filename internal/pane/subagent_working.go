package pane

import "github.com/ousiassllc/swarm-console/internal/agent"

// markSubagentWorking は、本体の画面が入力待ち（idle）でも、サブエージェントが 1 つでも running のペインを working にする（Issue #222）。
// 空きペインや終わったペインと数えないため。ここで決めた状態を idle 通知・自動クローズ・pane_close などが共通で読む。
// 画面が動かなくても stalled にしない（waiting。サブエージェント待ちを止まってそうと扱わない Issue #218 と同じ）。
// running が 0 件になれば何もしないので、本体の状態のまま判定される。サブエージェントを持たないアダプタ（claude・codex）・pid の分からないペインは変えない。
func (r *SnapshotRegistry) markSubagentWorking(ad agent.Adapter, pid int, o *observation) {
	sp, ok := ad.(agent.SubagentProbe)
	if !ok || pid == 0 || o.state != agent.StateIdle {
		return
	}
	if agent.AnyRunning(sp.Subagents(pid, r.clk.Now())) {
		o.state, o.waiting = agent.StateWorking, true
	}
}
