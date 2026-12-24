package webhooktests

import (
	"encoding/json"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

// Issue #240: issues の無い依頼（comment だけの bug-fix-wt）の queue.started・queue.failed も、issues は null ではなく []。
func TestQueueEventsWithoutIssuesSendEmptyArray(t *testing.T) {
	r := newReceiver(t, "KEY-QN-0000", "TOK-QN-0000")
	g := newRig(t, r.target(3))
	sink := queuehook.New(g.n, nil)
	ev := queueEvent(queueID("d"))
	ev.Skill, ev.Issues, ev.Title = "bug-fix-wt", nil, "swarm-console bug-fix-wt"
	sink.Started(ev)
	sink.Failed(ev)
	hits := waitHits(t, r, 2)
	g.drain()
	for _, h := range hits {
		var m struct {
			Issues json.RawMessage `json:"issues"`
		}
		if err := json.Unmarshal(h.body, &m); err != nil || string(m.Issues) != "[]" {
			t.Errorf("issues = %s (%v)", m.Issues, err)
		}
	}
}
