package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// writeConfig は dir/config.toml に body を書いて load する（home は dir/home）。
func writeConfig(t *testing.T, body string) (*Config, string, error) {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "conf", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := load(path, home)
	return cfg, dir, err
}

const minimal = `listen_addr = "100.64.1.2:48120"` + "\n"

func TestLoadDefaults(t *testing.T) {
	cfg, dir, err := writeConfig(t, minimal)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	conf := filepath.Join(dir, "conf")
	want := &Config{
		ListenAddr:       "100.64.1.2:48120",
		Sessions:         []string{"0"},
		DefaultSession:   "0",
		DefaultLang:      "ja",
		PollInterval:     5 * time.Second,
		SnapshotTTL:      2 * time.Second,
		StalledAfter:     15 * time.Minute,
		LayoutWarningTTL: 10 * time.Minute,
		AcceptTimeout:    10 * time.Second,
		StartTimeout:     30 * time.Second,
		LockTimeout:      60 * time.Second,
		TitlePrefix:      "agent: ",
		DeniedPaths:      []string{filepath.Join(home, "dotfiles")},
		DiskMounts:       []string{"/", "/mnt/nvme"},
		FileGetRoots:     []string{}, // file_get は追加の根なし・20 MiB が既定
		FileGetMaxBytes:  20 << 20,
		PluginRoots:      []string{filepath.Join(home, ".nefos-base", "skills")},
		ReportDir:        "/tmp/swarm-console/reports",
		ConfigDir:        conf,
		TokensPath:       filepath.Join(conf, "tokens.toml"),
		TemplatesDir:     filepath.Join(conf, "templates"),
		ProfilesPath:     filepath.Join(conf, "profiles.toml"),
		NotesPath:        filepath.Join(home, ".local", "share", "swarm-console", "notes.json"),
		WebhookStatePath: filepath.Join(home, ".local", "share", "swarm-console", "webhook-state.json"),
		QueuePath:        filepath.Join(home, ".local", "share", "swarm-console", "queue.json"),

		Ops:         Ops{HoldLimit: 5 * time.Minute},
		UpdateCheck: true, UpdateCheckInterval: 6 * time.Hour, UpdateAuto: true, // FR-UPD-10・19 の既定
		UsageCheck: true, UsageInterval: 5 * time.Minute, // NFR-OPS-12 の既定
		// FR-STATE-1〜7 の既定。url が空なのでオフ（既定の回数・間隔・タイムアウトだけ入る）。
		Webhook: Webhook{MaxAttempts: 5, RetryInterval: 30 * time.Second, Timeout: 10 * time.Second},
	}
	// allowed_roots・file_roots はシンボリックリンク解決後（この機の /mnt/nvme の実体）になりうるので別に確かめる。
	if want.AllowedRoots = cfg.AllowedRoots; len(cfg.AllowedRoots) != 2 {
		t.Fatalf("allowed_roots = %v", cfg.AllowedRoots)
	}
	if want.FileRoots = cfg.FileRoots; len(cfg.FileRoots) != 3 || cfg.FileRoots[0] != resolvePath("/tmp") || !reflect.DeepEqual(cfg.FileRoots[1:], cfg.AllowedRoots) {
		t.Fatalf("file_roots = %v（/tmp ＋ allowed_roots のはず）", cfg.FileRoots)
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got  %+v\nwant %+v", cfg, want)
	}
}

