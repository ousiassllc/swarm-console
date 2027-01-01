package taskexttests_test

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// env は taskenv.Env に、このパッケージの補助メソッドを足すための型。
type env struct{ *taskenv.Env }

func newEnv(t *testing.T, states map[string]agent.State) *env {
	t.Helper()
	return &env{taskenv.NewEnv(t, states)}
}
