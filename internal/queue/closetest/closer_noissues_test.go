package closetest

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/queue"
)

// Issue #240: issues の無い依頼も、idle に戻れば自動クローズして pane.idle_report を出し、comment の鍵を外す。
func TestAutoCloseWithoutIssues(t *testing.T) {
	e := entry("bug-fix-wt")
	e.Comment = "直す内容"
	g := newCloseRigEntry(t, 0, e)
	g.finish(t)
	g.idleFor(t, queue.IdleConfirm)
	rs := g.Sink.idleReports()
	if len(rs) != 1 || !rs[0].Closed || rs[0].Skill != "bug-fix-wt" || len(rs[0].Issues) != 0 {
		t.Fatalf("通知 = %+v", rs)
	}
	mustSubmit(t, g.rig, e, true) // 鍵が残っていれば duplicate_request
}
