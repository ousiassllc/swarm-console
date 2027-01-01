package tasktests_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// queued は空きが無い環境で依頼を順番待ちに入れ、queue_get の command と profile を返す。
func queued(t *testing.T, extra string) (command, profile string) {
	t.Helper()
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	m := e.Must(t, "dispatch_task", e.Task(extra))
	g := e.Get(t, m["queue_id"].(string))
	return g["command"].(string), g["profile"].(string)
}

// pr-batch は profile pr-batch（Issue #211。複数の PR 向けの条件）。command は /pr-batch #<pr>… に、comment の先頭に並べた --review・--max-fix（書いた順）と --base <base> が付く。
func TestPRBatchCommand(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{"本文の例", `"prs":[12,7],"base":"main","comment":"--review fix --max-fix 3"`, "/pr-batch #12 #7 --review fix --max-fix 3 --base main"},
		{"書く順が逆でも書いた順", `"prs":[12,7],"base":"main","comment":"--max-fix 3 --review fix"`, "/pr-batch #12 #7 --max-fix 3 --review fix --base main"},
		{"--review ai", `"prs":[1],"comment":"--review ai"`, "/pr-batch #1 --review ai"},
		{"--max-fix だけ", `"prs":[1],"base":"dev","comment":"--max-fix 10"`, "/pr-batch #1 --max-fix 10 --base dev"},
		{"旗なし", `"prs":[5,6],"base":"main"`, "/pr-batch #5 #6 --base main"},
		{"旗なし・base なし", `"prs":[5]`, "/pr-batch #5"},
		{"旗なしの comment", `"prs":[5],"comment":"本番は触らない"`, "/pr-batch #5"},
		{"旗の後ろの文は command に出ない", `"prs":[5],"comment":"--review ai 本番は触らない --max-fix 2"`, "/pr-batch #5 --review ai"},
		{"他の旗が先に来たら止まる", `"prs":[5],"comment":"--single-pr --review fix"`, "/pr-batch #5"},
		{"複数行の先頭", `"prs":[5],"comment":"--review fix\n2 行目"`, "/pr-batch #5 --review fix"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd, profile := queued(t, `"skill":"pr-batch",`+c.extra)
			if cmd != c.want || profile != "pr-batch" {
				t.Errorf("command = %q, profile = %q; want %q, pr-batch", cmd, profile, c.want)
			}
		})
	}
	// 空きがあれば、送る文面の 1 行目が command。comment 全文は末尾の条件に残る。
	e := taskenv.NewEnv(t, taskenv.AllFree())
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":[12,7],"base":"main","comment":"--review fix --max-fix 3"`))
	sent := m["sent"].(string)
	if !strings.HasPrefix(sent, "/pr-batch #12 #7 --review fix --max-fix 3 --base main\n\n## やること\n") || !strings.HasSuffix(sent, "- --review fix --max-fix 3\n") {
		t.Errorf("sent = %q", sent)
	}
}

// Issue #211: pr-batch の指示文の条件は複数の PR 向け。merge-closeout の指示文（1 本の PR 向けの条件）は今までと同じ。
func TestPRBatchSentBodyHasMultiPRConditions(t *testing.T) {
	const oneOnly, multi = "指定された 1 本の PR を `/merge-closeout`", "複数の PR（`#<pr>…`）を `/pr-batch`"
	e := taskenv.NewEnv(t, taskenv.AllFree())
	sent := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":[12,7],"base":"main","comment":"--review fix"`))["sent"].(string)
	want, err := render.Dispatch(render.DispatchInput{
		Command: "/pr-batch #12 #7 --review fix --base main", Task: "ousiassllc/swarm-console の PR #12 #7 を pr-batch でマージまで進める（ベース main）。",
		Profile: "pr-batch", ExtraRules: []string{"--review fix"}, Profiles: *e.Deps.Profiles, ReportDir: e.Cfg.ReportDir, Pos: "T1",
	})
	if err != nil || sent != want {
		t.Errorf("sent = %q\nwant %q (err=%v)", sent, want, err)
	}
	if !strings.Contains(sent, multi) || strings.Contains(sent, oneOnly) || strings.Contains(sent, "`pr` と `head`") {
		t.Errorf("pr-batch の条件が複数の PR 向けではない:\n%s", sent)
	}
	e = taskenv.NewEnv(t, taskenv.AllFree())
	sent = e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":175,"head":"`+strings.Repeat("a", 40)+`"`))["sent"].(string)
	if !strings.Contains(sent, oneOnly) || strings.Contains(sent, multi) {
		t.Errorf("merge-closeout の条件が変わっている:\n%s", sent)
	}
}

