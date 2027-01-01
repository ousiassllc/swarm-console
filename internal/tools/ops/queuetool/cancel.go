package queuetool

import (
	"context"
	"encoding/json"

	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

const descQueueCancel = "dispatch_task の順番待ち（waiting）と failed を取り消す（ok: true・canceled: true。failed は消すとすぐ重複判定から外れる）。starting と、ペインが作業中（working・asking・stalled）の依頼は消さず ok: false と state（あれば pane）を返し、動いている omp には何も送らない（Esc も送らない）。"

// Cancel はツール queue_cancel。
func Cancel(e *toolkit.Env) toolkit.Tool { return (&env{e}).queueCancelTool() }

type queueCancelArgs struct {
	QueueID *string `json:"queue_id"`
}

// queueCancelJSON は queue_cancel の応答。消せたら（waiting・failed）ok: true・canceled: true。
// 消さなかったときは ok: false・canceled: false に、いまの state（starting・作業中は working）と、ペインがあれば pane。
type queueCancelJSON struct {
	OK       bool   `json:"ok"`
	Canceled bool   `json:"canceled"`
	QueueID  string `json:"queue_id"`
	State    string `json:"state,omitempty"`
	Pane     string `json:"pane,omitempty"`
}

func (e *env) queueCancelTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "queue_cancel",
		Description: descQueueCancel,
		Scope:       toolkit.ScopeOps,
		Schema:      toolkit.Object([]string{"queue_id"}, toolkit.Props{"queue_id": toolkit.StrProp("dispatch_task が返した queue_id（q_ ＋ 32 桁の小文字 hex）")}),
		Handler:     e.queueCancel,
	}
}

func (e *env) queueCancel(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a queueCancelArgs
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
	res, err := e.Queue.Cancel(ctx, id, e.SessionVisible(c))
	if err != nil {
		return toolkit.Result{}, err
	}
	return toolkit.MarshalResult(queueCancelJSON{OK: res.Canceled, Canceled: res.Canceled, QueueID: id, State: res.State, Pane: res.Pane})
}
