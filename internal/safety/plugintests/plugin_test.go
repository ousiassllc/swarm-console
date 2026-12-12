// Package plugintests は safety.Policy.CheckPluginDir（dispatch_task の plugin_dir の検査。Issue #203）のテスト。
package plugintests_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/safety"
)

type fixture struct {
	root, plugins, outside string
	p                      *safety.Policy
}

func mkdir(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func write(t *testing.T, p, body string) {
	t.Helper()
	mkdir(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// plugin は dir に .claude-plugin/plugin.json（name）を作って dir を返す。
func plugin(t *testing.T, dir, name string) string {
	t.Helper()
	write(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"`+name+`"}`)
	return dir
}

// newFixture は root/{plugins,outside} を作り、plugins を plugin_dir_roots、plugins/denied を denied_paths にした Policy を返す。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{root: root, plugins: mkdir(t, filepath.Join(root, "plugins")), outside: mkdir(t, filepath.Join(root, "outside"))}
	f.p = safety.NewPolicy(&config.Config{
		PluginRoots: []string{f.plugins},
		DeniedPaths: []string{filepath.Join(f.plugins, "denied")},
	})
	return f
}

func invalidPluginDir(t *testing.T, err error) {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.InvalidArgs || ae.Details["field"] != "plugin_dir" {
		t.Fatalf("invalid_args(field=plugin_dir) のはず: %v", err)
	}
}

func TestCheckPluginDirAccepts(t *testing.T) {
	f := newFixture(t)
	dir := plugin(t, filepath.Join(f.plugins, "nefos-base"), "nefos-base")
	for name, in := range map[string]string{
		"そのまま":    dir,
		"末尾スラッシュ": dir + "/",
		". を含む":   f.plugins + "/./nefos-base",
		".. で戻る":  f.plugins + "/nefos-base/../nefos-base",
		"根の下のリンク → 根の下": func() string {
			l := filepath.Join(f.plugins, "link")
			if err := os.Symlink(dir, l); err != nil {
				t.Fatal(err)
			}
			return l
		}(),
	} {
		got, n, err := f.p.CheckPluginDir(in)
		if err != nil || got != dir || n != "nefos-base" {
			t.Errorf("%s: = %q, %q, %v; want %q, nefos-base", name, got, n, err, dir)
		}
	}
	// 根そのものでもよい（plugin.json があれば）。name の許す形（英数字で始まり . _ - を含む 64 字まで）。
	plugin(t, f.plugins, "Root.plugin_1-x")
	if got, n, err := f.p.CheckPluginDir(f.plugins); err != nil || got != f.plugins || n != "Root.plugin_1-x" {
		t.Errorf("根そのもの: = %q, %q, %v", got, n, err)
	}
	long := strings.Repeat("a", 64)
	if _, n, err := f.p.CheckPluginDir(plugin(t, filepath.Join(f.plugins, "long"), long)); err != nil || n != long {
		t.Errorf("64 字の name: %q, %v", n, err)
	}
}

// 根の外・denied_paths の下・リンクで根の外へ出るもの・存在しない・ディレクトリでない・相対・' や制御文字は、どれも invalid_args（理由は出し分けない）。
func TestCheckPluginDirRejectsPath(t *testing.T) {
	f := newFixture(t)
	good := plugin(t, filepath.Join(f.plugins, "good"), "good")
	outsidePlugin := plugin(t, filepath.Join(f.outside, "p"), "outside")
	denied := plugin(t, filepath.Join(f.plugins, "denied", "p"), "denied")
	escape := filepath.Join(f.plugins, "escape")
	if err := os.Symlink(outsidePlugin, escape); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(f.plugins, "afile")
	write(t, file, "x")
	sibling := plugin(t, f.plugins+"2/p", "sibling") // 根の兄弟（接頭辞だけ一致）
	quote := plugin(t, filepath.Join(f.plugins, "it's"), "quote")
	for name, in := range map[string]string{
		"根の外":             outsidePlugin,
		"根の兄弟":            sibling,
		"denied_paths の下": denied,
		"リンクで根の外へ":        escape,
		".. で根の外へ":        good + "/../../outside/p",
		"存在しない":           filepath.Join(f.plugins, "missing"),
		"ディレクトリでない":       file,
		"相対パス":            "plugins/good",
		"~":               "~/good",
		"空":               "",
		"' を含む":           quote,
		"改行":              good + "\n",
		"制御文字":            good + "\x01",
		"NUL":             good + "\x00",
		"/":               "/",
	} {
		if _, _, err := f.p.CheckPluginDir(in); err == nil {
			t.Errorf("%s: 通ってしまった", name)
		} else {
			invalidPluginDir(t, err)
		}
	}
	// 同じ Policy で、正しいものは通る（上の拒否が設定の問題ではない）。
	if _, _, err := f.p.CheckPluginDir(good); err != nil {
		t.Errorf("good: %v", err)
	}
}

func TestCheckPluginDirRejectsManifest(t *testing.T) {
	f := newFixture(t)
	sub := func(n string) string { return mkdir(t, filepath.Join(f.plugins, n)) }
	manifest := func(dir string) string { return filepath.Join(dir, ".claude-plugin", "plugin.json") }
	cases := map[string]func() string{
		"plugin.json が無い": func() string { return sub("none") },
		".claude-plugin だけある": func() string {
			d := sub("emptydir")
			mkdir(t, filepath.Join(d, ".claude-plugin"))
			return d
		},
		"plugin.json がシンボリックリンク": func() string {
			d := sub("linked")
			target := filepath.Join(f.outside, "real.json")
			write(t, target, `{"name":"linked"}`)
			mkdir(t, filepath.Dir(manifest(d)))
			if err := os.Symlink(target, manifest(d)); err != nil {
				t.Fatal(err)
			}
			return d
		},
		"plugin.json がディレクトリ": func() string {
			d := sub("isdir")
			mkdir(t, manifest(d))
			return d
		},
		"64 KiB 超": func() string {
			d := sub("big")
			write(t, manifest(d), `{"name":"big","pad":"`+strings.Repeat("x", 64<<10)+`"}`)
			return d
		},
		"JSON でない": func() string { d := sub("junk"); write(t, manifest(d), "{name"); return d },
		"name が無い": func() string { d := sub("noname"); write(t, manifest(d), `{}`); return d },
		"name が数値": func() string { d := sub("numname"); write(t, manifest(d), `{"name":1}`); return d },
		"name が空":  func() string { d := sub("emptyname"); write(t, manifest(d), `{"name":""}`); return d },
		"name が 65 字": func() string {
			d := sub("longname")
			write(t, manifest(d), `{"name":"`+strings.Repeat("a", 65)+`"}`)
			return d
		},
	}
	for _, bad := range []string{"-x", ".x", "a b", "a/b", "a:b", "a'b", "a\nb", "名前", "a;b", "$(id)", "/x"} {
		n := "bad-" + strings.NewReplacer("/", "_", "\n", "_").Replace(bad)
		cases["name = "+bad] = func() string {
			d := sub(n)
			b, _ := json.Marshal(bad)
			write(t, manifest(d), `{"name":`+string(b)+`}`)
			return d
		}
	}
	for name, mk := range cases {
		if _, _, err := f.p.CheckPluginDir(mk()); err == nil {
			t.Errorf("%s: 通ってしまった", name)
		} else {
			invalidPluginDir(t, err)
		}
	}
}

// 64 KiB ちょうどは読める（境界）。
func TestCheckPluginDirManifestAtLimit(t *testing.T) {
	f := newFixture(t)
	head, tail := `{"name":"edge","pad":"`, `"}`
	body := head + strings.Repeat("x", 64<<10-len(head)-len(tail)) + tail
	if len(body) != 64<<10 {
		t.Fatalf("len = %d", len(body))
	}
	d := filepath.Join(f.plugins, "edge")
	write(t, filepath.Join(d, ".claude-plugin", "plugin.json"), body)
	if _, n, err := f.p.CheckPluginDir(d); err != nil || n != "edge" {
		t.Errorf("64 KiB ちょうど: %q, %v", n, err)
	}
}

// plugin_dir_roots が空の Policy は何も通さない。
func TestCheckPluginDirWithoutRoots(t *testing.T) {
	f := newFixture(t)
	d := plugin(t, filepath.Join(f.plugins, "p"), "p")
	_, _, err := safety.NewPolicy(&config.Config{}).CheckPluginDir(d)
	invalidPluginDir(t, err)
}
