package main

import (
	"flag"
	"io"

	"github.com/ousiassllc/swarm-console/internal/app"
)

// runNotify は notify add / notify list / notify remove（完了通知の送り先のマスター。Issue #195）。
// マスターは config.toml から決まるデータのフォルダの SQLite で、動いているサーバーと同じファイルを開く。
func runNotify(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageError("notify add・notify list・notify remove のどれかが必要です")
	}
	fs := flag.NewFlagSet("notify "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath, err := defaultConfig(fs)
	if err != nil {
		return err
	}
	switch args[0] {
	case "add":
		url := fs.String("url", "", "送り先の URL（https。http はループバックと localhost だけ）")
		pos, err := parseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 || *url == "" {
			return usageError("notify add には名前を 1 つと --url を指定してください")
		}
		return app.NotifyAdd(*configPath, pos[0], *url, stdout, stderr)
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
	return usageError("notify の下は add・list・remove のどれかです: %q", args[0])
}
