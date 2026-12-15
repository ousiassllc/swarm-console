// Package notifycli は swarm-console notify（完了通知の送り先のマスター。Issue #195・#197）のサブコマンド。
// pair と同じく、サブコマンドの実装を cmd から分けて持つ。
package notifycli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/app"
)

// ErrUsage は引数の誤り（呼び出し側が使い方を添えて終了コード 2 にする）。
var ErrUsage = errors.New("引数が正しくありません")

func usageError(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrUsage, fmt.Sprintf(format, a...))
}

// parseFlags は fs の flag と位置引数を、順序によらず読む（`notify remove ID --config X` も `--config X notify remove ID` も可）。
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// Run は notify add / notify list / notify remove / notify secret（完了通知の送り先のマスター。Issue #195）。
// マスターは config.toml から決まるデータのフォルダの SQLite で、動いているサーバーと同じファイルを開く。
func Run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageError("notify add・notify list・notify remove・notify secret のどれかが必要です")
	}
	fs := flag.NewFlagSet("notify "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	def, err := app.DefaultConfigPath()
	if err != nil {
		return err
	}
	configPath := fs.String("config", def, "config.toml のパス")
	switch args[0] {
	case "add":
		url := fs.String("url", "", "送り先の URL（https。http はループバックと localhost だけ）")
		secretFile := fs.String("secret-file", "", "署名の鍵を 1 行で書いたファイル（省略すると署名を付けない。値は引数に書かない）")
		pos, err := parseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 || *url == "" {
			return usageError("notify add には名前を 1 つと --url を指定してください")
		}
		secret, err := readSecretFile(*secretFile)
		if err != nil {
			return err
		}
		return app.NotifyAdd(*configPath, pos[0], *url, secret, stdout, stderr)
	case "secret":
		secretFile := fs.String("secret-file", "", "署名の鍵を 1 行で書いたファイル")
		clearSecret := fs.Bool("clear", false, "署名の鍵を消す（署名を付けない送り先に戻す）")
		pos, err := parseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 || (*secretFile == "") == !*clearSecret {
			return usageError("notify secret には通知先 ID を 1 つと、--secret-file か --clear のどちらか一方を指定してください")
		}
		secret, err := readSecretFile(*secretFile)
		if err != nil {
			return err
		}
		return app.NotifySetSecret(*configPath, pos[0], secret, stderr)
	case "list":
		pos, err := parseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 0 {
			return usageError("notify list に位置引数はありません: %q", pos[0])
		}
		return app.NotifyList(*configPath, stdout, stderr)
	case "remove":
		pos, err := parseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return usageError("notify remove には通知先 ID を 1 つ指定してください")
		}
		return app.NotifyRemove(*configPath, pos[0], stderr)
	}
	return usageError("notify の下は add・list・remove・secret のどれかです: %q", args[0])
}

// readSecretFile は署名の鍵を書いたファイルを読む。値は引数（ps・シェルの履歴に残る）には書かせない。空のパスは ""（鍵なし）。
// 末尾の改行は落とす。エラー文にはパスだけを入れ、中身は入れない。
func readSecretFile(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path) //nolint:gosec // 利用者が渡したパス
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return "", fmt.Errorf("--secret-file %q を読めません: %w", path, err)
	}
	secret := strings.TrimRight(string(b), "\r\n")
	if secret == "" {
		return "", usageError("--secret-file %q が空です（消すときは notify secret の --clear を使ってください）", path)
	}
	return secret, nil
}
