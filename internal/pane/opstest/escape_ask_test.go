package opstest

import (
	"context"
	"slices"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// Issue #185: 質問の枠にフォーカスがある限り、質問中の 1 回目の Esc は入力欄へフォーカスを移すだけで、質問は開いたまま（omp v19）。
// 質問のままなら Esc をもう 1 回だけ送り、取り消せたら中断できたと返す。
func TestEscapeOnAskingPaneSendsSecondEscapeWhenQuestionStays(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenAsk("omp", "q", 1, false, "A"), []string{"omp"})
	f.env.Tmux.OnOp(func(panetest.Op) {
		if f.env.Tmux.CountKeys("Escape") == 2 { // 1 回目は質問のまま（フォーカスが移っただけ）
			f.env.Tmux.SetScreen("%0", panetest.ScreenIdle("omp"))
		}
	})
	res, err := run(t, f.env.Clock, func() (pane.EscapeResult, error) { return f.op.Escape(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.Interrupted || res.State != agent.StateIdle {
		t.Fatalf("res = %+v", res)
	}
	if got := opStrings(f); !slices.Equal(got, []string{"keys %0 Escape", "keys %0 Escape"}) {
		t.Fatalf("ops = %v", got)
	}
	if logs := f.env.Notes.Logs(); len(logs) != 1 {
		t.Fatalf("logs = %v（Esc を何回送っても記録は 1 行）", logs)
	}
}

// 2 回送っても質問のままなら、3 回目は送らず ok=false・state=asking を返す。
func TestEscapeOnAskingPaneStopsAfterSecondEscape(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenAsk("omp", "q", 1, false, "A"), []string{"omp"})
	res, err := run(t, f.env.Clock, func() (pane.EscapeResult, error) { return f.op.Escape(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Interrupted || res.State != agent.StateAsking {
		t.Fatalf("res = %+v", res)
	}
	if n := f.env.Tmux.CountKeys("Escape"); n != 2 {
		t.Fatalf("Esc = %d 回, want 2", n)
	}
}