func TestPRBatchListShowsPRs(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	id := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":[12,7]`))["queue_id"].(string)
	for _, it := range []map[string]any{e.List(t)[0], e.Get(t, id)} {
		if prs, _ := it["prs"].([]any); len(prs) != 2 || prs[0] != float64(12) || prs[1] != float64(7) || it["issues"] != nil || it["pr"] != nil {
			t.Errorf("項目 = %v", it)
		}
		if it["title"] != "swarm-console pr-batch PR #12 PR #7" {
			t.Errorf("title = %v", it["title"])
		}
	}
}

func TestPRBatchInvalidArgs(t *testing.T) {
	sha := strings.Repeat("a", 40)
	var many []string
	for i := 1; i <= 21; i++ {
		many = append(many, strconv.Itoa(i))
	}
	cases := []struct{ name, extra, field string }{
		{"prs なし", `"skill":"pr-batch"`, "prs"},
		{"prs が空", `"skill":"pr-batch","prs":[]`, "prs"},
		{"prs が 21 個", `"skill":"pr-batch","prs":[` + strings.Join(many, ",") + `]`, "prs"},
		{"prs が重複", `"skill":"pr-batch","prs":[3,4,3]`, "prs"},
		{"prs に 0", `"skill":"pr-batch","prs":[1,0]`, "prs"},
		{"prs に負", `"skill":"pr-batch","prs":[-2]`, "prs"},
		{"issues あり", `"skill":"pr-batch","prs":[1],"issues":[2]`, "issues"},
		{"pr あり", `"skill":"pr-batch","prs":[1],"pr":2`, "pr"},
		{"head あり", `"skill":"pr-batch","prs":[1],"head":"` + sha + `"`, "head"},
		{"close あり", `"skill":"pr-batch","prs":[1],"close":"#3"`, "close"},
		{"yes あり", `"skill":"pr-batch","prs":[1],"yes":true`, "yes"},
		{"--review x", `"skill":"pr-batch","prs":[1],"comment":"--review x"`, "comment"},
		{"--review 値なし", `"skill":"pr-batch","prs":[1],"comment":"--review"`, "comment"},
		{"--max-fix abc", `"skill":"pr-batch","prs":[1],"comment":"--max-fix abc"`, "comment"},
		{"--max-fix 負", `"skill":"pr-batch","prs":[1],"comment":"--max-fix -1"`, "comment"},
		{"--review=fix", `"skill":"pr-batch","prs":[1],"comment":"--review=fix"`, "comment"},
		{"--max-fix=3", `"skill":"pr-batch","prs":[1],"comment":"--max-fix=3"`, "comment"},
		{"同じ旗 2 回（review）", `"skill":"pr-batch","prs":[1],"comment":"--review fix --review ai"`, "comment"},
		{"同じ旗 2 回（max-fix）", `"skill":"pr-batch","prs":[1],"comment":"--max-fix 1 --max-fix 2"`, "comment"},
		{"有効な旗のあとの不正な旗", `"skill":"pr-batch","prs":[1],"comment":"--review fix --max-fix abc"`, "comment"},
		{"issue-sweep に prs", `"skill":"issue-sweep","issues":[1],"prs":[2]`, "prs"},
		{"bug-fix-wt に prs", `"skill":"bug-fix-wt","issues":[1],"prs":[2]`, "prs"},
		{"refine-sweep に prs", `"skill":"refine-sweep","prs":[2]`, "prs"},
		{"merge-closeout に prs", `"skill":"merge-closeout","pr":1,"head":"` + sha + `","prs":[2]`, "prs"},
		{"調査系に prs", `"skill":"code-review","prs":[2]`, "prs"},
	}
	e := taskenv.NewEnv(t, taskenv.AllFree())
	for _, c := range cases {
		_, err := e.Call(t, "dispatch_task", e.Task(c.extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != c.field {
			t.Errorf("%s: field = %v, want %s", c.name, d["field"], c.field)
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
	// 1 個・20 個は通る。
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":[1]`))
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":[`+strings.Join(many[:20], ",")+`]`))
}

// refine-sweep は profile sweep。issues は省略できる（付けてもよい）。
func TestRefineSweepCommand(t *testing.T) {
	for extra, want := range map[string]string{
		`"skill":"refine-sweep"`:                                                   "/refine-sweep",
		`"skill":"refine-sweep","base":"main"`:                                     "/refine-sweep --base main",
		`"skill":"refine-sweep","issues":[4,2]`:                                    "/refine-sweep #4 #2",
		`"skill":"refine-sweep","issues":[4],"base":"dev","comment":"--single-pr"`: "/refine-sweep #4 --single-pr --base dev",
	} {
		cmd, profile := queued(t, extra)
		if cmd != want || profile != "sweep" {
			t.Errorf("%s: command = %q, profile = %q; want %q, sweep", extra, cmd, profile, want)
		}
	}
	e := taskenv.NewEnv(t, taskenv.AllFree())
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"refine-sweep"`)); !strings.HasPrefix(m["sent"].(string), "/refine-sweep\n\n") {
		t.Errorf("sent = %q", m["sent"])
	}
	// issues を付けたときの形不正は issue-sweep と同じ invalid_args。
	_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"refine-sweep","issues":[0]`))
	if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "issues" {
		t.Errorf("details = %v", d)
	}
}

// pr-batch の重複判定は repo + skill + prs（順序なし）。prs が違えば別の依頼。
func TestPRBatchDuplicateKey(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	first := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":[1,2,3]`))["queue_id"]
	for _, prs := range []string{"[3,2,1]", "[2,3,1]"} {
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":`+prs+`,"base":"other","comment":"別の条件"`))
		d := taskenv.WantErr(t, err, apperr.DuplicateRequest)
		if d["queue_id"] != first || d["state"] != "waiting" {
			t.Errorf("%s: details = %v", prs, d)
		}
	}
	for _, prs := range []string{"[1,2]", "[1,2,3,4]", "[4]"} {
		e.Must(t, "dispatch_task", e.Task(`"skill":"pr-batch","prs":`+prs))
	}
	if len(e.List(t)) != 4 {
		t.Errorf("一覧 = %d 件", len(e.List(t)))
	}
}

// tools/list（Tool.Schema の properties）に prs・front・plugin_dir が出て、skill の説明に pr-batch・refine-sweep が出る。queue_move_front は /ops、sweep_status は両方。
func TestDispatchTaskSchemaMentionsNewArgs(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	tool, ok := e.Tools.Lookup(toolkit.EndpointOps, "dispatch_task")
	if !ok {
		t.Fatal("dispatch_task がありません")
	}
	raw, err := json.Marshal(tool.Schema)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]struct {
			Type        string   `json:"type"`
			Description string   `json:"description"`
			Enum        []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for name, typ := range map[string]string{"prs": "array", "front": "boolean", "plugin_dir": "string"} {
		if p, ok := schema.Properties[name]; !ok || p.Type != typ || p.Description == "" {
			t.Errorf("properties.%s = %+v", name, p)
		}
	}
	for _, skill := range []string{"pr-batch", "refine-sweep"} {
		if !slices.Contains(schema.Properties["skill"].Enum, skill) { // 受け付ける skill の名前は enum に並ぶ（Issue #212）
			t.Errorf("skill の enum に %s がありません: %v", skill, schema.Properties["skill"].Enum)
		}
	}
	if !strings.Contains(tool.Description, "pr-batch") && !strings.Contains(schema.Properties["prs"].Description, "pr-batch") {
		t.Error("prs の説明に pr-batch がありません")
	}
	for _, c := range []struct {
		endpoint, name string
		want           bool
	}{
		{toolkit.EndpointOps, "queue_move_front", true}, {toolkit.EndpointReport, "queue_move_front", false},
		{toolkit.EndpointOps, "sweep_status", true}, {toolkit.EndpointReport, "sweep_status", true},
	} {
		if _, got := e.Tools.Lookup(c.endpoint, c.name); got != c.want {
			t.Errorf("%s の %s: あり = %v, want %v", c.endpoint, c.name, got, c.want)
		}
	}
}
