// Package pluginpane は plugin_dir つきで起動したエージェントが idle にいるペインの記録（Issue #203）。queue.json の plugin_panes になる。
package pluginpane

import (
	"slices"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Record は plugin_dir つきで起動したエージェントが idle にいるペイン 1 つの記録。
// 起動し直されたペインを取り違えないよう、そのときの pid と tmux サーバーの起動時刻を持つ。
type Record struct {
	Pane        string `json:"pane"`
	Dir         string `json:"dir"`
	ServerStart string `json:"server_start"`
	AgentPID    int    `json:"agent_pid"`
}

// Records はペインごとに 1 件の記録。
type Records []Record

// Of は p のペインのエージェントが plugin_dir つきで起動したときの plugin_dir（plugin なしは ""）。
// 記録したときと同じエージェント（pid）・tmux サーバーでなければ、起動し直されたペインなので "" とみなす。
func (rs Records) Of(snap *pane.Snapshot, p *pane.PaneState) string {
	for _, r := range rs {
		if r.Pane == p.ID && r.AgentPID == p.AgentPID && r.ServerStart == snap.ServerStart {
			return r.Dir
		}
	}
	return ""
}

// Note は idle に戻った paneID のペイン p を、dir（受理した依頼の plugin_dir）が plugin_dir つきなら plugin つきのペインとして覚える（前の記録は置き換える）。
// pid・tmux サーバーの起動時刻が分からないペインは、別のペインと取り違えないと確かめられないので覚えない。
func (rs *Records) Note(snap *pane.Snapshot, paneID, dir string, p *pane.PaneState) {
	if dir == "" || p == nil || p.AgentPID == 0 || snap.ServerStart == "" {
		return
	}
	*rs = slices.DeleteFunc(*rs, func(r Record) bool { return r.Pane == paneID })
	*rs = append(*rs, Record{Pane: paneID, Dir: dir, ServerStart: snap.ServerStart, AgentPID: p.AgentPID})
}

// Prune はペインがもう無い（一覧が空のときは見ない）・別の tmux サーバーになった記録を外す。変わったら true。
func (rs *Records) Prune(snap *pane.Snapshot) bool {
	n := len(*rs)
	if len(snap.Panes) > 0 {
		*rs = slices.DeleteFunc(*rs, func(r Record) bool {
			_, ok := snap.Find(r.Pane)
			return !ok || (snap.ServerStart != "" && r.ServerStart != snap.ServerStart) // 起動時刻を読めなかったときは外さない
		})
	}
	return len(*rs) != n
}
