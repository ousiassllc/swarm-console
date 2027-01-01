package closetest

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
)

// Issue #240: issues の無い依頼も、idle に戻れば自動クローズして pane.idle_report を出し、comment の鍵を外す。
func TestAutoCloseWithoutIssues(t *testing.T) {
	e := closerig.Entry("bug-fix-wt")
	e.Comment = "直す内容"
	g := closerig.NewCloseRigEntry(t, 0, e)
	g.Finish(t)
	g.IdleFor(t, queue.IdleConfirm)
	rs := g.Sink.IdleReports()
	if len(rs) != 1 || !rs[0].Closed || rs[0].Skill != "bug-fix-wt" || len(rs[0].Issues) != 0 {
		t.Fatalf("通知 = %+v", rs)
	}
	closerig.MustSubmit(t, g.Rig, e, true) // 鍵が残っていれば duplicate_request
}
