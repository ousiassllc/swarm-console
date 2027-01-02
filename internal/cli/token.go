package cli

import (
	"flag"
	"io"

	"github.com/ousiassllc/swarm-console/internal/app"
	"github.com/ousiassllc/swarm-console/internal/auth"
)

// Token は token add / token set-notify / token revoke / token list。tokens.toml は --config と同じフォルダ。
func Token(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return UsageError("token add・token set-notify・token revoke・token list のどれかが必要です")
	}
	fs := flag.NewFlagSet("token "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath, err := DefaultConfig(fs)
	if err != nil {
		return err
	}
	switch args[0] {
	case "add":
		scope := fs.String("scope", "", "窓口の範囲（ops か report）")
		sessions := fs.String("sessions", "", "触れる tmux セッション（カンマ区切り。省略は config.toml の sessions すべて）")
		notifyID := fs.String("notify-id", "", "このトークンの依頼の完了通知の送り先（notify list の ID。省略は未設定）")
		pos, err := ParseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return UsageError("token add には名前を 1 つ指定してください")
		}
		var list []string
		if flagSet(fs, "sessions") {
			if list, err = app.ParseSessions(*sessions); err != nil {
				return UsageError("--sessions: %v", err)
			}
		}
		sc := auth.Scope(*scope)
		if sc != auth.ScopeOps && sc != auth.ScopeReport {
			return UsageError("--scope は ops か report にしてください")
		}
		if flagSet(fs, "notify-id") && *notifyID == "" {
			return UsageError("--notify-id には通知先の ID を指定してください")
		}
		return app.TokenAdd(*configPath, pos[0], sc, list, *notifyID, stdout, stderr)
	case "set-notify":
		clearID := fs.Bool("clear", false, "通知先を解除する")
		pos, err := ParseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		var id string
		switch {
		case *clearID && len(pos) == 1:
		case !*clearID && len(pos) == 2 && pos[1] != "":
			id = pos[1]
		default:
			return UsageError("token set-notify は <名前> <ID> か <名前> --clear で指定してください")
		}
		return app.TokenSetNotify(*configPath, pos[0], id, stderr)
	case "revoke":
		pos, err := ParseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return UsageError("token revoke には名前を 1 つ指定してください")
		}
		return app.TokenRevoke(*configPath, pos[0], stderr)
	case "list":
		pos, err := ParseFlags(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 0 {
			return UsageError("token list に位置引数はありません: %q", pos[0])
		}
		return app.TokenList(*configPath, stdout, stderr)
	}
	return UsageError("token の下は add・set-notify・revoke・list のどれかです: %q", args[0])
}

// flagSet は fs で名前 name のフラグが明示されたか。
func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}
