package queue

import (
	"slices"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// pluginOfLocked は p のペインのエージェントが plugin_dir つきで起動したときの plugin_dir を返す（plugin なしは ""）。
// 記録したときと同じエージェント（pid）・tmux サーバーでなければ、起動し直されたペインなので "" とみなす（古い記録はペインごとに置き換わるので、溜まらない）。
func (s *Scheduler) pluginOfLocked(snap *pane.Snapshot, p *pane.PaneState) string {
	for _, r := range s.plugins {
		if r.Pane == p.ID && r.AgentPID == p.AgentPID && r.ServerStart == snap.ServerStart {
			return r.Dir
		}
	}
	return ""
}

// notePluginLocked は idle に戻った a のペイン p を、a が plugin_dir つきなら plugin つきで起動したペインとして覚える（同じペインの前の記録は置き換える）。
func (s *Scheduler) notePluginLocked(snap *pane.Snapshot, a active, p *pane.PaneState) {
	if a.PluginDir == "" || p == nil {
		return
	}
	s.plugins = slices.DeleteFunc(s.plugins, func(r panePlugin) bool { return r.Pane == a.Pane })
	s.plugins = append(s.plugins, panePlugin{Pane: a.Pane, Dir: a.PluginDir, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}
