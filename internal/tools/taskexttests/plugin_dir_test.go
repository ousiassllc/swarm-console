package taskexttests_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/safety"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// pluginEnv は plugin_dir_roots に skills を入れた env と、その下に作った plugin（name = nefos-base）の実パス。
func pluginEnv(t *testing.T, states map[string]agent.State) (*env, string) {
	t.Helper()
	e := newEnv(t, states)
	skills, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.Cfg.PluginRoots = []string{skills}
	e.Deps.Safety = safety.NewPolicy(e.Cfg) // Policy は根を作るときに写すので、作り直して差し替える
	if e.Tools, err = tools.New(e.Deps); err != nil {
		t.Fatal(err)
	}
	return e, mkPlugin(t, filepath.Join(skills, "nefos-base"), "nefos-base")
}

func mkPlugin(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o700); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"name": name})
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// claudeTask は agent=claude で plugin_dir（空なら付けない）つきの dispatch_task の引数。
func (e *env) claudeTask(dir, extra string) string {
	args := `"agent":"claude"`
	if dir != "" {
		d, _ := json.Marshal(dir)
		args += `,"plugin_dir":` + string(d)
	}
	if extra != "" {
		args += "," + extra
	}
	return e.Task(args)
}

func (e *env) firstLine(t *testing.T, id string) string {
	t.Helper()
	return strings.SplitN(e.Get(t, id)["command"].(string), "\n", 2)[0]
}

