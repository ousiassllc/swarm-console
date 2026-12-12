package view

import (
	"context"
	"encoding/json"

	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/sweepstatus"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

type sweepStatusArgs struct {
	QueueID *string `json:"queue_id"`
}

func (e *env) sweepStatusTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "sweep_status",
		Description: descSweepStatus,
		Scope:       toolkit.ScopeReport,
		Schema:      toolkit.Object([]string{"queue_id"}, toolkit.Props{"queue_id": toolkit.StrProp("スイープ系（issue-sweep・refine-sweep）の依頼の queue_id（q_ ＋ 32 桁の小文字 hex）")}),
		Handler:     e.sweepStatus,
	}
}

// sweepStatus は依頼の cwd のメインのリポジトリの .sweep/ を読んで返す（Issue #200）。読むだけで書かない。
// スイープ系でない依頼は invalid_args、無い・見えない queue_id は not_found。まだ始まっていない（waiting）依頼・.sweep/ が無い・読めない・形が違うときは found: false。
func (e *env) sweepStatus(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a sweepStatusArgs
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
	ref, err := e.Queue.Lookup(id, e.SessionVisible(c))
	if err != nil {
		return toolkit.Result{}, err
	}
	if !queue.IsSweepSkill(ref.Skill) {
		return toolkit.Result{}, toolkit.InvalidArg("queue_id")
	}
	if !ref.Started || ref.Cwd == "" {
		return toolkit.MarshalResult(sweepstatus.Status{OK: true})
	}
	return toolkit.MarshalResult(sweepstatus.Read(ctx, ref.Cwd))
}
