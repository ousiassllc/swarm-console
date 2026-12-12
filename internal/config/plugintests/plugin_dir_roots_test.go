// Package plugintests は config.toml の plugin_dir_roots（dispatch_task の plugin_dir を置いてよいフォルダ。Issue #203）のテスト。
package plugintests_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
)

// parse は HOME を一時のフォルダにして config.toml の本文を読む（実際の HOME には触れない）。home は解決済みのパス。
func parse(t *testing.T, body string) (cfg *config.Config, home string, err error) {
	t.Helper()
	home, err = filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	cfg, err = config.ParseBytes([]byte(`listen_addr = "100.64.1.2:48120"`+"\n"+body), filepath.Join(home, "conf", "config.toml"))
	return cfg, home, err
}

// 書かなければ ~/.nefos-base/skills（~ はホームに展開）が既定。
func TestPluginRootsDefault(t *testing.T) {
	cfg, home, err := parse(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(home, ".nefos-base", "skills")}; !reflect.DeepEqual(cfg.PluginRoots, want) {
		t.Fatalf("PluginRoots = %v, want %v", cfg.PluginRoots, want)
	}
}

// 書いたら既定と入れ替わり（足されない）、~ を展開・存在するものはシンボリックリンクを解決・重複を除く。
func TestPluginRootsWritten(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "real")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	body := `listen_addr = "100.64.1.2:48120"` + "\n" + `plugin_dir_roots = ["~/plugins/", "~/real", "` + link + `", "/opt/x/../x"]` + "\n"
	cfg, err := config.ParseBytes([]byte(body), filepath.Join(home, "conf", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(home, "plugins"), target, "/opt/x"}
	if !reflect.DeepEqual(cfg.PluginRoots, want) {
		t.Fatalf("PluginRoots = %v, want %v", cfg.PluginRoots, want)
	}
	// 空の配列は「どこも許さない」（既定に戻らない）。
	cfg, _, err = parse(t, "plugin_dir_roots = []\n")
	if err != nil || len(cfg.PluginRoots) != 0 {
		t.Fatalf("[] = %v, %v", cfg.PluginRoots, err)
	}
}

// 相対パス・空・~user・制御文字・型違いは、起動を拒否する（キー名が出る）。
func TestPluginRootsRejected(t *testing.T) {
	for name, line := range map[string]string{
		"相対":         `plugin_dir_roots = ["skills"]`,
		"./ から":      `plugin_dir_roots = ["./skills"]`,
		"空文字":        `plugin_dir_roots = [""]`,
		"~user":      `plugin_dir_roots = ["~root/skills"]`,
		"一部だけ相対":     `plugin_dir_roots = ["~/ok", "bad"]`,
		"制御文字":       `plugin_dir_roots = ["/a\tb"]`,
		"文字列（配列でない）": `plugin_dir_roots = "~/skills"`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _, err := parse(t, line+"\n")
			if err == nil {
				t.Fatalf("通ってしまった: %v", cfg.PluginRoots)
			}
			if !strings.Contains(err.Error(), "plugin_dir_roots") && name != "文字列（配列でない）" {
				t.Errorf("キー名が出ていません: %v", err)
			}
		})
	}
}