// plugin_dir は agent が claude のときだけ。ほかは invalid_args（field=plugin_dir）で、何も送らず入れない。
func TestPluginDirNeedsClaude(t *testing.T) {
	e, dir := pluginEnv(t, taskenv.AllFree())
	for _, ag := range []string{"omp", "codex"} {
		d, _ := json.Marshal(dir)
		_, err := e.Call(t, "dispatch_task", e.Task(`"agent":"`+ag+`","skill":"issue-sweep","issues":[1],"plugin_dir":`+string(d)))
		if det := taskenv.WantErr(t, err, apperr.InvalidArgs); det["field"] != "plugin_dir" {
			t.Errorf("%s: details = %v", ag, det)
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
}

// 許す根の外・plugin.json が無い・name 不正・相対パス・' や制御文字・ディレクトリでない・存在しない → invalid_args（field=plugin_dir）。
func TestPluginDirRejected(t *testing.T) {
	e, dir := pluginEnv(t, taskenv.AllFree())
	skills := filepath.Dir(dir)
	outside := mkPlugin(t, filepath.Join(t.TempDir(), "p"), "outside")
	file := filepath.Join(skills, "afile")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	noManifest := filepath.Join(skills, "nomanifest")
	if err := os.Mkdir(noManifest, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"根の外":             outside,
		"plugin.json が無い": noManifest,
		"name 不正":         mkPlugin(t, filepath.Join(skills, "badname"), "bad name"),
		"name が : を含む":    mkPlugin(t, filepath.Join(skills, "colon"), "a:b"),
		"相対パス":            "skills/nefos-base",
		"' を含む":           mkPlugin(t, filepath.Join(skills, "it's"), "quote"),
		"制御文字":            dir + "\n",
		"ディレクトリでない":       file,
		"存在しない":           filepath.Join(skills, "missing"),
		"空文字":             "",
	} {
		d, _ := json.Marshal(in)
		_, err := e.Call(t, "dispatch_task", e.Task(`"agent":"claude","skill":"issue-sweep","issues":[1],"plugin_dir":`+string(d)))
		if det := taskenv.WantErr(t, err, apperr.InvalidArgs); det["field"] != "plugin_dir" {
			t.Errorf("%s: details = %v", name, det)
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
}

// command の 1 行目は /<plugin.json の name>:<skill> …。plugin_dir の無い依頼は今までどおり /<skill>。
func TestPluginDirCommands(t *testing.T) {
	sha := strings.Repeat("c", 40)
	e, dir := pluginEnv(t, taskenv.AllWorking)
	for _, c := range []struct{ extra, want string }{
		{`"skill":"issue-sweep","issues":[135,136],"base":"main","comment":"--single-pr"`, "/nefos-base:issue-sweep #135 #136 --single-pr --base main"},
		{`"skill":"refine-sweep"`, "/nefos-base:refine-sweep"},
		{`"skill":"merge-closeout","pr":175,"head":"` + sha + `"`, "/nefos-base:merge-closeout 175 --head " + sha},
		{`"skill":"pr-batch","prs":[12,7],"base":"main","comment":"--review fix"`, "/nefos-base:pr-batch #12 #7 --review fix --base main"},
		{`"skill":"merge-sweep","prs":[12,7],"base":"main"`, "/nefos-base:merge-sweep #12 #7 --base main"},
		{`"skill":"code-review"`, "/nefos-base:code-review"},
	} {
		m := e.Must(t, "dispatch_task", e.claudeTask(dir, c.extra))
		if got := e.firstLine(t, m["queue_id"].(string)); got != c.want {
			t.Errorf("command = %q, want %q", got, c.want)
		}
	}
	m := e.Must(t, "dispatch_task", e.claudeTask("", `"skill":"issue-sweep","issues":[1]`))
	if got := e.firstLine(t, m["queue_id"].(string)); got != "/issue-sweep #1" {
		t.Errorf("plugin_dir なし: command = %q", got)
	}
	// skill の検証は素の名前のまま（plugin の名前は command にだけ入る）。
	d, _ := json.Marshal(dir)
	_, err := e.Call(t, "dispatch_task", e.Task(`"agent":"claude","skill":"nefos-base:issue-sweep","issues":[1],"plugin_dir":`+string(d)))
	if det := taskenv.WantErr(t, err, apperr.InvalidArgs); det["field"] != "skill" {
		t.Errorf("details = %v", det)
	}
}

// shell のペインから起動するとき、Ops の起動に PluginDir が渡る。plugin_dir の無い依頼は空。
func TestPluginDirPassedToStart(t *testing.T) {
	e, dir := pluginEnv(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateShell})
	m := e.Must(t, "dispatch_task", e.claudeTask(dir, `"skill":"bug-fix-wt","issues":[1]`))
	if m["pane"] != "T1" || m["accepted"] != true {
		t.Fatalf("応答 = %v", m)
	}
	if got := e.Rec.Last(); got.Start.PluginDir != dir || got.Agent != "claude" {
		t.Errorf("Start = %+v, Agent = %q; want PluginDir %q", got.Start, got.Agent, dir)
	}
	e.Must(t, "dispatch_task", e.claudeTask("", `"skill":"bug-fix-wt","issues":[2]`))
	if got := e.Rec.Last(); got.Start.PluginDir != "" {
		t.Errorf("plugin_dir なしの依頼の Start = %+v", got.Start)
	}
}

// 重複の鍵に plugin_dir は入らない（plugin_dir 違い・あり／なしでも duplicate_request）。
func TestPluginDirIsNotPartOfDuplicateKey(t *testing.T) {
	e, dir := pluginEnv(t, taskenv.AllWorking)
	other := mkPlugin(t, filepath.Join(filepath.Dir(dir), "other"), "other")
	first := e.Must(t, "dispatch_task", e.claudeTask(dir, `"skill":"bug-fix-wt","issues":[1]`))["queue_id"]
	for _, d := range []string{other, dir, ""} {
		_, err := e.Call(t, "dispatch_task", e.claudeTask(d, `"skill":"bug-fix-wt","issues":[1]`))
		if det := taskenv.WantErr(t, err, apperr.DuplicateRequest); det["queue_id"] != first {
			t.Errorf("plugin_dir=%q: details = %v", d, det)
		}
	}
}

// idle のペインは、plugin_dir の無い依頼は plugin なしで起動したペインだけ、plugin_dir のある依頼は同じ plugin_dir で起動したペインだけを使う。
// plugin つきのペインへは起動時の指定を渡さない（起動済み）。
func TestPluginDirMatchesIdlePanes(t *testing.T) {
	e, dir := pluginEnv(t, map[string]agent.State{"T1": agent.StateShell})
	if m := e.Must(t, "dispatch_task", e.claudeTask(dir, `"skill":"bug-fix-wt","issues":[1]`)); m["pane"] != "T1" {
		t.Fatalf("1 件目 = %v", m)
	}
	e.settle("%1", agent.StateIdle, 4242, "claude") // plugin つきで起動したペインが idle に戻った
	// plugin_dir の無い依頼は、plugin つきの idle は使わない（待つ）。
	plain := e.Must(t, "dispatch_task", e.claudeTask("", `"skill":"bug-fix-wt","issues":[2]`))
	if plain["state"] != "waiting" || plain["pane"] != nil {
		t.Fatalf("plugin なしの依頼が plugin つきのペインへ流れた: %v", plain)
	}
	// 別の plugin_dir の依頼も使わない。
	other := mkPlugin(t, filepath.Join(filepath.Dir(dir), "other"), "other")
	if m := e.Must(t, "dispatch_task", e.claudeTask(other, `"skill":"bug-fix-wt","issues":[3]`)); m["state"] != "waiting" {
		t.Fatalf("別の plugin_dir の依頼が流れた: %v", m)
	}
	// 同じ plugin_dir の依頼は使う。起動済みなので Start は空。
	m := e.Must(t, "dispatch_task", e.claudeTask(dir, `"skill":"bug-fix-wt","issues":[4]`))
	if m["pane"] != "T1" || m["accepted"] != true {
		t.Fatalf("同じ plugin_dir の依頼 = %v", m)
	}
	if got := e.Rec.Last(); got.Start.PluginDir != "" || !got.Start.IsZero() {
		t.Errorf("idle のペインへ起動の指定を渡した: %+v", got.Start)
	}
}
