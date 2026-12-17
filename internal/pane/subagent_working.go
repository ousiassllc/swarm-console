package pane

import "github.com/ousiassllc/swarm-console/internal/agent"

// markSubagentWorking は、本体の画面が入力待ち（idle）でも、サブエージェントが 1 つでも動いている（Subagent.Running）ペインを working にする（Issue #222）。
// 空きペインや終わったペインと数えないため。ここで決めた状態を idle 通知・自動クローズ・pane_close などが共通で読む。
// 画面が working と読めても WaitProbe が当たらないペインも、画面が動かなくても stalled にしない（waiting。サブエージェント待ちを止まってそうと扱わない Issue #218 と同じ）。
// 動いているものが 0 件（終わった・止まった・SubagentStaleAfter を超えて更新が無い）なら何もしない。サブエージェントを持たないアダプタ・pid の分からないペイン・質問中も変えない。
func (r *SnapshotRegistry) markSubagentWorking(ad agent.Adapter, pid int, o *observation) {
	sp, ok := ad.(agent.SubagentProbe)
	if !ok || pid == 0 || o.waiting || (o.state != agent.StateIdle && o.state != agent.StateWorking) {
		return
	}
	if now := r.clk.Now(); agent.AnyRunning(sp.Subagents(pid, now), now) {
		o.state, o.waiting = agent.StateWorking, true
	}
}
