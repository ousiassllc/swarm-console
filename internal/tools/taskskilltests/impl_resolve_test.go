package taskskilltests_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/tools"
)

// Issue #254: skill=impl は comment の実装内容だけ、skill=resolve-conflicts は pr だけを対象にする。どちらも profile fix。

const implTask = "リポジトリ ousiassllc/swarm-console を impl で扱う。対象の Issue は無い。実装する内容は、下の「条件」の末尾に書いてある。それを要件として扱い、要件のヒアリングから始めない。"

// resolveTask は resolve-conflicts の task。comment に何を書いても、解消の方式・worktree の作り方・push の指示が必ず入る。
const resolveTask = "ousiassllc/swarm-console の PR #7 のコンフリクトを resolve-conflicts で解消する。コンフリクトは git merge --signoff で解消し、rebase と force push はしない。解消方法はユーザーに聞かない。" +
	"git reset --hard は使わず origin/<head> から worktree を作る。push の前の確認はせず、通常の push をする。"

func implArgs(comment string) string {
	return `"skill":"impl","comment":` + strconv.Quote(comment)
}

// wantSent は pos のペインへ profile fix で送る指示文。
func (e *env) wantSent(t *testing.T, command, task, pos string, rules ...string) string {
	t.Helper()
	want, err := render.Dispatch(render.DispatchInput{
		Command: command, Task: task, Profile: "fix", ExtraRules: rules,
		Profiles: *e.Deps.Profiles, ReportDir: e.Cfg.ReportDir, Pos: pos,
	})
	if err != nil {
		t.Fatal(err)
	}
	return want
}

func TestImplIsSentFromComment(t *testing.T) {
	for _, extra := range []string{"", `,"issues":[]`, `,"issues":null`} {
		e := newEnv(t, allFree())
		m := e.must(t, "dispatch_task", e.task(implArgs("--no-pr。一覧に検索を足す\n  \nテストも書く")+extra))
		want := e.wantSent(t, "/impl --no-pr", implTask, "T1", "--no-pr。一覧に検索を足す", "テストも書く")
		if m["accepted"] != true || m["pane"] != "T1" || m["sent"] != want {
			t.Fatalf("extra=%q:\nsent =\n%q\nwant\n%q", extra, m["sent"], want)
		}
		if n, ok := e.Notes.Get("%1"); m["note_saved"] != true || !ok || n.Repo != "ousiassllc/swarm-console" || len(n.Items) != 0 {
			t.Errorf("メモ = %+v（note_saved = %v）", n, m["note_saved"])
		}
		if got := e.ops.last().Title; got != "swarm-console impl" {
			t.Errorf("title = %q", got)
		}
	}
}

func TestResolveConflictsIsSentWithPR(t *testing.T) {
	for comment, rules := range map[string][]string{
		"":                          nil,
		"--fix を付けて main 側を優先":      {"--fix を付けて main 側を優先"},
		"rebase して、迷ったら聞く":          {"rebase して、迷ったら聞く"},
		"reset --hard して push 前に聞く": {"reset --hard して push 前に聞く"},
	} {
		e := newEnv(t, allFree())
		m := e.must(t, "dispatch_task", e.task(`"skill":"resolve-conflicts","pr":7,"comment":`+strconv.Quote(comment)))
		if want := e.wantSent(t, "/resolve-conflicts #7", resolveTask, "T1", rules...); m["accepted"] != true || m["sent"] != want {
			t.Fatalf("comment=%q:\nsent =\n%q\nwant\n%q", comment, m["sent"], want)
		}
		if n, ok := e.Notes.Get("%1"); !ok || len(n.Items) != 1 || n.Items[0] != "PR #7" {
			t.Errorf("メモ = %+v", n)
		}
		if got := e.ops.last().Title; got != "swarm-console resolve-conflicts PR #7" {
			t.Errorf("title = %q", got)
		}
	}
}

func TestImplAndResolveConflictsInvalidArgs(t *testing.T) {
	const rc = `"skill":"resolve-conflicts","pr":1,`
	cases := []struct{ extra, field string }{
		{implArgs("直して") + `,"issues":[2]`, "issues"},
		{implArgs("直して") + `,"pr":1`, "pr"},
		{implArgs("直して") + `,"prs":[]`, "prs"},
		{implArgs("直して") + `,"head":"` + hexSHA + `"`, "head"},
		{implArgs("直して") + `,"close":"#3"`, "close"},
		{implArgs("直して") + `,"yes":true`, "yes"},
		{implArgs("直して") + `,"base":"main"`, "base"},
		{`"skill":"impl"`, "comment"},
		{`"skill":"impl","comment":null`, "comment"},
		{implArgs(""), "comment"},
		{implArgs(" \n \n"), "comment"},
		{implArgs("　　\n　"), "comment"},
		{implArgs("--no-pr"), "comment"},
		{implArgs("--no-pr --auto\n　--single-pr"), "comment"},
		{`"skill":"resolve-conflicts"`, "pr"},
		{`"skill":"resolve-conflicts","pr":0`, "pr"},
		{`"skill":"resolve-conflicts","pr":-1`, "pr"},
		{rc + `"issues":[2]`, "issues"},
		{rc + `"prs":[2]`, "prs"},
		{rc + `"prs":[]`, "prs"},
		{rc + `"head":"` + hexSHA + `"`, "head"},
		{rc + `"close":"#3"`, "close"},
		{rc + `"yes":true`, "yes"},
		{rc + `"base":"main"`, "base"},
	}
	e := newEnv(t, allFree())
	for _, c := range cases {
		_, err := e.call(t, "dispatch_task", e.task(c.extra))
		if d := wantErr(t, err, apperr.InvalidArgs); d["field"] != c.field {
			t.Errorf("%s: field = %v, want %s", c.extra, d["field"], c.field)
		}
	}
	if e.ops.total() != 0 || len(e.list(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.ops.total(), len(e.list(t)))
	}
}

