package queue

import "github.com/ousiassllc/swarm-console/internal/pane"

// PluginDirs は snap のペインのうち、エージェントを plugin_dir つきで起動したものの plugin_dir（ペイン ID → plugin_dir）。panes_status が使う（Issue #210）。
// 覚えているのは、idle に戻ったペイン（pid・tmux サーバーが同じものだけ）と、plugin_dir つきの依頼を受理して idle に戻ったと確かめる前のペイン。
// plugin なしで起動した・shell に戻った・このサーバーが起動を覚えていないペインは載せない。読むだけで、queue.json は書かない。
func (s *Scheduler) PluginDirs(snap *pane.Snapshot) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for i := range snap.Panes {
		if dir := s.plugins.Of(snap, &snap.Panes[i]); dir != "" {
			out[snap.Panes[i].ID] = dir
		}
	}
	for _, a := range s.active {
		if fate, _ := fateOf(snap, a); a.PluginDir != "" && fate != fateGone {
			out[a.Pane] = a.PluginDir
		}
	}
	return out
}
