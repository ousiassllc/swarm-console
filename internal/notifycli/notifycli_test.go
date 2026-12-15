package notifycli_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config/configtest"
	"github.com/ousiassllc/swarm-console/internal/notifycli"
)

const notifyHook = "https://bot.example.com/hooks/PATH-SECRET?token=QUERY-SECRET"

// notifyConfig は一時の HOME と config.toml を作る（本物のデータに触れない）。
func notifyConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config.toml")
	body := fmt.Sprintf("listen_addr = %q\ntmux_socket = %q\nreport_dir = %q\nallowed_roots = [%q]\nfile_roots = [%q]\n",
		"127.0.0.1:48199", fmt.Sprintf("sc-notifycli-test-%d", os.Getpid()), configtest.ReportDir(t), dir, dir)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// runCLI は notify のサブコマンドを動かす。終了コードは cmd と同じ（0 / 使い方の誤り 2 / それ以外 1）。
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	switch err := notifycli.Run(args[1:], &out, &errb); {
	case err == nil:
	case errors.Is(err, notifycli.ErrUsage):
		code = 2
	default:
		code = 1
		_, _ = fmt.Fprintf(&errb, "エラー: %v\n", err)
	}
	return code, out.String(), errb.String()
}

// 登録・一覧・削除が CLI でできる。URL のパス・クエリ（トークンが入りうる）は標準出力・標準エラーに出ない。
func TestNotifyCLIAddListRemove(t *testing.T) {
	cfg := notifyConfig(t)
	code, stdout, stderr := runCLI(t, "notify", "add", "bot-a", "--url", notifyHook, "--config", cfg)
	id := strings.TrimSpace(stdout)
	if code != 0 || !strings.HasPrefix(id, "nd_") || strings.Count(stdout, "\n") != 1 || strings.Contains(stderr, "SECRET") {
		t.Fatalf("notify add: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, stdout, stderr = runCLI(t, "notify", "list", "--config", cfg); code != 0 || !strings.Contains(stdout, id) || !strings.Contains(stdout, "bot-a") ||
		!strings.Contains(stdout, "https://bot.example.com") || strings.Contains(stdout+stderr, "SECRET") {
		t.Errorf("notify list: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, _, stderr = runCLI(t, "notify", "add", "bot-a", "--url", notifyHook, "--config", cfg); code != 1 || strings.Contains(stderr, "SECRET") {
		t.Errorf("重複: exit %d stderr=%q", code, stderr)
	}
	if code, _, stderr = runCLI(t, "notify", "add", "bad", "--url", "http://example.com/x?token=SECRET", "--config", cfg); code != 1 || strings.Contains(stderr, "SECRET") || strings.Contains(stderr, "example.com") {
		t.Errorf("http の URL: exit %d stderr=%q", code, stderr)
	}
	if code, _, stderr = runCLI(t, "notify", "remove", id, "--config", cfg); code != 0 {
		t.Errorf("notify remove: exit %d stderr=%q", code, stderr)
	}
	if code, stdout, stderr = runCLI(t, "notify", "list", "--config", cfg); code != 0 || stdout != "" || !strings.Contains(stderr, "ありません") {
		t.Errorf("削除後の notify list: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, _, _ = runCLI(t, "notify", "remove", id, "--config", cfg); code != 1 {
		t.Errorf("無い ID の remove: exit %d", code)
	}
	for _, args := range []string{"notify", "notify add", "notify add x", "notify add --url " + notifyHook, "notify list x", "notify remove", "notify frob"} {
		if code, stdout, _ := runCLI(t, append(strings.Fields(args), "--config", cfg)...); code != 2 || stdout != "" {
			t.Errorf("%s: exit %d stdout=%q, want 2", args, code, stdout)
		}
	}
}

// CLI の secret は、引数ではなくファイルで渡す（ps・シェルの履歴に残らない）。登録・更新・消去ができ、
// 標準出力・標準エラー・エラー文に値は出ない。一覧は署名の有無だけ。
func TestNotifyCLISecret(t *testing.T) {
	cfg := notifyConfig(t)
	keyFile := filepath.Join(filepath.Dir(cfg), "key")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(keyFile, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("KEY-CLI-A-61e0\n")
	code, stdout, stderr := runCLI(t, "notify", "add", "signed", "--url", notifyHook, "--secret-file", keyFile, "--config", cfg)
	id := strings.TrimSpace(stdout)
	if code != 0 || !strings.HasPrefix(id, "nd_") || strings.Contains(stdout+stderr, "KEY-CLI") {
		t.Fatalf("notify add --secret-file: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	_, plain, _ := runCLI(t, "notify", "add", "plain", "--url", notifyHook, "--config", cfg)
	plainID := strings.TrimSpace(plain)

	listOut := func() string {
		t.Helper()
		code, out, errOut := runCLI(t, "notify", "list", "--config", cfg)
		if code != 0 || strings.Contains(out+errOut, "KEY-CLI") {
			t.Fatalf("notify list: exit %d stdout=%q stderr=%q", code, out, errOut)
		}
		return out
	}
	if out := listOut(); strings.Count(out, "署名あり") != 1 || strings.Count(out, "署名なし") != 1 {
		t.Errorf("notify list = %q", out)
	}

	write("KEY-CLI-B-9c27\n")
	if code, o, e := runCLI(t, "notify", "secret", plainID, "--secret-file", keyFile, "--config", cfg); code != 0 || strings.Contains(o+e, "KEY-CLI") {
		t.Errorf("notify secret: exit %d stdout=%q stderr=%q", code, o, e)
	}
	if code, o, e := runCLI(t, "notify", "secret", id, "--clear", "--config", cfg); code != 0 || strings.Contains(o+e, "KEY-CLI") {
		t.Errorf("notify secret --clear: exit %d stdout=%q stderr=%q", code, o, e)
	}
	if out := listOut(); !strings.Contains(out, plainID) || strings.Count(out, "署名あり") != 1 || strings.Contains(strings.SplitN(out, "\n", 2)[0]+"", "署名あり") {
		t.Errorf("更新・消去のあとの notify list = %q", out)
	}

	// 誤り：値は引数に書かせない・両方/どちらも無い・空のファイル・制御文字・無い ID・読めないファイル。どれも値を出さない。
	write("KEY-CLI-C-0\x00bad\n")
	empty := filepath.Join(filepath.Dir(cfg), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"--secret の値渡し": {"notify", "secret", id, "--secret", "KEY-CLI-ARG"},
		"どちらも無い":        {"notify", "secret", id},
		"両方":            {"notify", "secret", id, "--secret-file", keyFile, "--clear"},
		"空のファイル":        {"notify", "secret", id, "--secret-file", empty},
		"制御文字":          {"notify", "secret", id, "--secret-file", keyFile},
		"無い ID":         {"notify", "secret", "nd_0000000000000000", "--secret-file", keyFile},
		"読めないファイル":      {"notify", "secret", id, "--secret-file", filepath.Join(filepath.Dir(cfg), "none")},
		"add の制御文字":     {"notify", "add", "x", "--url", notifyHook, "--secret-file", keyFile},
		"add の空のファイル":   {"notify", "add", "x", "--url", notifyHook, "--secret-file", empty},
	} {
		code, o, e := runCLI(t, append(args, "--config", cfg)...)
		if code == 0 || strings.Contains(o+e, "KEY-CLI") || strings.Contains(o+e, "SECRET") {
			t.Errorf("%s: exit %d stdout=%q stderr=%q", name, code, o, e)
		}
	}
}
