package ops

import (
	"context"
	"encoding/json"

	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

type queueMoveFrontArgs struct {
	QueueID *string `json:"queue_id"`
}

// queueMoveFrontJSON は queue_move_front の応答。position は移したあとの順番（1 始まり。starting が先）。
type queueMoveFrontJSON struct {
	OK       bool   `json:"ok"`
	QueueID  string `json:"queue_id"`
	Position int    `json:"position"`
}

func (e *env) queueMoveFrontTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "queue_move_front",
		Description: descQueueMoveFront,
		Scope:       toolkit.ScopeOps,
		Schema:      toolkit.Object([]string{"queue_id"}, toolkit.Props{"queue_id": toolkit.StrProp("dispatch_task が返した queue_id（q_ ＋ 32 桁の小文字 hex）。waiting のものだけ")}),
		Handler:     e.queueMoveFront,
	}
}

func (e *env) queueMoveFront(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a queueMoveFrontArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	id, err := toolkit.RequireStr(a.QueueID, "queue_id")
	if err != nil {
		return toolkit.Result{}, err
	}
	if !queue.ValidID(id) {
		return toolkit.Result{}, toolkit.InvalidArg("queue_id")
	}
	pos, err := e.Queue.MoveFront(ctx, id, e.SessionVisible(c))
	if err != nil {
		return toolkit.Result{}, err
	}
	return toolkit.MarshalResult(queueMoveFrontJSON{OK: true, QueueID: id, Position: pos})
}
