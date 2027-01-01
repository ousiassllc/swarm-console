// Package cli は swarm-console の token・setup サブコマンドと、サブコマンドに共通の引数の読み方。
// notifycli・pair と同じく、サブコマンドの実装を cmd から分けて持つ。
package cli

import (
	"errors"
	"flag"
	"fmt"

	"github.com/ousiassllc/swarm-console/internal/app"
)

// ErrSilent は理由を表示済みで、終了コード 1 で終わる印。
var ErrSilent = errors.New("終了")

// ErrUsage は引数の誤り（使い方を添えて終了コード 2）。
var ErrUsage = errors.New("引数が正しくありません")

// UsageError は理由を添えた ErrUsage。
func UsageError(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrUsage, fmt.Sprintf(format, a...))
}

// ParseFlags は fs の flag と位置引数を、順序によらず読む（`token add NAME --scope ops` も `--scope ops NAME` も可）。
func ParseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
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

// DefaultConfig は --config の flag を登録し、値のポインタを返す。既定は ~/.config/swarm-console/config.toml。
func DefaultConfig(fs *flag.FlagSet) (*string, error) {
	def, err := app.DefaultConfigPath()
	if err != nil {
		return nil, err
	}
	return fs.String("config", def, "config.toml のパス"), nil
}
