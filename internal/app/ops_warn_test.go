package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config/configtest"
)

// Issue #180 追加の決定 B: [ops] manual_dispatch_clients が無い（全員に許す既定）ときだけ、起動時に警告を 1 回出す。
func TestNewWarnsWhenManualDispatchIsOpen(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	reports := configtest.ReportDir(t)
	for _, tc := range []struct {
		ops  string
		want int
	}{
		{"", 1},
		{"[ops]\nmanual_dispatch_clients = [\"boss\"]\n", 0},
		{"[ops]\nmanual_dispatch_clients = []\n", 0},
	} {
		cfgPath := filepath.Join(home, "config.toml")
		body := "listen_addr = \"127.0.0.1:0\"\nreport_dir = \"" + reports + "\"\nupdate_check = false\nusage_check = false\n" + tc.ops
		if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		var logs bytes.Buffer
		if _, err := New(cfgPath, "test", slog.New(slog.NewJSONHandler(&logs, nil))); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(logs.String(), "manual_dispatch_clients"); got != tc.want {
			t.Fatalf("%q: 警告 %d 回, want %d\n%s", tc.ops, got, tc.want, logs.String())
		}
	}
}
