package taskexttests_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/tools"
)

// Issue #240: skill=bug-fix-wt は、issues が無くても comment に直す内容があれば受け付ける。

const bugTaskTail = "対象の Issue は無い。直す内容は、下の「条件」の末尾に書いてある。それをバグ報告として扱い、症状のヒアリングから始めない。"

func bugArgs(comment string) string {
	return `"skill":"bug-fix-wt","comment":` + strconv.Quote(comment)
}

func TestBugFixWithoutIssuesIsSentFromComment(t *testing.T) {
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	for _, issues := range []string{"", `,"issues":[]`, `,"issues":null`} {
		e := newEnv(t, allFree())
		m := e.must(t, "dispatch_task", e.task(bugArgs("--single-pr。ログインで 500 が出る\n  \n空のメールで再現する")+`,"base":"main"`+issues))
		want, err := render.Dispatch(render.DispatchInput{
			Command: "/bug-fix-wt --single-pr --base main",
			Task:    "リポジトリ ousiassllc/swarm-console を bug-fix-wt で扱う（ベース main）。" + bugTaskTail,
			Profile: "fix", ExtraRules: []string{"--single-pr。ログインで 500 が出る", "空のメールで再現する"},
			Profiles: *prof, ReportDir: e.Cfg.ReportDir, Pos: "T1",
		})
		if err != nil || m["accepted"] != true || m["pane"] != "T1" || m["sent"] != want {
			t.Fatalf("issues=%q: %v\nsent =\n%q\nwant\n%q", issues, err, m["sent"], want)
		}
		// メモは items が空の配列で保存し、title の既定は {リポ名} {skill}。
		if n, ok := e.Notes.Get("%1"); m["note_saved"] != true || !ok || n.Repo != "ousiassllc/swarm-console" || len(n.Items) != 0 {
			t.Errorf("メモ = %+v（note_saved = %v）", n, m["note_saved"])
		}
		if got := e.ops.last().Title; got != "swarm-console bug-fix-wt" {
			t.Errorf("title = %q", got)
		}
	}
}

func TestBugFixWithoutIssuesNeedsComment(t *testing.T) {
	e := newEnv(t, allFree())
	for _, extra := range []string{
		`"skill":"bug-fix-wt"`, `"skill":"bug-fix-wt","issues":[]`, `"skill":"bug-fix-wt","issues":null,"comment":null`,
		bugArgs(""), bugArgs("   "), bugArgs("\n \n"), bugArgs("　　\n　"),
	} {
		_, err := e.call(t, "dispatch_task", e.task(extra))
		if d := wantErr(t, err, apperr.InvalidArgs); d["field"] != "issues" {
			t.Errorf("%s: details = %v", extra, d)
		}
	}
	// ほかのスキルは comment があっても issues が要る。
	_, err := e.call(t, "dispatch_task", e.task(`"skill":"issue-sweep","comment":"直して"`))
	if d := wantErr(t, err, apperr.InvalidArgs); d["field"] != "issues" {
		t.Errorf("issue-sweep: details = %v", d)
	}
	if e.ops.total() != 0 || len(e.list(t)) != 0 {
		t.Errorf("断ったのに送った・キューに入れた: %d, %v", e.ops.total(), e.list(t))
	}
}

