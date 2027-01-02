package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/destination"
)

// openDestinations は configPath の設定から決まる SQLite のマスターを開く（サーバーと同じファイル）。
// 設定を読めないときはエラー（どのサーバーのマスターか分からないまま書かない）。
func openDestinations(configPath string) (*destination.Store, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, err
	}
	return destination.Open(DBPath(cfg), nil)
}

// checkTokenNotify はトークンに付ける通知先の ID が、マスターにあるか確かめる（token add --notify-id・token set-notify）。
func checkTokenNotify(configPath, id string) error {
	s, err := openDestinations(configPath)
	if err != nil {
		return fmt.Errorf("通知先を確かめられません: %w", err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.Get(context.Background(), id); err != nil {
		if errors.Is(err, destination.ErrNotFound) {
			return fmt.Errorf("通知先 %q はありません", id)
		}
		return err
	}
	return nil
}

// NotifyAdd は完了通知の送り先を登録する（`notify add`）。ID を stdout へ、案内を stderr へ出す。URL・secret は出さない。
// secret は署名の鍵（空なら署名を付けない）。
func NotifyAdd(configPath, name, url, secret string, stdout, stderr io.Writer) error {
	s, err := openDestinations(configPath)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	d, err := s.Add(context.Background(), name, url, secret, "") // token の登録は MCP のツールだけ
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout, d.ID); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "通知先 %q（%s）を登録しました。dispatch_task の notify_id に上の ID を渡してください。\n", d.Name, d.Origin())
	return nil
}

// NotifySetSecret は送り先の署名の鍵を書き換える（`notify secret`。空なら消す）。サーバーを止めずに次の送信から効く。secret は出さない。
func NotifySetSecret(configPath, id, secret string, stderr io.Writer) error {
	s, err := openDestinations(configPath)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if _, err := s.Update(context.Background(), id, &secret, nil); err != nil {
		if errors.Is(err, destination.ErrNotFound) {
			return fmt.Errorf("通知先 %q はありません", id)
		}
		return err
	}
	if secret == "" {
		_, _ = fmt.Fprintf(stderr, "通知先 %q の secret を消しました（署名は付きません）。\n", id)
	} else {
		_, _ = fmt.Fprintf(stderr, "通知先 %q の secret を設定しました。\n", id)
	}
	return nil
}

// NotifyList は送り先を 1 件 1 行で stdout に出す（`notify list`。ID・名前・origin・署名の有無・登録日時。URL のパス・トークン・secret の値は出さない）。無ければ stderr に知らせる。
func NotifyList(configPath string, stdout, stderr io.Writer) error {
	s, err := openDestinations(configPath)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	list, err := s.List(context.Background())
	if err != nil {
		return err
	}
	if len(list) == 0 {
		_, _ = fmt.Fprintln(stderr, "通知先はありません。")
		return nil
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, d := range list {
		signed := "署名なし"
		if d.HasSecret() {
			signed = "署名あり"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Origin(), signed, d.CreatedAt.Format(time.RFC3339))
	}
	return tw.Flush()
}

// NotifyRemove は送り先を ID で消す（`notify remove`。サーバーを止めずに次の送信から効く）。
// 消した送り先を指す、まだ送っていない通知は、デフォルトの送り先へは回さず諦める。
func NotifyRemove(configPath, id string, stderr io.Writer) error {
	s, err := openDestinations(configPath)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.Remove(context.Background(), id); err != nil {
		if errors.Is(err, destination.ErrNotFound) {
			return fmt.Errorf("通知先 %q はありません", id)
		}
		return err
	}
	_, _ = fmt.Fprintf(stderr, "通知先 %q を消しました。\n", id)
	return nil
}
