// Package tasktests は dispatch_task・queue_list・queue_get・queue_cancel と、dispatch との共通ロック（Issue #177）のテスト。
package tasktests_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

var investigateSkills = []string{
	"code-review", "code-review-en", "code-review-git", "code-review-git-en", "doc-drift", "doc-drift-en", "doc-drift-git", "doc-drift-git-en",
	"spec-audit", "spec-audit-en", "spec-audit-git", "atomic-review", "halt-review", "halt-review-en", "design-review", "design-review-en",
}

// skill → profile の全組み合わせ。空きが無いので順番待ちに入り、queue_get で profile と command を見る。
func TestSkillToProfileMapping(t *testing.T) {
	if len(investigateSkills) != 16 {
		t.Fatal("investigate は 16 個")
	}
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	want := map[string]string{"issue-sweep": "sweep", "bug-fix-wt": "fix", "merge-closeout": "merge"}
	for _, s := range investigateSkills {
		want[s] = "investigate"
	}
	n := 0
	for skill, profile := range want {
		n++
		args := `"skill":"` + skill + `","issues":[` + strconv.Itoa(n) + `]`
		if skill == "merge-closeout" {
			args = `"skill":"merge-closeout","pr":` + strconv.Itoa(n) + `,"head":"` + strings.Repeat("a", 40) + `"`
		}
		m := e.Must(t, "dispatch_task", e.Task(args))
		got := e.Get(t, m["queue_id"].(string))
		if got["profile"] != profile {
			t.Errorf("%s の profile = %v, want %s", skill, got["profile"], profile)
		}
		if cmd, _ := got["command"].(string); !strings.HasPrefix(cmd, "/"+skill+" ") {
			t.Errorf("%s の command = %q", skill, cmd)
		}
	}
	if len(want) != 19 || len(e.List(t)) != 19 {
		t.Errorf("skill 数 = %d, 一覧 = %d", len(want), len(e.List(t)))
	}
}

func TestUnknownSkillAndMergeAliasesAreErrors(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllFree())
	for _, skill := range []string{"pr-merge", "merge-chain", "unknown-skill", "Issue-Sweep", "code-review-x", "doc-drift-git-en2", "spec-audit-git-en", "atomic-review-en"} {
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"`+skill+`","issues":[1],"pr":175,"head":"`+strings.Repeat("a", 40)+`"`))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "skill" {
			t.Errorf("%s: details = %v", skill, d)
		}
	}
	// 勝手に merge にならない: 何も送らず、キューにも入らない。
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
	_, err := e.Call(t, "dispatch_task", e.Task(`"issues":[1]`))
	taskenv.WantErr(t, err, apperr.InvalidArgs)
}

// 本文の例（Issue 177）: comment 先頭の --single-pr と base から command を組み、comment は末尾の条件にもそのまま入る。
func TestIssueSweepCommandFromIssuesCommentAndBase(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllFree())
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[172],"base":"main","comment":"--single-pr。本番コードは変えない"`))
	sent := m["sent"].(string)
	if !strings.HasPrefix(sent, "/issue-sweep #172 --single-pr --base main\n\n## やること\n") {
		t.Errorf("command = %q", sent)
	}
	if !strings.HasSuffix(sent, "- --single-pr。本番コードは変えない\n") {
		t.Errorf("comment が末尾に入っていません: %q", sent)
	}
	// 複数 Issue・base なし・comment なし。
	m = e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[5,3]`))
	if !strings.HasPrefix(m["sent"].(string), "/bug-fix-wt #5 #3\n\n") {
		t.Errorf("sent = %q", m["sent"])
	}
	// フラグを comment の途中に書いても command には出ない（先頭に並べたものだけ）。--a=b や --base も取らない。
	for comment, wantCmd := range map[string]string{
		"本番は触らない --single-pr":       "/issue-sweep #1 --base main",
		"--single-pr --dry-run そして": "/issue-sweep #1 --single-pr --dry-run --base main",
		"--foo=bar":                 "/issue-sweep #1 --base main",
		"":                          "/issue-sweep #1 --base main",
	} {
		e = taskenv.NewEnv(t, taskenv.AllFree())
		m = e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1],"base":"main","comment":`+strconv.Quote(comment)))
		if got := strings.SplitN(m["sent"].(string), "\n", 2)[0]; got != wantCmd {
			t.Errorf("comment %q: command = %q, want %q", comment, got, wantCmd)
		}
	}
}

