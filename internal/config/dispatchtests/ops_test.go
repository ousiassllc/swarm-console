package dispatchtests

import (
	"strings"
	"testing"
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
