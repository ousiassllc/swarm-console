// Package toolintegration は file_get・ask_pick・tmux の複数セッションの統合テスト。test/integration の直下の行数上限（.linterly.yml）のため、別のパッケージに置く。
package toolintegration

import (
	"testing"

	"github.com/ousiassllc/swarm-console/test/integration/harness"
)

func TestMain(m *testing.M) { harness.Main(m) }