// 同じ skill+issues+comment+pane なら、条件ブロックは通常の dispatch と同じ順（共通 → profile → extra）で、全文が一致する。
func TestDispatchTaskGoldenMatchesDispatch(t *testing.T) {
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	e := taskenv.NewEnv(t, taskenv.AllFree())
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[172,173],"base":"main","comment":"--single-pr。本番コードは変えない"`))
	if m["pane"] != "T1" {
		t.Fatalf("pane = %v", m["pane"])
	}
	want, err := render.Dispatch(render.DispatchInput{
		Command: "/issue-sweep #172 #173 --single-pr --base main",
		Task:    "ousiassllc/swarm-console の #172 #173 を issue-sweep で扱う（ベース main）。",
		Profile: "sweep", ExtraRules: []string{"--single-pr。本番コードは変えない"},
		Profiles: *prof, ReportDir: e.Cfg.ReportDir, Pos: "T1",
	})
	if err != nil || m["sent"] != want {
		t.Fatalf("sent =\n%q\nwant\n%q", m["sent"], want)
	}
	// 同じ引数を通常の dispatch で T2 に送った文面とも、{report_path} 以外は同じ。
	task, command := "ousiassllc/swarm-console の #172 #173 を issue-sweep で扱う（ベース main）。", "/issue-sweep #172 #173 --single-pr --base main"
	d := e.Must(t, "dispatch", `{"pane":"T2","agent":"omp","profile":"sweep","task":"`+task+`","command":"`+command+`","extra_rules":["--single-pr。本番コードは変えない"]}`)
	sameShape := strings.ReplaceAll(d["sent"].(string), "T2.md", "T1.md")
	if sameShape != m["sent"] {
		t.Errorf("dispatch の文面と違います:\n%q\n%q", sameShape, m["sent"])
	}
	// 共通 → profile → extra の順（共通の先頭、extra が最後）。
	idx := func(s string) int { return strings.Index(m["sent"].(string), s) }
	if r0 := idx(prof.Profiles["sweep"].Rules[0]); idx(prof.Common[0]) >= r0 || r0 >= idx("- --single-pr。") {
		t.Errorf("条件ブロックの順が違います: %q", m["sent"])
	}
}

func TestMergeCloseoutCommandAndOmitCommonRules(t *testing.T) {
	prof, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	sha := "0123456789abcdef0123456789abcdef01234567"
	var e *taskenv.Env
	tests := []struct{ extra, command string }{
		{`"pr":175,"head":"` + sha + `"`, "/merge-closeout 175 --head " + sha},
		{`"pr":175,"head":"` + sha + `","close":"#120 #121"`, `/merge-closeout 175 --head ` + sha + ` --close "#120 #121"`},
		{`"pr":175,"head":"` + sha + `","close":"#120   #121","yes":true`, `/merge-closeout 175 --head ` + sha + ` --close "#120 #121" --yes`},
		{`"pr":175,"head":"` + sha + `","close":"","yes":false`, "/merge-closeout 175 --head " + sha},
	}
	for _, c := range tests {
		e = taskenv.NewEnv(t, taskenv.AllFree())
		m := e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout",`+c.extra))
		sent := m["sent"].(string)
		if got := strings.SplitN(sent, "\n", 2)[0]; got != c.command {
			t.Errorf("command = %q, want %q", got, c.command)
		}
		merge := prof.Profiles["merge"]
		for _, common := range prof.Common {
			has := strings.Contains(sent, "- "+strings.ReplaceAll(common, "{report_path}", e.Cfg.ReportDir+"/T1.md")+"\n")
			if omitted := slices.Contains(merge.OmitCommon, common); has == omitted {
				t.Errorf("merge の共通の条件 %q: 付いている = %v, 外す対象 = %v", common, has, omitted)
			}
		}
		for _, r := range prof.Profiles["merge"].Rules {
			if !strings.Contains(sent, strings.ReplaceAll(r, "{report_path}", e.Cfg.ReportDir+"/T1.md")) {
				t.Errorf("merge の条件がありません: %q", r)
			}
		}
	}
	e = taskenv.NewEnv(t, taskenv.AllFree())
	want, err := render.Dispatch(render.DispatchInput{
		Command: "/merge-closeout 175 --head " + sha, Task: "ousiassllc/swarm-console の PR #175 をマージする。", Profile: "merge",
		Profiles: *prof, ReportDir: e.Cfg.ReportDir, Pos: "T1",
	})
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":175,"head":"`+sha+`"`)); err != nil || m["sent"] != want {
		t.Errorf("sent = %q\nwant %q", m["sent"], want)
	}
}

