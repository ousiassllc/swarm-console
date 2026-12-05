package webhooktests

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Issue #93: ペインの位置がずれて最終報告のパスが変わったら、新しいパスで基準を取り直す。
// 別のペインの古い報告（0_T1.md）を「書かれた」と見間違えない。本物の報告が新しいパスに書かれたら送る。
func TestReportPathChangeMidRoundRebaselines(t *testing.T) {
	at := func(g *rig, pos string, state agent.State) {
		p := paneIn("0", state)
		p.Pos, p.Local, p.GlobalPos = pos, pos, "0:"+pos
		g.observe("", p)
	}
	writeT1 := func(g *rig, body string, mtimeSec int64) string {
		path := filepath.Join(g.dir, "reports", "0_T1.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, time.Unix(mtimeSec, 0), time.Unix(mtimeSec, 0)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, setup := range map[string]func(g *rig){
		"working の間にずれる": func(g *rig) {
			at(g, "T2", agent.StateWorking)
			at(g, "T1", agent.StateWorking)
			at(g, "T1", agent.StateIdle)
		},
		"idle で報告を待つ間にずれる": func(g *rig) {
			at(g, "T2", agent.StateWorking)
			at(g, "T2", agent.StateIdle) // T2 の報告はまだ無い
			at(g, "T1", agent.StateIdle)
		},
	} {
		t.Run(name, func(t *testing.T) {
			g, r := idleRig(t)
			writeT1(g, "old\n", 500) // 別のペインの、古い最終報告
			setup(g)
			at(g, "T1", agent.StateIdle)
			if got := len(r.received()); got != 0 {
				t.Fatalf("古い 0_T1.md で送りました: %d 回", got)
			}

			stale := writeT1(g, "the real report\n", 2000) // 本物の報告が新しいパスに書かれた
			at(g, "T1", agent.StateIdle)
			hits := r.received()
			if len(hits) != 1 {
				t.Fatalf("POST = %d 回, want 1\n%s", len(hits), g.logText())
			}
			if pl := payloadOf(t, hits[0]); pl.ReportPath != stale || pl.Pane != "T1" {
				t.Errorf("payload = %+v", pl)
			}
		})
	}
}
