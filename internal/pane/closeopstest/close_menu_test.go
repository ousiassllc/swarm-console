package closeopstest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	_ "github.com/ousiassllc/swarm-console/internal/agent/omp"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// 貼り付けの確認メニューが開いたペインの capture が失敗しても、メニューが無いとみなして C-c を送らない（Issue #259）。
// 読めたらメニューを閉じてから C-c。読めないままなら /exit を打たずにエラー。
func TestCloseWaitsForReadableScreenBeforeCtrlC(t *testing.T) {
	for _, tc := range []struct {
		name      string
		unread    time.Duration
		wantError bool
	}{{"しばらくして読める", time.Second, false}, {"読めないまま", time.Hour, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.env.Adapters["omp"] = agenttest.New(t, "omp")
			screen := func(name string) string {
				return strings.Join(agent.SampleLines(agenttest.Text(t, "omp", name)), "\n")
			}
			ref := f.single(screen("paste-prompt.txt"), []string{"omp"})
			captures, failUntil := 0, time.Time{}
			f.env.Tmux.OnCapture(func() {
				var err error
				if captures++; captures == 2 { // 1 回目は状態の判定（idle）。そのあとから読めなくなる
					failUntil = f.env.Clock.Now().Add(tc.unread)
				}
				if f.env.Clock.Now().Before(failUntil) {
					err = errors.New("capture")
				}
				f.env.Tmux.SetCaptureErr("%0", err)
			})
			typed := ""
			f.env.Tmux.OnOp(func(o panetest.Op) {
				switch {
				case o.Kind == "keys" && o.Keys[0] == "Escape":
					f.env.Tmux.SetScreen("%0", screen("paste-pending.txt"))
				case o.Kind == "literal":
					typed = o.Text
				case o.Kind == "keys" && o.Keys[0] == "Enter" && (typed == "/exit" || typed == "clear"):
					f.becomeShell("~ $ ")
				}
			})
			_, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
			ops := opStrings(f)
			if tc.wantError {
				if code(err) != apperr.TmuxError || len(ops) != 0 {
					t.Fatalf("err=%v ops=%v", err, ops)
				}
				return
			}
			if err != nil || !slices.Equal(ops[:3], []string{"keys %0 Escape", "keys %0 C-c", `literal %0 "/exit"`}) {
				t.Fatalf("err=%v ops=%v", err, ops)
			}
		})
	}
}
