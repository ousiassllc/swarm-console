// swarm-console（表示名は Nefos Hub）は tmux 上のエージェントを MCP（Streamable HTTP）で見て操作するサーバー。
//
//	swarm-console serve [--config <path>]
//	swarm-console setup [--config <path>]
//	swarm-console token add <名前> --scope ops|report [--config <path>]
//	swarm-console token revoke <名前> [--config <path>]
//	swarm-console token list [--config <path>]
//	swarm-console notify add <名前> --url <URL> [--secret-file <path>] [--config <path>]
//	swarm-console notify list [--config <path>]
//	swarm-console notify remove <ID> [--config <path>]
//	swarm-console notify secret <ID> --secret-file <path> | --clear [--config <path>]
//	swarm-console pair [--scope report|ops] [--sessions 0,1] [--name <表示名>] [--config <path>]
//	swarm-console version [--check]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/ousiassllc/swarm-console/internal/notifycli"
	"github.com/ousiassllc/swarm-console/internal/pair"
)

// version はリリースビルドで -ldflags "-X main.version=v1.0.0" により上書きする。
var version = "dev"

const usage = `Nefos Hub の使い方（コマンド名は swarm-console）:
  swarm-console serve [--config <path>]
  swarm-console setup [--config <path>]
  swarm-console token add <名前> --scope ops|report [--config <path>]
  swarm-console token revoke <名前> [--config <path>]
  swarm-console token list [--config <path>]
  swarm-console notify add <名前> --url <URL> [--secret-file <path>] [--config <path>]   （完了通知の送り先の登録。ID が標準出力に出る。--secret-file は署名の鍵を 1 行で書いたファイル）
  swarm-console notify list [--config <path>]
  swarm-console notify remove <ID> [--config <path>]
  swarm-console notify secret <ID> --secret-file <path> | --clear [--config <path>]   （署名の鍵の登録・更新・消去）
  swarm-console pair [--scope report|ops] [--sessions 0,1] [--name <表示名>] [--config <path>]   （swarm-viewer の接続文字列。token が標準出力に入る。pair --help 参照）
  swarm-console version [--check]
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run はサブコマンドを実行して終了コードを返す（テストから呼べるように main から分けてある）。
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "serve":
		err = runServe(ctx, args[1:], stderr)
	case "setup":
		err = runSetup(ctx, args[1:], stdout, stderr, os.Stdin, os.Stdout, os.Getenv("TERM"))
	case "token":
		err = runToken(args[1:], stdout, stderr)
	case "notify":
		err = notifycli.Run(args[1:], stdout, stderr)
	case "pair":
		err = pair.Run(args[1:], stdout, stderr)
	case "version":
		err = runVersion(ctx, args[1:], stdout, stderr)
	case "help", "-h", "--help":
		_, _ = io.WriteString(stdout, usage)
	default:
		_, _ = fmt.Fprintf(stderr, "未知のコマンド: %q\n%s", args[0], usage)
		return 2
	}
	var code exitCode
	switch {
	case err == nil:
		return 0
	case errors.As(err, &code):
		return int(code)
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errSilent):
		return 1
	case errors.Is(err, errUsage), errors.Is(err, pair.ErrUsage), errors.Is(err, notifycli.ErrUsage):
		_, _ = fmt.Fprintf(stderr, "%v\n%s", err, usage)
		return 2
	}
	_, _ = fmt.Fprintf(stderr, "エラー: %v\n", err)
	return 1
}

// errSilent は理由を表示済みで、終了コード 1 で終わる印。
var errSilent = errors.New("終了")

// errUsage は引数の誤り（使い方を添えて終了コード 2）。
var errUsage = errors.New("引数が正しくありません")

func usageError(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, a...))
}

// parseFlags は fs の flag と位置引数を、順序によらず読む（`token add NAME --scope ops` も `--scope ops NAME` も可）。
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