func TestBugFixWithoutIssuesWaitsAndRuns(t *testing.T) {
	e := newEnv(t, allWorking)
	comment := "ログインで 500 が出る"
	canceled := e.must(t, "dispatch_task", e.task(bugArgs("消す依頼")))
	m := e.must(t, "dispatch_task", e.task(bugArgs(comment)))
	list := e.list(t)
	if m["state"] != "waiting" || len(list) != 2 {
		t.Fatalf("応答 = %v, 一覧 = %v", m, list)
	}
	if _, ok := list[1]["issues"]; ok || list[1]["position"] != float64(2) || list[1]["title"] != "swarm-console bug-fix-wt" {
		t.Errorf("一覧 = %v", list[1])
	}
	wantTask := "リポジトリ ousiassllc/swarm-console を bug-fix-wt で扱う。" + bugTaskTail
	if g := e.get(t, m["queue_id"].(string)); g["comment"] != comment || g["command"] != "/bug-fix-wt" || g["task"] != wantTask {
		t.Errorf("queue_get = %v", g)
	}
	if c := e.must(t, "queue_cancel", `{"queue_id":"`+canceled["queue_id"].(string)+`"}`); c["canceled"] != true {
		t.Errorf("queue_cancel = %v", c)
	}
	run := autorun.New(e.Queue, e.reg, e.Tools.TaskSender(), queue.ClosePane(e.ops), nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	e.reg.setState("%2", agent.StateIdle)
	run.Observe(e.reg.get())
	testutil.Eventually(t, "一覧から外れる", func() bool { return len(e.list(t)) == 0 })
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	want, err := render.Dispatch(render.DispatchInput{
		Command: "/bug-fix-wt", Task: wantTask, Profile: "fix", ExtraRules: []string{comment},
		Profiles: *prof, ReportDir: e.Cfg.ReportDir, Pos: "T2",
	})
	if err != nil || e.ops.total() != 1 || e.ops.last().Text != want {
		t.Errorf("%v: 送信 %d 回\n%q\nwant\n%q", err, e.ops.total(), e.ops.last().Text, want)
	}
}

func TestBugFixDuplicateKeyUsesComment(t *testing.T) {
	for name, states := range map[string]map[string]agent.State{"待ち中": allWorking, "作業中": allFree()} {
		e := newEnv(t, states)
		first := e.must(t, "dispatch_task", e.task(bugArgs("A が壊れている\n再現する")))
		e.must(t, "dispatch_task", e.task(bugArgs("B が壊れている")))
		_, err := e.call(t, "dispatch_task", e.task(bugArgs("\n  A が壊れている  \n\n　再現する\n")+`,"base":"main","title":"別"`))
		if d := wantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != first["queue_id"] {
			t.Errorf("%s: details = %v", name, d)
		}
	}
	e := newEnv(t, allWorking)
	// issues のある bug-fix-wt と、issues の無い refine-sweep の鍵は comment を見ない。
	for _, args := range []string{`"skill":"bug-fix-wt","issues":[5]`, `"skill":"refine-sweep"`} {
		m := e.must(t, "dispatch_task", e.task(args+`,"comment":"A"`))
		if task := e.get(t, m["queue_id"].(string))["task"].(string); strings.Contains(task, "対象の Issue は無い") {
			t.Errorf("%s: task = %q", args, task)
		}
		_, err := e.call(t, "dispatch_task", e.task(args+`,"comment":"B"`))
		wantErr(t, err, apperr.DuplicateRequest)
	}
}

// queue.json を読み直して（再起動）も、作業中（active）・待ち中の comment の鍵は変わらない。
func TestBugFixDuplicateKeySurvivesRestart(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	active := e.must(t, "dispatch_task", e.task(bugArgs("作業中の不具合")))
	waiting := e.must(t, "dispatch_task", e.task(bugArgs("待ち中の不具合")))
	if active["state"] != "working" || waiting["state"] != "waiting" {
		t.Fatalf("active = %v, waiting = %v", active, waiting)
	}
	var err error
	if e.Queue, err = queue.New(queue.Options{Path: e.QueuePath, Clock: e.Clock, Panes: e.reg}); err != nil {
		t.Fatal(err)
	}
	e.Deps.Queue = e.Queue
	if e.Tools, err = tools.New(e.Deps); err != nil {
		t.Fatal(err)
	}
	for comment, id := range map[string]any{"作業中の不具合": active["queue_id"], "待ち中の不具合": waiting["queue_id"]} {
		_, err := e.call(t, "dispatch_task", e.task(bugArgs(comment)))
		if d := wantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != id {
			t.Errorf("%s: details = %v", comment, d)
		}
	}
	if m := e.must(t, "dispatch_task", e.task(bugArgs("別の不具合"))); m["state"] != "waiting" {
		t.Errorf("別の comment = %v", m)
	}
}
