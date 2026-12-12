package startoptstest

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// claude の起動行は、model・effort のあと（末尾）に ` --plugin-dir '<フォルダ>'` が付く（Issue #203）。
func TestPluginDirCommandLine(t *testing.T) {
	const dir = "/home/u/.nefos-base/skills/nefos base"
	cases := []struct {
		name string
		o    agent.StartOptions
		base string
		want string
	}{
		{"plugin だけ", agent.StartOptions{PluginDir: dir}, "claude", "claude --plugin-dir '" + dir + "'"},
		{"model・thinking のあと", agent.StartOptions{Model: "opus", Thinking: "high", PluginDir: dir}, "claude", "claude --model=opus --effort=high --plugin-dir '" + dir + "'"},
		{"上書きした command の末尾", agent.StartOptions{PluginDir: dir}, "claude --foo", "claude --foo --plugin-dir '" + dir + "'"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.o.Command("claude", c.base)
			if err != nil || got != c.want {
				t.Fatalf("Command = %q, %v; want %q", got, err, c.want)
			}
			if c.o.IsZero() {
				t.Error("PluginDir だけでも IsZero は false")
			}
		})
	}
	if got, err := (agent.StartOptions{}).Command("claude", "claude"); err != nil || got != "claude" {
		t.Errorf("plugin_dir なし = %q, %v", got, err)
	}
}

// claude 以外・' や制御文字を含む・相対パスは invalid_args（field=plugin_dir）。行を作らない。
func TestPluginDirRejections(t *testing.T) {
	cases := []struct {
		name, agent, dir string
	}{
		{"omp", "omp", "/home/u/plugin"},
		{"codex", "codex", "/home/u/plugin"},
		{"' を含む", "claude", "/home/u/it's"},
		{"相対パス", "claude", "plugins/nefos"},
		{"空でない相対（./）", "claude", "./plugin"},
		{"改行", "claude", "/home/u/a\nb"},
		{"タブ", "claude", "/home/u/a\tb"},
		{"NUL", "claude", "/home/u/a\x00b"},
		{"DEL", "claude", "/home/u/a\x7fb"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := agent.StartOptions{PluginDir: c.dir}
			line, err := o.Command(c.agent, c.agent)
			if codeOf(err) != apperr.InvalidArgs {
				t.Fatalf("Command = %q, %v; want invalid_args", line, err)
			}
			if d := apperr.As(err).Details; d["field"] != "plugin_dir" {
				t.Errorf("details = %v", d)
			}
			if err := o.Validate(c.agent); codeOf(err) != apperr.InvalidArgs {
				t.Errorf("Validate = %v", err)
			}
		})
	}
}
