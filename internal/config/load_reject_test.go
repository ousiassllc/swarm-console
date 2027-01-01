package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRejects(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"未知キー（打ち間違い）", minimal + "pol_interval = \"5s\"\n", "未知のキー"},
		{"未知キー（agents 内）", minimal + "[agents.omp]\nworking = \"x\"\n", "未知のキー"},
		{"未知キー（ネスト）", minimal + "[extra]\na = 1\n", "未知のキー"},
		{"TOML が壊れている", "listen_addr = \n", "TOML"},
		{"listen_addr なし", "tmux_socket = \"x\"\n", "listen_addr は必須"},
		{"sessions 空", minimal + "sessions = []\n", "sessions は 1 つ以上"},
		{"sessions 重複", minimal + "sessions = [\"a\", \"a\"]\n", "重複"},
		{"sessions に ':'", minimal + "sessions = [\"a:b\"]\n", "使えない名前"},
		{"default_session が範囲外", minimal + "default_session = \"x\"\n", "default_session"},
		{"default_lang 不正", minimal + "default_lang = \"fr\"\n", "default_lang"},
		{"tmux_socket にスラッシュ", minimal + "tmux_socket = \"a/b\"\n", "tmux_socket"},
		{"tmux_socket が先頭 -", minimal + "tmux_socket = \"-x\"\n", "tmux_socket"},
		{"期間が文字列でない", minimal + "poll_interval = 5\n", "TOML"},
		{"期間の形式が不正", minimal + "poll_interval = \"five\"\n", "poll_interval"},
		{"poll_interval 下限", minimal + "poll_interval = \"999ms\"\n", "poll_interval は 1s 以上"},
		{"snapshot_ttl 下限", minimal + "snapshot_ttl = \"99ms\"\n", "snapshot_ttl は 100ms 以上"},
		{"stalled_after が 0", minimal + "stalled_after = \"0s\"\n", "stalled_after は 0 より大きい"},
		{"lock_timeout が負", minimal + "lock_timeout = \"-1s\"\n", "lock_timeout は 0 より大きい"},
		{"title_prefix に改行", minimal + "title_prefix = \"a\\nb\"\n", "title_prefix"},
		{"allowed_roots 相対", minimal + "allowed_roots = [\"work\"]\n", "絶対パス"},
		{"allowed_roots 空", minimal + "allowed_roots = []\n", "allowed_roots は 1 つ以上"},
		{"allowed_roots に空文字", minimal + "allowed_roots = [\"\"]\n", "空のパス"},
		{"denied_paths に ~user", minimal + "denied_paths = [\"~root/x\"]\n", "~/ の形"},
		{"file_roots に制御文字", minimal + "file_roots = [\"/tmp/a\\u0001\"]\n", "制御文字"},
		{"report_dir 相対", minimal + "report_dir = \"reports\"\n", "絶対パス"},
		{"report_dir が /tmp/swarm-console の外（/etc/x）", minimal + "report_dir = \"/etc/x\"\n", "/tmp/swarm-console の下"},
		{"report_dir が ~（ホームそのもの）", minimal + "report_dir = \"~\"\n", "/tmp/swarm-console の下"},
		{"report_dir が /", minimal + "report_dir = \"/\"\n", "/tmp/swarm-console の下"},
		{"report_dir が .. で外へ出る", minimal + "report_dir = \"/tmp/swarm-console/../x\"\n", "/tmp/swarm-console の下"},
		{"report_dir が /tmp/swarm-console そのもの", minimal + "report_dir = \"/tmp/swarm-console\"\n", "/tmp/swarm-console の下"},
		{"report_dir が接頭辞だけ同じ兄弟", minimal + "report_dir = \"/tmp/swarm-console-x/reports\"\n", "/tmp/swarm-console の下"},
		{"pane_names のキー形式", minimal + "[pane_names]\nfoo = \"x\"\n", "pane_names のキー"},
		{"pane_names のセッション外", minimal + "[pane_names]\n\"zz:0.1\" = \"x\"\n", "pane_names のキー"},
		{"agents.<name> 未対応", minimal + "[agents.gpt]\ncommand = \"x\"\n", "未対応"},
		{"agents 正規表現不正", minimal + "[agents.omp]\nworking_re = \"(\"\n", "agents.omp.working_re"},
		{"agents process_match 不正", minimal + "[agents.codex]\nprocess_match = [\"ok\", \"[\"]\n", "process_match[1]"},
		{"agents command 改行", minimal + "[agents.omp]\ncommand = \"omp\\nrm\"\n", "agents.omp.command"},
		{"agents command 空", minimal + "[agents.omp]\ncommand = \"\"\n", "空にできません"},
		{"agents auth_file 相対", minimal + "[agents.omp]\nauth_file = \"a.json\"\n", "絶対パス"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := writeConfig(t, tt.body)
			if err == nil {
				t.Fatalf("エラーのはず: %+v", cfg)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, %q を含むはず", err, tt.want)
			}
		})
	}
}

func TestLoadMissingFileAndUnknownKeyPosition(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.toml")); !os.IsNotExist(unwrapAll(err)) {
		t.Fatalf("存在しないファイル: %v", err)
	}
	_, _, err := writeConfig(t, minimal+"\nbad_key = 1\n")
	if err == nil || !strings.Contains(err.Error(), "bad_key（3 行目）") {
		t.Fatalf("キーと行番号が出るはず: %v", err)
	}
}

func unwrapAll(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
}
