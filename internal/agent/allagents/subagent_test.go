package allagents_test

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	_ "github.com/ousiassllc/swarm-console/internal/agent/allagents"
)

// Issue #220: panes_status が型検査で読む agent.SubagentProbe は、omp のアダプタだけが実装している（本番の配線と同じ作り方で確かめる）。
func TestOnlyOmpReadsSubagents(t *testing.T) {
	for _, name := range agent.Names() {
		ad, err := agent.New(name, agent.Overrides{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := ad.(agent.SubagentProbe); ok != (name == "omp") {
			t.Errorf("%s: SubagentProbe = %v", name, ok)
		}
	}
}
