package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

const notifyDest = "nd_0123456789abcdef"

// Issue #195: 依頼の通知先 ID（Entry.NotifyID）は、自動クローズの通知（pane.idle_report）に付く。通知先なしの依頼には付かない
// （デフォルトの送り先に届く）。
func TestAutoCloseReportCarriesNotifyID(t *testing.T) {
	for _, want := range []string{"", notifyDest} {
		g := closerig.NewCloseRigFor(t, 0, want)
		g.Finish(t)
		g.IdleFor(t, queue.IdleConfirm)
		rs := g.Sink.IdleReports()
		if len(rs) != 1 || !rs[0].Closed || rs[0].NotifyID != want {
			t.Errorf("通知先 %q の依頼の通知 = %+v", want, rs)
		}
	}
}

// 置いていた通知が、決める前に対象から外れて出るとき（superseded・wait_timeout）も、再起動をはさんでも、通知先 ID を落とさない。
func TestHeldReportKeepsNotifyID(t *testing.T) {
	g := closerig.NewCloseRigFor(t, 0, notifyDest)
	g.Finish(t)
	g.SetState(closerig.FinishedAt, agent.StateIdle)
	held := g.Hold(t)
	if held.NotifyID != notifyDest {
		t.Fatalf("対象の通知先 = %q", held.NotifyID)
	}
	g.Pass(t)
	g.SetState(closerig.FinishedAt+time.Second, agent.StateShell) // 置いたまま、ペインが閉じられた → superseded
	g.Pass(t)
	rs := g.Sink.IdleReports()
	if len(rs) != 1 || rs[0].CloseReason != queue.CloseSuperseded || rs[0].NotifyID != notifyDest {
		t.Fatalf("superseded の通知 = %+v", rs)
	}
}
