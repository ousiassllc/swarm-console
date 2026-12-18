package safety

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	// 値はすべてダミー（実在のトークンではない）。
	cases := map[string]struct{ in, want string }{
		"文中の 1 つ":      {"使うのは ghp_" + a(30) + " です", "使うのは " + Redacted + " です"},
		"行頭":           {"sk-" + a(20), Redacted},
		"前の記号を残す":      {`Authorization: Bearer eyJ` + a(30) + `"`, `Authorization: Bearer ` + Redacted + `"`},
		"引用符の中":        {`"sk-` + a(20) + `"`, `"` + Redacted + `"`},
		"続けて 2 つ":      {"ghp_" + a(25) + "," + "AKIA" + strings.Repeat("A", 16), Redacted + "," + Redacted},
		"複数行の途中":       {"a\nAKIA" + strings.Repeat("A", 16) + "\nb", "a\n" + Redacted + "\nb"},
		"PEM は終わりの行まで": {"x\n-----BEGIN RSA PRIVATE KEY-----\nMIIB\nzzz\n-----END RSA PRIVATE KEY-----\ny", "x\n" + Redacted + "\ny"},
		"PEM は終わりが無ければ末尾まで": {"x\n-----BEGIN PRIVATE KEY-----\nMIIB\nzzz", "x\n" + Redacted},
		"PEM の終わりの直後に続く秘密":  {"-----BEGIN PRIVATE KEY-----\nzz\n-----END PRIVATE KEY-----sk-" + a(20), Redacted + Redacted},
		"秘密でない": {"task-run-integration-tests PR #982 " + a(10), "task-run-integration-tests PR #982 " + a(10)},
	}
	for name, c := range cases {
		got, changed := RedactSecrets(c.in)
		if got != c.want || changed != (c.in != c.want) {
			t.Errorf("%s: RedactSecrets(%q) = %q, %v; want %q", name, c.in, got, changed, c.want)
		}
		// 置き換えたあとの文字列に秘密は残らない。
		if DetectSecret(got) {
			t.Errorf("%s: 置き換え後にも秘密が残る: %q", name, got)
		}
	}
}
