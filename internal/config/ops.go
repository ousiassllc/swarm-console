package config

import (
	"fmt"
	"regexp"
	"slices"
	"time"
)

// ClientNamePattern はクライアント名（tokens.toml の name）の形。[ops] の manual_dispatch_clients も同じ形だけ受け付ける。
var ClientNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Ops は [ops]。ManualDispatchClients は dispatch（人が流す手動の投入）を呼べるクライアント名（tokens.toml の name）。
// nil はキーを書いていない（全員に許す。起動時に警告を 1 回出す）。空の配列はだれにも許さない（作業は dispatch_task だけで流す）。
type Ops struct {
	ManualDispatchClients []string
	HoldLimit             time.Duration // autoclose_hold_limit。webhook が置いた pane.idle_report を自動クローズが決めるまで待つ上限（既定 5 分。30 秒以上の期間）
}

// ManualDispatchAllowed は name のクライアントが dispatch を呼べるか。
func (o Ops) ManualDispatchAllowed(name string) bool {
	return o.ManualDispatchClients == nil || slices.Contains(o.ManualDispatchClients, name)
}

// rawOps は [ops] のキーそのまま。書いていない（nil）と空の配列を分けるため、ポインタで持つ。
type rawOps struct {
	ManualDispatchClients *[]string `toml:"manual_dispatch_clients"`
	AutoCloseHoldLimit    *string   `toml:"autoclose_hold_limit"`
}

// buildOps は [ops] を検証する。名前は tokens.toml の name と同じ形だけ（tokens.toml にあるかは見ない。後から足せるため）。autoclose_hold_limit の下限は 30 秒。
func buildOps(r rawOps) (Ops, error) {
	hold, err := parseDuration("ops.autoclose_hold_limit", r.AutoCloseHoldLimit, defaultHoldLimit, 30*time.Second, 0)
	if err != nil {
		return Ops{}, err
	}
	if r.ManualDispatchClients == nil {
		return Ops{HoldLimit: hold}, nil
	}
	names := make([]string, 0, len(*r.ManualDispatchClients))
	for _, n := range *r.ManualDispatchClients {
		if !ClientNamePattern.MatchString(n) {
			return Ops{}, fmt.Errorf("ops.manual_dispatch_clients の名前は tokens.toml の name と同じ形（%s）で書いてください（%q）", ClientNamePattern, n)
		}
		names = append(names, n)
	}
	return Ops{ManualDispatchClients: names, HoldLimit: hold}, nil
}
