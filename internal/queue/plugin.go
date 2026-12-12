package queue

import (
	"slices"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// pluginOfLocked は p のペインのエージェントが plugin_dir つきで起動したときの plugin_dir（plugin なしは ""）。
// 記録したときと同じエージェント（pid）・tmux サーバーでなければ、起動し直されたペインなので "" とみなす。
func (s *Scheduler) pluginOfLocked(snap *pane.Snapshot, p *pane.PaneState) string {
	for _, r := range s.plugins {
		if r.Pane == p.ID && r.AgentPID == p.AgentPID && r.ServerStart == snap.ServerStart {
			return r.Dir
		}
	}
	return ""
}

// notePluginLocked は（pid・tmux サーバーの起動時刻が分からないペインは、別のペインと取り違えないと確かめられないので覚えない）idle に戻った a のペイン p を、a が plugin_dir つきなら plugin つきのペインとして覚える（前の記録は置き換える）。
func (s *Scheduler) notePluginLocked(snap *pane.Snapshot, a active, p *pane.PaneState) {
	if a.PluginDir == "" || p == nil || p.AgentPID == 0 || snap.ServerStart == "" { // 別のペインと取り違えないと確かめられないものは覚えない（closable と同じ）
		return
	}
	s.plugins = slices.DeleteFunc(s.plugins, func(r panePlugin) bool { return r.Pane == a.Pane })
	s.plugins = append(s.plugins, panePlugin{Pane: a.Pane, Dir: a.PluginDir, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}

// prunePluginsLocked は plugin つきのペインの記録のうち、ペインがもう無い（一覧が空のときは見ない）・別の tmux サーバーになったものを外す。変わったら true。
func (s *Scheduler) prunePluginsLocked(snap *pane.Snapshot) bool {
	n := len(s.plugins)
	if len(snap.Panes) > 0 {
		s.plugins = slices.DeleteFunc(s.plugins, func(r panePlugin) bool {
			_, ok := snap.Find(r.Pane)
			return !ok || (snap.ServerStart != "" && r.ServerStart != snap.ServerStart) // 起動時刻を読めなかったときは外さない
		})
	}
	return len(s.plugins) != n
}
