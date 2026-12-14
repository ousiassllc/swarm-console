package rewrittentests

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// Issue #206: 同じペインで前の作業の pane.idle_report を送ったあとでも、新しい dispatch が完了して idle になったら、毎回 pane.idle_report が飛ぶ。
// newRig は前の作業（1 件目）の件を送ったあとのペインなので、以下は「同じペインに入れた新しい作業」。

// idleReports は届いた POST のうち pane.idle_report の数（asking の件は数えない）。
func (g *rig) idleReports() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, p := range g.posts {
		if p.Event == webhook.EventPaneIdleReport {
			n++
		}
	}
	return n
}

// 新しい dispatch が working になり、最終報告を書いて idle になったら、新しい event_id で 1 回だけ送る。
func TestNewDispatchInSamePaneAfterIdleReportPostsOnce(t *testing.T) {
	g := newRig(t)
	g.see(agent.StateWorking) // 新しい dispatch
	g.write("second work, a different and longer report\n")
	g.see(agent.StateWorking)
	g.idle(4)
	if got := g.idleReports(); got != 2 || g.posts[0].EventID == g.posts[1].EventID {
		t.Fatalf("新しい作業の完了で pane.idle_report = %d 回, want 2: %+v\n%s", got, g.posts, g.logs.String())
	}
}

// 作業の途中で idle を見て（最終報告はまだ）、次のスナップショットまでの間に最終報告が書かれて working に戻ったときも、その作業の idle で送る。
// working に戻ったときの最終報告で比べる元を取り直すと、書かれたことを見落として、そのあと何度 idle を見ても送らない。
func TestReportWrittenBetweenIdleAndWorkingPostsOnNextIdle(t *testing.T) {
	for _, tc := range []struct {
		name    string
		between []agent.State // 最終報告が書かれたあと、working に戻るまでに見る状態
	}{
		{"working に戻る", nil},
		{"asking をはさんで working に戻る", []agent.State{agent.StateAsking}},
		{"stalled を見る", []agent.State{agent.StateStalled}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t)
			g.see(agent.StateWorking) // 新しい dispatch
			g.see(agent.StateIdle)    // 作業の途中の idle（最終報告はまだ書き直されていない）
			g.write("this work is done, and the report is longer than any before\n")
			for _, s := range tc.between {
				g.see(s)
			}
			g.see(agent.StateWorking)
			g.idle(2)
			if got := g.idleReports(); got != 2 {
				t.Fatalf("作業の完了で pane.idle_report = %d 回, want 2\n%s", got, g.logs.String())
			}
		})
	}
}
