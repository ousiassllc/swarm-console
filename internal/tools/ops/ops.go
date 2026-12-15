// Package ops は操作系の MCP ツール 17 個（ask_pick・send_text・send_escape・pane_start・pane_close・dispatch・dispatch_task・queue_cancel・queue_move_front・
// notify_add・notify_list・notify_remove・notify_set_secret・note_set・note_log・file_get・dir_list）のハンドラを持つ。/ops だけに出る（API 仕様 §1.1）。
package ops

import "github.com/ousiassllc/swarm-console/internal/tools/toolkit"

// env は操作系のハンドラが共有する依存。
type env struct {
	*toolkit.Env
}

// Tools は操作系のツールを登録順で返す。
func Tools(e *toolkit.Env) []toolkit.Tool {
	h := &env{e}
	return []toolkit.Tool{
		h.askPickTool(),
		h.sendTextTool(),
		h.sendEscapeTool(),
		h.paneStartTool(),
		h.paneCloseTool(),
		h.dispatchTool(),
		h.dispatchTaskTool(),
		h.queueCancelTool(),
		h.queueMoveFrontTool(),
		h.notifyAddTool(),
		h.notifyListTool(),
		h.notifyRemoveTool(),
		h.notifySetSecretTool(),
		h.noteSetTool(),
		h.noteLogTool(),
		h.fileGetTool(),
		h.dirListTool(),
	}
}
