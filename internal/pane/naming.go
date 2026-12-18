package pane

import (
	"sort"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane/layout"
	"github.com/ousiassllc/swarm-console/internal/tmux"
)

// SortPanes は位置順（セッション順 → ウィンドウ → 段 → 列）に並べたコピーを返す。
// セッション順は cfg.Sessions の順で、未知のセッションは最後に名前順。
func SortPanes(panes []tmux.PaneInfo, cfg *config.Config) []tmux.PaneInfo {
	out := append([]tmux.PaneInfo(nil), panes...)
	order := map[string]int{}
	if cfg != nil {
		for i, s := range cfg.Sessions {
			order[s] = i
		}
	}
	rank := func(s string) int {
		if i, ok := order[s]; ok {
			return i
		}
		return len(order)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case rank(a.Session) != rank(b.Session):
			return rank(a.Session) < rank(b.Session)
		case a.Session != b.Session:
			return a.Session < b.Session
		case a.Window != b.Window:
			return a.Window < b.Window
		case a.Top != b.Top:
			return a.Top < b.Top
		case a.Left != b.Left:
			return a.Left < b.Left
		}
		return a.PaneIndex < b.PaneIndex
	})
	return out
}

// NamePositions はペインの座標から位置の名前を付ける（FR-POS-1〜5・P-07）。キーは tmux ID。
// 段・列の判定はウィンドウごと。固定名（pane_names）があれば自動名より優先する。
func NamePositions(panes []tmux.PaneInfo, cfg *config.Config) map[string]string {
	return layout.Names(panes, cfg, false)
}

// NameLocalPositions は NamePositions と同じ規則で、セッションの接頭辞を付けない名前（セッション内の位置）を付ける。
// セッションを絞った応答（panes_status など）とペイン引数の解決に使う。
func NameLocalPositions(panes []tmux.PaneInfo, cfg *config.Config) map[string]string {
	return layout.Names(panes, cfg, true)
}

// ComputeLayout は panes_status の layout を返す。複数セッションのときは、既定セッション
// （ペインが無ければセッション順で最初にペインのあるセッション）の最初のウィンドウの段数と各段の列数。
func ComputeLayout(panes []tmux.PaneInfo, cfg *config.Config) Layout {
	sorted := SortPanes(panes, cfg)
	if len(sorted) == 0 {
		return Layout{Cols: []int{}}
	}
	cols := layout.Cols(sorted, layout.DefaultSession(cfg))
	return Layout{Rows: len(cols), Cols: cols}
}
