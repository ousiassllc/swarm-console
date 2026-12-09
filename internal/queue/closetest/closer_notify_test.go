package closetest

import (
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

const notifyDest = "nd_0123456789abcdef"

// Issue #195: 依頼の通知先 ID（Entry.NotifyID）は、自動クローズの通知（pane.idle_report）に付く。通知先なしの依頼には付かない
// （デフォルトの送り先に届く）。
func TestAutoCloseReportCarriesNotifyID(t *testing.T) {
	for _, want := range []string{"", notifyDest} {
		g := newCloseRigFor(t, 0, want)
		g.finish(t)
		g.idleFor(t, queue.IdleConfirm)
		rs := g.Sink.idleReports()
		if len(rs) != 1 || !rs[0].Closed || rs[0].NotifyID != want {
			t.Errorf("通知先 %q の依頼の通知 = %+v", want, rs)
		}
	}
}

// 置いていた通知が、決める前に対象から外れて出るとき（superseded・wait_timeout）も、再起動をはさんでも、通知先 ID を落とさない。
func TestHeldReportKeepsNotifyID(t *testing.T) {
	g := newCloseRigFor(t, 0, notifyDest)
	g.finish(t)
	g.setState(finishedAt, agent.StateIdle)
	held := g.hold(t)
	if held.NotifyID != notifyDest {
		t.Fatalf("対象の通知先 = %q", held.NotifyID)
	}
	g.pass(t)
	g.setState(finishedAt+time.Second, agent.StateShell) // 置いたまま、ペインが閉じられた → superseded
	g.pass(t)
	rs := g.Sink.idleReports()
	if len(rs) != 1 || rs[0].CloseReason != queue.CloseSuperseded || rs[0].NotifyID != notifyDest {
		t.Fatalf("superseded の通知 = %+v", rs)
	}
}
