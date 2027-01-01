package queuetool

import (
	"context"
	"encoding/json"

	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

const descQueueMoveFront = "順番待ちの waiting の依頼を、waiting の先頭（dispatch_task の front: true で入れた依頼よりも前）へ移す（応答は ok: true・queue_id・position）。" +
	"走っている依頼・starting は追い越さない（position は starting のあと）。同じ repo のスイープに止められている依頼（held_by）は、先頭へ移しても前のスイープが終わるまで流れない。" +
	"starting・failed・受理済み（作業中）は invalid_state（state と、あれば pane）。無い queue_id は not_found。"

// MoveFront はツール queue_move_front。
func MoveFront(e *toolkit.Env) toolkit.Tool { return (&env{e}).queueMoveFrontTool() }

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