func TestImplAndResolveConflictsPluginDirCommands(t *testing.T) {
	cases := []struct{ extra, want string }{
		{implArgs("--no-pr 検索を足す"), "/nefos-base:impl --no-pr"},
		{`"skill":"resolve-conflicts","pr":7,"comment":"--fix"`, "/nefos-base:resolve-conflicts #7"},
	}
	e, dir := pluginEnv(t, allWorking)
	for _, c := range cases {
		m := e.must(t, "dispatch_task", e.claudeTask(dir, c.extra))
		if got := e.firstLine(t, m["queue_id"].(string)); got != c.want {
			t.Errorf("command = %q, want %q", got, c.want)
		}
	}
	e, dir = pluginEnv(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateShell}) // plugin_dir の依頼は、plugin なしの idle は使わない
	for _, c := range cases {
		m := e.must(t, "dispatch_task", e.claudeTask(dir, c.extra))
		sent, _ := m["sent"].(string)
		if got, _, _ := strings.Cut(sent, "\n"); got != c.want {
			t.Errorf("sent の 1 行目 = %q, want %q", got, c.want)
		}
		if strings.HasPrefix(c.want, "/nefos-base:resolve-conflicts") && !strings.Contains(sent, "\n## やること\n"+resolveTask+"\n") {
			t.Errorf("sent に解消の方式の指示が無い:\n%s", sent)
		}
	}
}

func TestImplAndResolveConflictsDuplicateKey(t *testing.T) {
	for name, states := range map[string]map[string]agent.State{"待ち中": allWorking, "作業中": allFree()} {
		e := newEnv(t, states)
		dup := func(extra string, id any) {
			t.Helper()
			_, err := e.call(t, "dispatch_task", e.task(extra))
			if d := wantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != id {
				t.Errorf("%s: %s: details = %v", name, extra, d)
			}
		}
		impl := e.must(t, "dispatch_task", e.task(implArgs("検索を足す\nテストも書く")))
		e.must(t, "dispatch_task", e.task(implArgs("並び替えを足す")))
		dup(implArgs("\n  検索を足す  \n\n　テストも書く\n")+`,"title":"別"`, impl["queue_id"])

		rc := e.must(t, "dispatch_task", e.task(`"skill":"resolve-conflicts","pr":7`))
		dup(`"skill":"resolve-conflicts","pr":7,"comment":"別の条件"`, rc["queue_id"])
		e.must(t, "dispatch_task", e.task(`"skill":"resolve-conflicts","pr":8`))
		e.must(t, "dispatch_task", e.task(`"skill":"pr-flow","pr":7`))
	}
}

// 順番待ちに入った resolve-conflicts を Runner が流すときも、解消の方式の指示が入る。
func TestResolveConflictsWaitsAndRunsWithMergeRule(t *testing.T) {
	e := newEnv(t, allWorking)
	m := e.must(t, "dispatch_task", e.task(`"skill":"resolve-conflicts","pr":7`))
	if g := e.get(t, m["queue_id"].(string)); m["state"] != "waiting" || g["task"] != resolveTask {
		t.Fatalf("応答 = %v, queue_get = %v", m, g)
	}
	run := autorun.New(e.Queue, e.reg, e.Tools.TaskSender(), queue.ClosePane(e.ops), nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	e.reg.setState("%2", agent.StateIdle)
	run.Observe(e.reg.get())
	testutil.Eventually(t, "一覧から外れる", func() bool { return len(e.list(t)) == 0 })
	if want := e.wantSent(t, "/resolve-conflicts #7", resolveTask, "T2"); e.ops.total() != 1 || e.ops.last().Text != want {
		t.Errorf("送信 %d 回\n%q\nwant\n%q", e.ops.total(), e.ops.last().Text, want)
	}
}

// 順番待ちの impl は Runner で流れ、queue.json を読み直して（再起動）も作業中の comment の鍵は変わらない。
func TestImplWaitsRunsAndKeepsKeyAfterRestart(t *testing.T) {
	e := newEnv(t, allWorking)
	comment := "検索を足す"
	m := e.must(t, "dispatch_task", e.task(implArgs(comment)))
	id := m["queue_id"].(string)
	if g := e.get(t, id); m["state"] != "waiting" || g["comment"] != comment || g["command"] != "/impl" || g["task"] != implTask {
		t.Fatalf("応答 = %v, queue_get = %v", m, g)
	}
	run := autorun.New(e.Queue, e.reg, e.Tools.TaskSender(), queue.ClosePane(e.ops), nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	e.reg.setState("%2", agent.StateIdle)
	run.Observe(e.reg.get())
	testutil.Eventually(t, "一覧から外れる", func() bool { return len(e.list(t)) == 0 })
	if want := e.wantSent(t, "/impl", implTask, "T2", comment); e.ops.total() != 1 || e.ops.last().Text != want {
		t.Errorf("送信 %d 回\n%q\nwant\n%q", e.ops.total(), e.ops.last().Text, want)
	}
	var err error
	if e.Queue, err = queue.New(queue.Options{Path: e.QueuePath, Clock: e.Clock, Panes: e.reg}); err != nil {
		t.Fatal(err)
	}
	e.Deps.Queue = e.Queue
	if e.Tools, err = tools.New(e.Deps); err != nil {
		t.Fatal(err)
	}
	_, err = e.call(t, "dispatch_task", e.task(implArgs(comment)))
	if d := wantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != id {
		t.Errorf("details = %v", d)
	}
	e.must(t, "dispatch_task", e.task(implArgs("別の実装")))
}
