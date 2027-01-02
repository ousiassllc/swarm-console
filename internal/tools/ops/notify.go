package ops

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// notifyJSON は通知先 1 件。URL は出さない（トークンが入る受け手もある）。origin は scheme://host[:port] だけ。
// secret（署名の鍵。Issue #197）と token（Authorization ヘッダーのトークン。Issue #262）は書き込み専用で、値は返さず、
// 設定済みかどうか（has_secret・has_token）だけ返す。
type notifyJSON struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Origin    string `json:"origin"`
	HasSecret bool   `json:"has_secret"`
	HasToken  bool   `json:"has_token"`
	CreatedAt string `json:"created_at"`
}

func notifyOf(d destination.Destination) notifyJSON {
	return notifyJSON{ID: d.ID, Name: d.Name, Origin: d.Origin(), HasSecret: d.HasSecret(), HasToken: d.HasToken(), CreatedAt: d.CreatedAt.Format(time.RFC3339)}
}

type notifyAddArgs struct {
	Name   *string `json:"name"`
	URL    *string `json:"url"`
	Secret *string `json:"secret"`
	Token  *string `json:"token"`
}

const (
	keyPropDesc   = "署名の鍵（改行・制御文字なし。[webhook] の secret と同じ。書き込み専用で、どの応答にも出ない）"
	tokenPropDesc = "Authorization: Bearer に付けるトークン（改行・制御文字なし。[webhook] の token と同じ。書き込み専用で、どの応答にも出ない）"
)

func (e *env) notifyAddTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "notify_add",
		Description: descNotifyAdd,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"name", "url"}, toolkit.Props{
			"name": toolkit.StrProp("通知先の名前（1〜64 字。前後の空白・制御文字なし。重複不可）"),
			"url":  toolkit.StrProp("送り先の URL（https。http はループバックのアドレスと localhost だけ。ユーザー名・パスワードは不可）"),
			// 省略・null・空は署名なし
			"secret": toolkit.StrProp(keyPropDesc + "。省略すると署名を付けない"),
			"token":  toolkit.StrProp(tokenPropDesc + "。省略すると Authorization を付けない"),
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
	d, err := e.Destinations.Add(ctx, name, url, deref(a.Secret), deref(a.Token))
	if err != nil {
		return toolkit.Result{}, toolkit.DestinationErr(err, "id")
	}
	return toolkit.MarshalResult(struct {
		OK bool `json:"ok"`
		notifyJSON
	}{true, notifyOf(d)})
}

type notifySetSecretArgs struct {
	ID     *string `json:"id"`
	Secret *string `json:"secret"`
	Token  *string `json:"token"`
}

func (e *env) notifySetSecretTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "notify_set_secret",
		Description: descNotifySetKey,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"id"}, toolkit.Props{ // secret・token はどちらか 1 つ以上
			"id":     toolkit.StrProp("notify_add・notify_list の id（nd_ ＋ 16 桁の小文字 hex）"),
			"secret": toolkit.StrProp(keyPropDesc + "。省略すると変えない。空文字で消す（署名を付けない送り先に戻る）"),
			"token":  toolkit.StrProp(tokenPropDesc + "。省略すると変えない。空文字で消す（Authorization を付けない送り先に戻る）"),
		}),
		Handler: e.notifySetSecret,
	}
}

func (e *env) notifySetSecret(ctx context.Context, _ auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a notifySetSecretArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	id, err := toolkit.RequireStr(a.ID, "id")
	if err != nil {
		return toolkit.Result{}, err
	}
	if a.Secret == nil && a.Token == nil {
		return toolkit.Result{}, toolkit.InvalidArg("secret")
	}
	d, err := e.Destinations.Update(ctx, id, a.Secret, a.Token)
	if err != nil {
		return toolkit.Result{}, toolkit.DestinationErr(err, "id")
	}
	return toolkit.MarshalResult(struct {
		OK        bool   `json:"ok"`
		ID        string `json:"id"`
		HasSecret bool   `json:"has_secret"`
		HasToken  bool   `json:"has_token"`
	}{true, id, d.HasSecret(), d.HasToken()})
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
		return toolkit.Result{}, toolkit.DestinationErr(err, "")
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
		return toolkit.Result{}, toolkit.DestinationErr(err, "id")
	}
	return toolkit.MarshalResult(struct {
		OK      bool   `json:"ok"`
		Removed bool   `json:"removed"`
		ID      string `json:"id"`
	}{true, true, id})
}

// taskNotify は dispatch_task の依頼の通知先の ID を受付時に決める。依頼の notify_id、それが省略・null・空ならトークンに決めた通知先
// （Issue #198）、どちらも無ければ ""（デフォルトの送り先）。
// 依頼の ID は、形が違えば invalid_args、マスターに無ければ not_found（どちらも details.field は notify_id）。
// トークンの通知先がマスターから消えていたら、依頼は断らずデフォルトの送り先にする。
func (e *env) taskNotify(ctx context.Context, c auth.Client, requested *string) (string, error) {
	id, fromToken := deref(requested), false
	if id == "" {
		id, fromToken = c.NotifyID, true
	}
	if id == "" {
		return "", nil
	}
	_, err := e.Destinations.Get(ctx, id)
	switch {
	case err == nil:
		return id, nil
	case fromToken && errors.Is(err, destination.ErrNotFound):
		e.Logger.Warn("トークンの通知先がマスターに無いので、デフォルトの送り先にします", "client", c.Name, "notify_id", id)
		return "", nil
	}
	return "", toolkit.DestinationErr(err, "notify_id")
}

// setNotify は指示文を送ったペインのメモに、その依頼の通知先 ID を入れる（空なら消す）。ペインを使い回しても、前の依頼の通知先が次の依頼に残らない。
// 失敗しても送信は済んでいるのでエラーにしない（ログだけ）。
func (e *env) setNotify(ctx context.Context, paneID, id string) {
	if err := e.Notes.SetNotifyTo(ctx, paneID, id); err != nil {
		e.Logger.Warn("通知先をメモに書けませんでした", "pane", paneID, "code", toolkit.ErrorCode(err))
	}
}
