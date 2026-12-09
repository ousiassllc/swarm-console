package ops

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// notifyJSON は通知先 1 件。URL は出さない（トークンが入る受け手もある）。origin は scheme://host[:port] だけ。
type notifyJSON struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Origin    string `json:"origin"`
	CreatedAt string `json:"created_at"`
}

func notifyOf(d destination.Destination) notifyJSON {
	return notifyJSON{ID: d.ID, Name: d.Name, Origin: d.Origin(), CreatedAt: d.CreatedAt.Format(time.RFC3339)}
}

// notifyErr はマスターの失敗を API のエラーにする。名前・URL の誤りと重複は invalid_args（details.field だけ）、無い ID は not_found。
func notifyErr(err error, field string) error {
	switch {
	case errors.Is(err, destination.ErrInvalidName):
		return toolkit.InvalidArg("name")
	case errors.Is(err, destination.ErrInvalidURL):
		return toolkit.InvalidArg("url")
	case errors.Is(err, destination.ErrDuplicateName):
		return apperr.New(apperr.InvalidArgs, "field", "name", "reason", "duplicate")
	case errors.Is(err, destination.ErrInvalidID):
		return toolkit.InvalidArg(field)
	case errors.Is(err, destination.ErrNotFound):
		return apperr.New(apperr.NotFound, "field", field)
	}
	return apperr.Wrap(apperr.Internal, err)
}

type notifyAddArgs struct {
	Name *string `json:"name"`
	URL  *string `json:"url"`
}

func (e *env) notifyAddTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "notify_add",
		Description: descNotifyAdd,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"name", "url"}, toolkit.Props{
			"name": toolkit.StrProp("通知先の名前（1〜64 字。前後の空白・制御文字なし。重複不可）"),
			"url":  toolkit.StrProp("送り先の URL（https。http はループバックのアドレスと localhost だけ。ユーザー名・パスワードは不可）"),
		}),
		Handler: e.notifyAdd,
	}
}

func (e *env) notifyAdd(ctx context.Context, _ auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a notifyAddArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	name, err := toolkit.RequireStr(a.Name, "name")
	if err != nil {
		return toolkit.Result{}, err
	}
	url, err := toolkit.RequireStr(a.URL, "url")
	if err != nil {
		return toolkit.Result{}, err
	}
	d, err := e.Destinations.Add(ctx, name, url)
	if err != nil {
		return toolkit.Result{}, notifyErr(err, "id")
	}
	return toolkit.MarshalResult(struct {
		OK bool `json:"ok"`
		notifyJSON
	}{true, notifyOf(d)})
}

func (e *env) notifyListTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "notify_list",
		Description: descNotifyList,
		Scope:       toolkit.ScopeOps,
		Schema:      toolkit.Object(nil, toolkit.Props{}),
		Handler:     e.notifyList,
	}
}

func (e *env) notifyList(ctx context.Context, _ auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	if err := toolkit.DecodeArgs(raw, &struct{}{}); err != nil {
		return toolkit.Result{}, err
	}
	list, err := e.Destinations.List(ctx)
	if err != nil {
		return toolkit.Result{}, notifyErr(err, "")
	}
	out := struct {
		Destinations []notifyJSON `json:"destinations"`
	}{Destinations: make([]notifyJSON, 0, len(list))}
	for _, d := range list {
		out.Destinations = append(out.Destinations, notifyOf(d))
	}
	return toolkit.MarshalResult(out)
}

type notifyRemoveArgs struct {
	ID *string `json:"id"`
}

func (e *env) notifyRemoveTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "notify_remove",
		Description: descNotifyRemove,
		Scope:       toolkit.ScopeOps,
		Schema:      toolkit.Object([]string{"id"}, toolkit.Props{"id": toolkit.StrProp("notify_add・notify_list の id（nd_ ＋ 16 桁の小文字 hex）")}),
		Handler:     e.notifyRemove,
	}
}

func (e *env) notifyRemove(ctx context.Context, _ auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a notifyRemoveArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	id, err := toolkit.RequireStr(a.ID, "id")
	if err != nil {
		return toolkit.Result{}, err
	}
	if err := e.Destinations.Remove(ctx, id); err != nil {
		return toolkit.Result{}, notifyErr(err, "id")
	}
	return toolkit.MarshalResult(struct {
		OK      bool   `json:"ok"`
		Removed bool   `json:"removed"`
		ID      string `json:"id"`
	}{true, true, id})
}

// checkNotify は dispatch_task の notify_id（通知先のマスターの ID）を確かめる。省略・null・空は ""（デフォルトの送り先）。
// 形が違えば invalid_args、マスターに無ければ not_found（どちらも details.field は notify_id）。
func (e *env) checkNotify(ctx context.Context, id *string) (string, error) {
	if id == nil || *id == "" {
		return "", nil
	}
	if _, err := e.Destinations.Get(ctx, *id); err != nil {
		return "", notifyErr(err, "notify_id")
	}
	return *id, nil
}

// setNotify は指示文を送ったペインのメモに、その依頼の通知先 ID を入れる（空なら消す）。ペインを使い回しても、前の依頼の通知先が次の依頼に残らない。
// 失敗しても送信は済んでいるのでエラーにしない（ログだけ）。
func (e *env) setNotify(ctx context.Context, paneID, id string) {
	if err := e.Notes.SetNotifyTo(ctx, paneID, id); err != nil {
		e.Logger.Warn("通知先をメモに書けませんでした", "pane", paneID, "code", toolkit.ErrorCode(err))
	}
}
