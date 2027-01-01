package webhooktests

import (
	"encoding/json"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
	"github.com/ousiassllc/swarm-console/internal/webhook/webhooktests/hookrig"
)

// Issue #240: issues の無い依頼（comment だけの bug-fix-wt）の queue.started・queue.failed も、issues は null ではなく []。
func TestQueueEventsWithoutIssuesSendEmptyArray(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-QN-0000", "TOK-QN-0000")
	g := hookrig.NewRig(t, r.Target(3))
	sink := queuehook.New(g.N, nil)
	ev := queueEvent(queueID("d"))
	ev.Skill, ev.Issues, ev.Title = "bug-fix-wt", nil, "swarm-console bug-fix-wt"
	sink.Started(ev)
	sink.Failed(ev)
	hits := waitHits(t, r, 2)
	g.Drain()
	for _, h := range hits {
		var m struct {
			Issues json.RawMessage `json:"issues"`
		}
		if err := json.Unmarshal(h.Body, &m); err != nil || string(m.Issues) != "[]" {
			t.Errorf("issues = %s (%v)", m.Issues, err)
		}
	}
}
