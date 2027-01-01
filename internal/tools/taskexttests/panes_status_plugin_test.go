package taskexttests_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// pluginDirsByPos は panes_status で plugin_dir のキーがあるペインの plugin_dir（位置 → plugin_dir）。キーが空文字・null なら失敗にする。
func (e *env) pluginDirsByPos(t *testing.T) map[string]string {
	t.Helper()
	text, err := e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Panes []map[string]json.RawMessage `json:"panes"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range out.Panes {
		var pos string
		_ = json.Unmarshal(p["pos"], &pos)
		if raw, ok := p["plugin_dir"]; ok {
			var dir string
			if err := json.Unmarshal(raw, &dir); err != nil || dir == "" {
				t.Fatalf("%s: plugin_dir = %s（無いときはキーごと出す）", pos, raw)
			}
			got[pos] = dir
		}
	}
	return got
}

// Issue #210: panes_status は、plugin_dir つきで起動したペインにその plugin_dir を載せる。
// plugin なしで起動したペイン・shell のペイン・このサーバーが起動していないペインにはキーが無い。作業中でも idle に戻っても、起動し直されるまで載る。
func TestPanesStatusShowsPluginDir(t *testing.T) {
	e, dir := pluginEnv(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateShell, "T3": agent.StateShell, "B1": agent.StateIdle})
	if got := e.pluginDirsByPos(t); len(got) != 0 {
		t.Fatalf("何も起動していないのに plugin_dir が載っている: %v", got)
	}
	if m := e.Must(t, "dispatch_task", e.claudeTask(dir, `"skill":"bug-fix-wt","issues":[1]`)); m["pane"] != "T1" {
		t.Fatalf("plugin つきの依頼 = %v", m)
	}
	if m := e.Must(t, "dispatch_task", e.claudeTask("", `"skill":"bug-fix-wt","issues":[2]`)); m["pane"] != "B1" && m["pane"] != "T2" {
		t.Fatalf("plugin なしの依頼 = %v", m)
	}
	// 作業中（受理して active）: plugin つきの T1 だけに載る。plugin なしのペイン・shell（T3）・idle で起動を知らない B1 には載らない。
	if got := e.pluginDirsByPos(t); len(got) != 1 || got["T1"] != dir {
		t.Fatalf("作業中: plugin_dir = %v, want T1 だけ %q", got, dir)
	}
	// idle に戻っても載る。次の依頼（受付で受理済みの記録を整理する）のあとも、plugin の記録（pid・tmux サーバー）から載る。
	e.settle("%1", agent.StateIdle, 4242, "claude")
	e.Must(t, "dispatch_task", e.claudeTask("", `"skill":"bug-fix-wt","issues":[3]`))
	if got := e.pluginDirsByPos(t); len(got) != 1 || got["T1"] != dir {
		t.Fatalf("idle に戻ったあと: plugin_dir = %v", got)
	}
	// エージェントが起動し直された（pid が変わった）ペインは、plugin つきとは言えないので載せない（別のペインと取り違えない）。
	e.settle("%1", agent.StateIdle, 5555, "claude")
	if got := e.pluginDirsByPos(t); len(got) != 0 {
		t.Fatalf("起動し直されたペインに plugin_dir が載っている: %v", got)
	}
}

// plugin_dir のキーは、無いときは出さない（null でも空文字でもない）。plugin_dir つきのペインでも、ほかの項目は変わらない。
func TestPanesStatusOmitsPluginDirKey(t *testing.T) {
	e, _ := pluginEnv(t, taskenv.AllFree())
	text, err := e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "panes_status", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "plugin_dir") {
		t.Errorf("plugin_dir つきのペインが無いのにキーが出ている: %s", text)
	}
}