func TestMergeCloseoutValidation(t *testing.T) {
	sha := strings.Repeat("a", 40)
	e := taskenv.NewEnv(t, taskenv.AllFree())
	base := `"skill":"merge-closeout"`
	cases := []struct{ name, extra, field string }{
		{"pr なし", `"head":"` + sha + `"`, "pr"},
		{"head なし", `"pr":1`, "head"},
		{"pr が 0", `"pr":0,"head":"` + sha + `"`, "pr"},
		{"短い SHA", `"pr":1,"head":"abc1234"`, "head"},
		{"39 桁", `"pr":1,"head":"` + sha[:39] + `"`, "head"},
		{"41 桁", `"pr":1,"head":"` + sha + `a"`, "head"},
		{"大文字の SHA", `"pr":1,"head":"` + strings.ToUpper(sha) + `"`, "head"},
		{"hex でない", `"pr":1,"head":"` + strings.Repeat("g", 40) + `"`, "head"},
		{"close が配列", `"pr":1,"head":"` + sha + `","close":["#1"]`, "close"},
		{"close が数値", `"pr":1,"head":"` + sha + `","close":120`, "close"},
		{"close が不正な文字列", `"pr":1,"head":"` + sha + `","close":"120"`, "close"},
		{"close が空白だけ", `"pr":1,"head":"` + sha + `","close":" "`, "close"},
		{"close に余計な文字", `"pr":1,"head":"` + sha + `","close":"#1; rm"`, "close"},
		{"yes が文字列", `"pr":1,"head":"` + sha + `","yes":"true"`, "yes"},
		{"issues あり", `"pr":1,"head":"` + sha + `","issues":[1]`, "issues"},
		{"base あり", `"pr":1,"head":"` + sha + `","base":"main"`, "base"},
	}
	for _, c := range cases {
		_, err := e.Call(t, "dispatch_task", e.Task(base+","+c.extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != c.field {
			t.Errorf("%s: field = %v, want %s", c.name, d["field"], c.field)
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
	// close の省略と空文字は close しない: --close が command に出ない（TestMergeCloseoutCommandAndOmitCommonRules の 1・4 件目）。
}

// merge 以外の skill に merge 用の引数を付けるとエラー（空の close と false の yes は付けていないのと同じ）。
func TestMergeOnlyArgsRejectedForOtherSkills(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllFree())
	for field, extra := range map[string]string{
		"pr": `"pr":1`, "head": `"head":"` + strings.Repeat("a", 40) + `"`, "close": `"close":"#1"`, "yes": `"yes":true`,
	} {
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1],`+extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != field {
			t.Errorf("%s: details = %v", field, d)
		}
	}
	e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1],"close":"","yes":false`))
	// どの skill でも、merge 以外の command に /merge-closeout は付かない。
	e = taskenv.NewEnv(t, taskenv.AllWorking)
	for _, skill := range append([]string{"issue-sweep", "bug-fix-wt"}, investigateSkills...) {
		m := e.Must(t, "dispatch_task", e.Task(`"skill":"`+skill+`","issues":[1,2],"comment":"/merge-closeout 1 --head x"`))
		g := e.Get(t, m["queue_id"].(string))
		if cmd := g["command"].(string); strings.Contains(cmd, "merge-closeout") {
			t.Errorf("%s の command = %q", skill, cmd)
		}
		e.Must(t, "queue_cancel", `{"queue_id":"`+m["queue_id"].(string)+`"}`)
	}
}

func TestIssuesValidation(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllFree())
	for name, extra := range map[string]string{
		"sweep に issues なし": `"skill":"issue-sweep"`, "空配列": `"skill":"bug-fix-wt","issues":[]`, "0": `"skill":"issue-sweep","issues":[0]`,
		"負": `"skill":"issue-sweep","issues":[-1]`, "重複": `"skill":"issue-sweep","issues":[1,1]`, "文字列": `"skill":"issue-sweep","issues":["1"]`,
		"21 個": `"skill":"issue-sweep","issues":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]`,
	} {
		_, err := e.Call(t, "dispatch_task", e.Task(extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "issues" {
			t.Errorf("%s: details = %v", name, d)
		}
	}
	// 調査系は Issue なしでもよい（コードベース全体の調査）。
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"code-review"`)); !strings.HasPrefix(m["sent"].(string), "/code-review\n\n") {
		t.Errorf("sent = %q", m["sent"])
	}
}

func TestTitleDefaultsAndOverride(t *testing.T) {
	sha := strings.Repeat("a", 40)
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	title := func(extra string) string {
		m := e.Must(t, "dispatch_task", e.Task(extra))
		return e.Get(t, m["queue_id"].(string))["title"].(string)
	}
	if got := title(`"skill":"issue-sweep","issues":[172,173]`); got != "swarm-console issue-sweep #172 #173" {
		t.Errorf("sweep の title = %q", got)
	}
	if got := title(`"skill":"merge-closeout","pr":175,"head":"` + sha + `"`); got != "swarm-console merge-closeout PR #175" {
		t.Errorf("merge の title = %q", got)
	}
	if got := title(`"skill":"bug-fix-wt","issues":[9],"title":"自分で付けた名前"`); got != "自分で付けた名前" {
		t.Errorf("渡した title = %q", got)
	}
	// 指摘 3: 既定の title が 80 字を超えるときは、入らない後ろの Issue を「他 N 件」にまとめる（渡していない title で invalid_args にしない）。
	issues := make([]string, 20)
	for i := range issues {
		issues[i] = strconv.Itoa(1000 + i)
	}
	want := "swarm-console issue-sweep #1000 #1001 #1002 #1003 #1004 #1005 #1006 #1007 他 12 件"
	if got := title(`"skill":"issue-sweep","issues":[` + strings.Join(issues, ",") + `]`); got != want || utf8.RuneCountInString(got) > 80 {
		t.Errorf("Issue が多いときの title = %q (%d 字), want %q", got, utf8.RuneCountInString(got), want)
	}
	// リポ名だけで 80 字を超えるときは 80 字で切る。
	long := strings.Repeat("r", 100)
	if got := title(`"repo":"o/` + long + `","skill":"bug-fix-wt","issues":[11]`); got != long[:80] {
		t.Errorf("リポ名が長いときの title = %q", got)
	}
	// リポ名と skill だけなら収まるが、Issue 1 件も「他 1 件」も入らないときは、リポ名と skill だけにする（切らない）。
	mid := strings.Repeat("m", 66)
	if got := title(`"repo":"o/` + mid + `","skill":"bug-fix-wt","issues":[11]`); got != mid+" bug-fix-wt" {
		t.Errorf("「他 N 件」が入らないときの title = %q", got)
	}
	for _, bad := range []string{`""`, strconv.Quote(strings.Repeat("あ", 81)), `"a\nb"`} {
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[10],"title":`+bad))
		taskenv.WantErr(t, err, apperr.InvalidArgs)
	}
}
