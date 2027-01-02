package app

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ousiassllc/swarm-console/internal/auth"
)

// TokenAdd は新しいトークンを発行する（`token add`）。平文は stdout へ 1 度だけ（保存しない）。案内は stderr へ。
// sessions があれば、そのセッションだけを許可する（config.toml の sessions に含まれるものに限る）。無ければ全セッション。
// notifyID があれば、その通知先（マスターにあるものに限る）も付けて発行する。scope の検査は呼び出し側（使い方の誤りとして扱うため）。
func TokenAdd(configPath, name string, scope auth.Scope, sessions []string, notifyID string, stdout, stderr io.Writer) error {
	path, err := TokensPath(configPath)
	if err != nil {
		return err
	}
	if len(sessions) > 0 {
		if err := CheckTokenSessions(configPath, sessions); err != nil {
			return err
		}
	}
	if notifyID != "" {
		if err := checkTokenNotify(configPath, notifyID); err != nil {
			return err
		}
	}
	plain, err := auth.AddWithNotify(path, name, scope, time.Now(), notifyID, sessions...)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout, plain); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "トークン %q（%s）を発行しました。平文は今回しか表示されません。\n", name, scope)
	return nil
}

// TokenSetNotify は発行済みトークンの通知先を書き換える（`token set-notify`。notifyID が空なら解除。再起動なしで次のリクエストから効く）。
func TokenSetNotify(configPath, name, notifyID string, stderr io.Writer) error {
	path, err := TokensPath(configPath)
	if err != nil {
		return err
	}
	if notifyID != "" {
		if err := checkTokenNotify(configPath, notifyID); err != nil {
			return err
		}
	}
	if err := auth.SetNotify(path, name, notifyID); err != nil {
		return err
	}
	if notifyID == "" {
		_, _ = fmt.Fprintf(stderr, "トークン %q の通知先を解除しました。\n", name)
	} else {
		_, _ = fmt.Fprintf(stderr, "トークン %q の通知先を %q にしました。\n", name, notifyID)
	}
	return nil
}

// ParseSessions は --sessions（カンマ区切り）を分ける（前後の空白は除く）。空の要素は使い方の誤り。
// 呼び出し側が使い方の誤りとして包む（token add は usageError、pair は flag の解析エラーとして ErrUsage）。
func ParseSessions(s string) ([]string, error) {
	parts := strings.Split(s, ",")
	for i, p := range parts {
		if parts[i] = strings.TrimSpace(p); parts[i] == "" {
			return nil, errors.New("カンマ区切りのセッション名にしてください（例: 0,1）")
		}
	}
	return parts, nil
}

// TokenRevoke はトークンを失効させる（`token revoke`。再起動なしで次のリクエストから効く。NFR-SEC-6）。
func TokenRevoke(configPath, name string, stderr io.Writer) error {
	path, err := TokensPath(configPath)
	if err != nil {
		return err
	}
	if err := auth.Revoke(path, name, time.Now()); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "トークン %q を失効しました。\n", name)
	return nil
}

// TokenList はトークンを 1 件 1 行で stdout に出す（`token list`。名前・scope・許可セッション・発行日時・状態・通知先）。
// ハッシュ・平文は出さない。許可セッションが無いもの（config.toml の sessions すべて）は all、通知先が未設定のものは -。トークンが無ければ stderr に知らせる。
func TokenList(configPath string, stdout, stderr io.Writer) error {
	path, err := TokensPath(configPath)
	if err != nil {
		return err
	}
	infos, err := auth.List(path)
	if err != nil {
		return err
	}
	if len(infos) == 0 {
		_, _ = fmt.Fprintln(stderr, "トークンはありません。")
		return nil
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, in := range infos {
		sessions, status := "all", "active"
		if in.Sessions != nil {
			sessions = strings.Join(in.Sessions, ",")
		}
		if in.RevokedAt != "" {
			status = "revoked " + in.RevokedAt
		}
		notify := cmp.Or(in.NotifyID, "-")
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", in.Name, in.Scope, sessions, in.CreatedAt, status, notify)
	}
	return tw.Flush()
}
