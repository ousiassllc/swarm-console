package registrytest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/tmux"
	"github.com/ousiassllc/swarm-console/internal/tmux/tmuxtest"
)

// Issue #260: tmux が動いていて一覧の呼び出しが一時的に失敗しただけなら、tmux_unavailable にせず呼び直した結果を返す。
func TestSnapshotSurvivesTransientListFailure(t *testing.T) {
	srv := tmuxtest.New(t)
	env := panetest.NewEnv()
	id := srv.NewSession(env.Cfg.Sessions[0], 80, 24, "exec sleep 600")
	bin, _ := tmuxtest.FlakyBinary(t, "list-panes", 1, "exec sleep 30") // 1 回目は上限の超過
	r, err := pane.NewRegistry(pane.Deps{
		Cfg: env.Cfg, Tmux: tmux.New(srv.Socket, tmux.WithBinary(bin), tmux.WithTimeout(time.Second)),
		Host: env.Host, Adapters: env.Adapters, Notes: env.Notes, Clock: env.Clock, FS: env.FS,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := mustRefresh(t, r)
	if len(s.Panes) != 1 || s.Panes[0].ID != id || !s.TmuxSession || len(s.Warnings) != 0 {
		t.Fatalf("呼び直して読めるはず: panes=%+v warnings=%+v", s.Panes, s.Warnings)
	}
}
