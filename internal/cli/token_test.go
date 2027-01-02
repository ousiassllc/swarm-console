package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/app"
	"github.com/ousiassllc/swarm-console/internal/config/configtest"
)

// notifyIDOf は通知先を 1 件登録して ID を返す。
func notifyIDOf(t *testing.T, cfg, name string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if err := app.NotifyAdd(cfg, name, "https://bot.example.com/hooks/x", "", &out, &errb); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out.String())
}

// token add --notify-id・set-notify・--clear は tokens.toml に書き、token list の末尾の列に出る。
// マスターに無い ID は何も書かずに断る。
func TestTokenNotify(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir) // 本物のデータに触れない
	cfg := filepath.Join(dir, "config.toml")
	body := fmt.Sprintf("listen_addr = \"127.0.0.1:48120\"\nreport_dir = %q\nallowed_roots = [%q]\nfile_roots = [%q]\n",
		configtest.ReportDir(t), dir, dir)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a, b := notifyIDOf(t, cfg, "bot-a"), notifyIDOf(t, cfg, "bot-b")
	token := func(args ...string) (string, error) {
		var out, errb bytes.Buffer
		err := Token(append(args, "--config", cfg), &out, &errb)
		return out.String(), err
	}
	tokens := filepath.Join(dir, "tokens.toml")
	const missing = "nd_0000000000000000"
	if _, err := token("add", "bot", "--scope", "ops", "--notify-id", missing); err == nil {
		t.Fatal("無い通知先で発行できました")
	}
	if _, err := os.Stat(tokens); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("断ったのに tokens.toml ができています: %v", err)
	}
	if _, err := token("add", "bot", "--scope", "ops", "--notify-id", a); err != nil {
		t.Fatal(err)
	}
	listed := func(want string) {
		t.Helper()
		out, err := token("list")
		if err != nil || !regexp.MustCompile(`active\s+`+want+`\n$`).MatchString(out) {
			t.Fatalf("token list = %q (%v), want 末尾 %s", out, err, want)
		}
	}
	listed(a)
	if _, err := token("set-notify", "bot", b); err != nil {
		t.Fatal(err)
	}
	listed(b)
	before, _ := os.ReadFile(tokens) //nolint:gosec // テストの一時フォルダ
	if _, err := token("set-notify", "bot", missing); err == nil {
		t.Fatal("無い通知先を設定できました")
	}
	if after, _ := os.ReadFile(tokens); !bytes.Equal(before, after) { //nolint:gosec // テストの一時フォルダ
		t.Error("断ったのに書き換わりました")
	}
	if _, err := token("set-notify", "bot", "--clear"); err != nil {
		t.Fatal(err)
	}
	listed("-")
	for _, bad := range [][]string{
		{"set-notify", "bot"}, {"set-notify", "bot", a, "--clear"}, {"set-notify", "--clear"},
		{"set-notify", "bot", ""}, {"add", "x", "--scope", "ops", "--notify-id", ""},
	} {
		if _, err := token(bad...); !errors.Is(err, ErrUsage) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
