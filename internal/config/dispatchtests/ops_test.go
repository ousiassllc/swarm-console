package dispatchtests

import (
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/queue"
)

// Issue #180 追加の決定 B: [ops] manual_dispatch_clients で dispatch（手動の投入）を呼べるクライアントを限る。
// キーが無いと全員（nil）、空の配列はだれも呼べない。書いた名前だけが呼べる。
func TestOpsManualDispatchClients(t *testing.T) {
	for _, tc := range []struct {
		body    string
		isNil   bool
		allowed map[string]bool
	}{
		{"", true, map[string]bool{"kana": true, "boss": true}},
		{"[ops]\n", true, map[string]bool{"kana": true}},
		{"[ops]\nmanual_dispatch_clients = []\n", false, map[string]bool{"kana": false, "boss": false}},
		{"[ops]\nmanual_dispatch_clients = [\"boss\", \"owner-1\"]\n", false, map[string]bool{"boss": true, "owner-1": true, "kana": false, "": false}},
	} {
		cfg, err := parseAutoClose(tc.body)
		if err != nil {
			t.Fatalf("%q: %v", tc.body, err)
		}
		if (cfg.Ops.ManualDispatchClients == nil) != tc.isNil {
			t.Errorf("%q: ManualDispatchClients = %#v", tc.body, cfg.Ops.ManualDispatchClients)
		}
		for name, want := range tc.allowed {
			if got := cfg.Ops.ManualDispatchAllowed(name); got != want {
				t.Errorf("%q: %q が呼べる = %v, want %v", tc.body, name, got, want)
			}
		}
	}
}

// tokens.toml の name の形でない名前・未知のキーは起動を拒否する（黙って全員に許さない）。
func TestOpsRejectsBadValues(t *testing.T) {
	for _, body := range []string{
		"[ops]\nmanual_dispatch_clients = [\"Boss\"]\n",
		"[ops]\nmanual_dispatch_clients = [\"\"]\n",
		"[ops]\nmanual_dispatch_clients = [\"a b\"]\n",
		"[ops]\nmanual_dispatch_clients = \"boss\"\n",
		"[ops]\nunknown = 1\n",
	} {
		if _, err := parseAutoClose(body); err == nil || !strings.Contains(strings.ToLower(err.Error()), "ops") {
			t.Errorf("%q: err = %v", body, err)
		}
	}
}

// [ops] autoclose_hold_limit：書かなければ 5 分。書いた期間がそのまま入る（manual_dispatch_clients と同じ [ops] に並べて書ける）。
func TestOpsAutoCloseHoldLimit(t *testing.T) {
	for _, tc := range []struct {
		body string
		want time.Duration
	}{
		{"", 5 * time.Minute},
		{"[ops]\n", queue.DefaultHoldLimit}, // 既定は config と queue で同じ 5 分
		{"[ops]\nmanual_dispatch_clients = []\n", 5 * time.Minute},
		{"[ops]\nautoclose_hold_limit = \"90s\"\n", 90 * time.Second},
		{"[ops]\nautoclose_hold_limit = \"1h30m\"\nmanual_dispatch_clients = [\"boss\"]\n", 90 * time.Minute},
	} {
		cfg, err := parseAutoClose(tc.body)
		if err != nil {
			t.Fatalf("%q: %v", tc.body, err)
		}
		if cfg.Ops.HoldLimit != tc.want {
			t.Errorf("%q: HoldLimit = %s, want %s", tc.body, cfg.Ops.HoldLimit, tc.want)
		}
	}
}

// 0・負の値・書式の間違い・文字列でない値は起動を拒否し、エラーにキー名と値を入れる。
func TestOpsAutoCloseHoldLimitRejectsBadValues(t *testing.T) {
	for _, tc := range []struct{ body, value string }{
		{"[ops]\nautoclose_hold_limit = \"0s\"\n", "0s"},
		{"[ops]\nautoclose_hold_limit = \"0\"\n", "0"},
		{"[ops]\nautoclose_hold_limit = \"-5m\"\n", "-5m"},
		{"[ops]\nautoclose_hold_limit = \"5\"\n", "5"},
		{"[ops]\nautoclose_hold_limit = \"five minutes\"\n", "five minutes"},
		{"[ops]\nautoclose_hold_limit = \"\"\n", ""},
	} {
		_, err := parseAutoClose(tc.body)
		if err == nil || !strings.Contains(err.Error(), "ops.autoclose_hold_limit") || !strings.Contains(err.Error(), `"`+tc.value+`"`) {
			t.Errorf("%q: err = %v（キー名と値 %q を含むはず）", tc.body, err, tc.value)
		}
	}
	for _, body := range []string{"[ops]\nautoclose_hold_limit = 300\n", "[ops]\nautoclose_hold_limit = true\n"} {
		if _, err := parseAutoClose(body); err == nil {
			t.Errorf("%q: 文字列でない値を受け付けた", body)
		}
	}
}

// autoclose_hold_limit の下限は 30s：30s ちょうどは通り、29s は起動を拒否する（エラーにキー名・値・下限を入れる）。
func TestOpsAutoCloseHoldLimitLowerBound(t *testing.T) {
	cfg, err := parseAutoClose("[ops]\nautoclose_hold_limit = \"30s\"\n")
	if err != nil {
		t.Fatalf("30s は通るはず: %v", err)
	}
	if cfg.Ops.HoldLimit != 30*time.Second {
		t.Errorf("HoldLimit = %s, want 30s", cfg.Ops.HoldLimit)
	}
	for _, value := range []string{"29s", "29s999ms", "1s"} {
		_, err := parseAutoClose("[ops]\nautoclose_hold_limit = \"" + value + "\"\n")
		if err == nil {
			t.Errorf("%s: 下限より短い値を受け付けた", value)
			continue
		}
		for _, want := range []string{"ops.autoclose_hold_limit", `"` + value + `"`, "30s"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: err = %v（%q を含むはず）", value, err, want)
			}
		}
	}
}
