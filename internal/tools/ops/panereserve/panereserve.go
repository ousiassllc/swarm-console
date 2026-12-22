// Package panereserve はツール pane_reserve（Issue #234）。ペインを専用（利用者が手で使うペイン。dispatch_task の依頼を流さない）にする・外す。
package panereserve

import (
	"context"
	"encoding/json"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

const description = "ペインを専用（利用者が手で使うペイン）にする（reserved: true）か、専用を外す（false）。" +
	"専用のペインには、dispatch_task の依頼を流さない（shell でも idle でも、wait の有無・skill によらず。空きが専用のペインだけなら、wait: true は順番待ち、wait: false は no_free_pane）。" +
	"動いている依頼は止めず、次の依頼から入らない。専用のペインは自動クローズの対象にもしない。dispatch・send_text・pane_tail など、位置を指定する操作はこれまでどおり使える。" +
	"指定は実行中に効き、queue.json に保存するので再起動しても残る。外すと、待っていた依頼が流れる。応答は ok・pane・reserved。専用のペインは panes_status の reserved: true で分かる。位置が解けなければ pane_not_found。"

type args struct {
	Session  *string `json:"session"`
	Pane     *string `json:"pane"`
	Reserved *bool   `json:"reserved"`
}

type result struct {
	OK       bool   `json:"ok"`
	Pane     string `json:"pane"`
	Reserved bool   `json:"reserved"`
}

// Tool は pane_reserve。
func Tool(e *toolkit.Env) toolkit.Tool {
	return toolkit.Tool{
		Name:        "pane_reserve",
		Description: description,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"pane", "reserved"}, toolkit.Props{
			"pane":     toolkit.PaneProp(),
			"session":  toolkit.SessionProp(),
			"reserved": toolkit.BoolProp("true で専用にする（dispatch_task の依頼を流さない）。false で専用を外す"),
		}),
		Handler: func(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
			var a args
			if err := toolkit.DecodeArgs(raw, &a); err != nil {
				return toolkit.Result{}, err
			}
			if a.Reserved == nil {
				return toolkit.Result{}, toolkit.InvalidArg("reserved")
			}
			ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
			if err != nil {
				return toolkit.Result{}, err
			}
			snap, err := e.Registry.Current(ctx)
			if err != nil {
				return toolkit.Result{}, apperr.Wrap(apperr.Internal, err)
			}
			p, ok := snap.Find(ref.ID)
			if !ok {
				return toolkit.Result{}, apperr.New(apperr.PaneNotFound, "pane", ref.Pos)
			}
			if err := e.Queue.SetDedicated(p, *a.Reserved); err != nil {
				return toolkit.Result{}, apperr.As(err)
			}
			return toolkit.MarshalResult(result{OK: true, Pane: ref.Pos, Reserved: *a.Reserved})
		},
	}
}