func TestLoadFull(t *testing.T) {
	root := t.TempDir()
	body := `
listen_addr = "[fd7a:115c:a1e0::1]:48120"
tmux_socket = "sc-test"
sessions = ["work", "0"]
default_session = "work"
default_lang = "en"
poll_interval = "1s"
snapshot_ttl = "100ms"
stalled_after = "1h"
layout_warning_ttl = "1m"
accept_timeout = "5s"
start_timeout = "1m"
lock_timeout = "2m"
title_prefix = ""
allowed_roots = ["` + root + `/", "~/work"]
denied_paths = ["` + root + `/co//../co", "~/dotfiles"]
file_roots = ["/tmp/x/../"]
disk_mounts = ["/var/"]
report_dir = "/tmp/swarm-console/custom/../reports"

[pane_names]
"work:0.1" = "main"
"0:1.0" = "Docs_2"

[agents.claude]
command = "claude --x"
process_match = ['(^|/)claude$', "node.*claude"]
ask_re = '^\s*❯ \d+\.'
auth_file = "~/.claude/cred.json"

[agents.omp]
exit_command = "/exit"
`
	cfg, dir, err := writeConfig(t, body)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	checks := []struct {
		name      string
		got, want any
	}{
		{"ListenAddr", cfg.ListenAddr, "[fd7a:115c:a1e0::1]:48120"},
		{"TmuxSocket", cfg.TmuxSocket, "sc-test"},
		{"Sessions", cfg.Sessions, []string{"work", "0"}},
		{"DefaultSession", cfg.DefaultSession, "work"},
		{"DefaultLang", cfg.DefaultLang, "en"},
		{"PollInterval", cfg.PollInterval, time.Second},
		{"SnapshotTTL", cfg.SnapshotTTL, 100 * time.Millisecond},
		{"StalledAfter", cfg.StalledAfter, time.Hour},
		{"TitlePrefix", cfg.TitlePrefix, ""},
		{"AllowedRoots", cfg.AllowedRoots, []string{resolvePath(root), filepath.Join(home, "work")}},
		{"DeniedPaths", cfg.DeniedPaths, []string{resolvePath(root) + "/co", filepath.Join(home, "dotfiles")}},
		{"FileRoots", cfg.FileRoots, []string{"/tmp"}},
		{"DiskMounts", cfg.DiskMounts, []string{"/var"}},
		{"ReportDir", cfg.ReportDir, "/tmp/swarm-console/reports"},
		{"PaneNames", cfg.PaneNames, map[string]string{"work:0.1": "main", "0:1.0": "Docs_2"}},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %#v, want %#v", c.name, c.got, c.want)
		}
	}
	cl := cfg.Agents["claude"]
	if cl.Command == nil || *cl.Command != "claude --x" || len(cl.ProcessMatch) != 2 || cl.AskRE == nil ||
		cl.AuthFile == nil || *cl.AuthFile != filepath.Join(home, ".claude", "cred.json") || cl.WorkingRE != nil {
		t.Errorf("agents.claude = %+v", cl)
	}
	if o := cfg.Agents["omp"]; o.ExitCommand == nil || *o.ExitCommand != "/exit" {
		t.Errorf("agents.omp = %+v", o)
	}
}

func TestLoadSymlinkResolvedOnlyWhenExists(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	body := minimal + `allowed_roots = ["` + root + `/link", "` + root + `/missing/../absent"]` + "\n"
	cfg, _, err := writeConfig(t, body)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowedRoots[0] != resolvePath(target) {
		t.Errorf("リンクは解決される: %v", cfg.AllowedRoots)
	}
	if cfg.AllowedRoots[1] != filepath.Join(root, "absent") {
		t.Errorf("存在しないパスは Clean だけ: %v", cfg.AllowedRoots)
	}
}

// report_dir は /tmp/swarm-console の下だけ（NFR-SEC-14）。既定と下のフォルダは通り、リンクで外へ出るものは拒否する。
func TestLoadReportDirUnderTmpRoot(t *testing.T) {
	for _, dir := range []string{"/tmp/swarm-console/reports", "/tmp/swarm-console/foo", "/tmp/swarm-console/a/b/c"} {
		cfg, _, err := writeConfig(t, minimal+"report_dir = \""+dir+"\"\n")
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if cfg.ReportDir != dir {
			t.Fatalf("ReportDir = %q, want %q", cfg.ReportDir, dir)
		}
	}

	// /tmp/swarm-console の下にある、外へのリンク（宛先が無い下位のパスも）は、解決した先で判定して拒否する。
	if err := os.MkdirAll(ReportRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	base, err := os.MkdirTemp(ReportRoot, "cfgtest-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	link := filepath.Join(base, "out")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{link, filepath.Join(link, "reports")} {
		_, _, err := writeConfig(t, minimal+"report_dir = \""+dir+"\"\n")
		if err == nil || !strings.Contains(err.Error(), "/tmp/swarm-console の下") {
			t.Fatalf("%s: err=%v", dir, err)
		}
	}
}

// denied_paths を書いたら既定（~/dotfiles）と入れ替わり、足されない（P-29）。
func TestDeniedPathsReplaceDefault(t *testing.T) {
	cfg, dir, err := writeConfig(t, minimal+"denied_paths = [\"/srv/checkout\", \"~/secret/../private\"]\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/srv/checkout", filepath.Join(dir, "home", "private")}
	if !reflect.DeepEqual(cfg.DeniedPaths, want) {
		t.Fatalf("denied_paths = %v, want %v", cfg.DeniedPaths, want)
	}
}
