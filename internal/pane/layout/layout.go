// Package layout はペインの位置・レイアウト計算（名前の付け方・段ごとの列数）を持つ。
// pane パッケージの公開関数（NamePositions・NameLocalPositions・ComputeLayout）の本体で、pane を import しない。
package layout

import (
	"sort"
	"strconv"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/tmux"
)

// DefaultSession は位置の接頭辞を省略するセッション。default_session が空でセッションが 1 つだけならそれ（FR-POS-1）。
func DefaultSession(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	if cfg.DefaultSession == "" && len(cfg.Sessions) == 1 {
		return cfg.Sessions[0]
	}
	return cfg.DefaultSession
}

type windowKey struct {
	session string
	window  int
}

// rowsOf は 1 ウィンドウのペインを段ごとに分ける。段は Top の異なる値の昇順、段内は Left → PaneIndex 順。
func rowsOf(panes []tmux.PaneInfo) [][]tmux.PaneInfo {
	sorted := append([]tmux.PaneInfo(nil), panes...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Top != b.Top {
			return a.Top < b.Top
		}
		if a.Left != b.Left {
			return a.Left < b.Left
		}
		return a.PaneIndex < b.PaneIndex
	})
	var rows [][]tmux.PaneInfo
	for i, p := range sorted {
		if i == 0 || p.Top != sorted[i-1].Top {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], p)
	}
	return rows
}

// rowName は段の名前。1 段は T、2 段は T・B、3 段以上は R1・R2…（FR-POS-2）。
func rowName(i, n int) string {
	switch {
	case n >= 3:
		return "R" + strconv.Itoa(i+1)
	case i == 0:
		return "T"
	}
	return "B"
}

// Names はペインの座標から位置の名前を付ける。キーは tmux ID。
// local が true のときはセッションの接頭辞を付けない名前（セッション内の位置）にする。
// 段・列の判定はウィンドウごと。固定名（pane_names）があれば自動名より優先する。
func Names(panes []tmux.PaneInfo, cfg *config.Config, local bool) map[string]string {
	windows := map[windowKey][]tmux.PaneInfo{}
	perSession := map[string]map[int]bool{}
	for _, p := range panes {
		k := windowKey{p.Session, p.Window}
		windows[k] = append(windows[k], p)
		if perSession[p.Session] == nil {
			perSession[p.Session] = map[int]bool{}
		}
		perSession[p.Session][p.Window] = true
	}
	def := DefaultSession(cfg)
	names := make(map[string]string, len(panes))
	for k, ps := range windows {
		prefix := ""
		if k.session != def && !local {
			prefix = k.session + ":"
		}
		if len(perSession[k.session]) > 1 {
			prefix += "w" + strconv.Itoa(k.window) + "."
		}
		rows := rowsOf(ps)
		for r, row := range rows {
			for c, p := range row {
				names[p.ID] = prefix + rowName(r, len(rows)) + strconv.Itoa(c+1)
				if n, ok := FixedName(p, cfg); ok {
					names[p.ID] = n
				}
			}
		}
	}
	return names
}

// FixedName は pane_names の固定名（キーは <セッション>:<ウィンドウ>.<ペイン番号>）。あればその名前と true。
// 固定名はセッションをまたいで一意（接頭辞のない位置のように、セッション内でだけ通じる名前ではない）。
func FixedName(p tmux.PaneInfo, cfg *config.Config) (string, bool) {
	if cfg == nil {
		return "", false
	}
	key := p.Session + ":" + strconv.Itoa(p.Window) + "." + strconv.Itoa(p.PaneIndex)
	n, ok := cfg.PaneNames[key]
	return n, ok && n != ""
}

// Cols は位置順に並べたペイン（pane.SortPanes の結果。空でない）から、各段の列数を返す。
// def（既定セッション）にペインがあればそのセッション、無ければ先頭のペインのセッションの、最初のウィンドウを対象にする。
func Cols(sorted []tmux.PaneInfo, def string) []int {
	session := sorted[0].Session
	for _, p := range sorted {
		if def != "" && p.Session == def {
			session = def
			break
		}
	}
	window, found := 0, false
	var target []tmux.PaneInfo
	for _, p := range sorted {
		if p.Session != session {
			continue
		}
		if !found {
			window, found = p.Window, true
		}
		if p.Window == window {
			target = append(target, p)
		}
	}
	rows := rowsOf(target)
	cols := make([]int, len(rows))
	for i, r := range rows {
		cols[i] = len(r)
	}
	return cols
}
