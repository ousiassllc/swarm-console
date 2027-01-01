// Package queuetool は順番待ちの依頼を操作するツール queue_cancel・queue_move_front のハンドラ。
package queuetool

import "github.com/ousiassllc/swarm-console/internal/tools/toolkit"

// env はハンドラが共有する依存。
type env struct {
	*toolkit.Env
}
