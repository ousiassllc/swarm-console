package dispatchtests

import (
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
)

func parseAutoClose(body string) (*config.Config, error) {
	return config.ParseBytes([]byte(`listen_addr = "100.64.1.2:48120"`+"\n"+`sessions = ["0", "1"]`+"\n"+body), "config.toml")
}

// Issue #180 仕様 6: [autoclose] で、自動クローズの対象から外すセッション・ペインを設定で決める（ペイン名はコードに書かない）。
// 書かなければ何も外さない。位置は大文字小文字を区別しない。
func TestAutoCloseExclusions(t *testing.T) {
	cfg, err := parseAutoClose("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoClose.Excluded("0", "B3") || cfg.AutoClose.Excluded("1", "T1") {
		t.Fatal("既定で外れている")
	}
	cfg, err = parseAutoClose("[autoclose]\nexclude_sessions = [\"1\"]\nexclude_panes = [\"0:B3\"]\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		session, pos string
		want         bool
	}{
		{"1", "T1", true}, {"1", "B3", true}, {"0", "B3", true}, {"0", "b3", true},
		{"0", "T1", false}, {"0", "B2", false},
	} {
		if got := cfg.AutoClose.Excluded(tc.session, tc.pos); got != tc.want {
			t.Errorf("Excluded(%q, %q) = %v, want %v", tc.session, tc.pos, got, tc.want)
		}
	}
}

// sessions に無いセッション・形の違うペインの書き方は、起動を拒否する（黙って外し損ねない）。
func TestAutoCloseExclusionsRejectsBadValues(t *testing.T) {
	for _, body := range []string{
		"[autoclose]\nexclude_sessions = [\"9\"]\n",
		"[autoclose]\nexclude_panes = [\"9:B3\"]\n",
		"[autoclose]\nexclude_panes = [\"B3\"]\n",
		"[autoclose]\nexclude_panes = [\"0:\"]\n",
		"[autoclose]\nexclude_panes = [\":B3\"]\n",
		"[autoclose]\nexclude_panes = [\"0:B 3\"]\n",
		"[autoclose]\nunknown = 1\n",
	} {
		if _, err := parseAutoClose(body); err == nil || !strings.Contains(err.Error(), "autoclose") {
			t.Errorf("%q: err = %v", body, err)
		}
	}
}
