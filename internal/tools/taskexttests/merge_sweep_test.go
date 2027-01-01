package taskexttests_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// queued は空きが無い環境で依頼を順番待ちに入れ、queue_get の command と profile を返す。
func queued(t *testing.T, extra string) (command, profile string) {
	t.Helper()
	e := newEnv(t, taskenv.AllWorking)
	g := e.Get(t, e.Must(t, "dispatch_task", e.Task(extra))["queue_id"].(string))
	return g["command"].(string), g["profile"].(string)
}

// Issue #216: merge-sweep は profile merge-sweep。command は /merge-sweep #<pr>… [--base <base>]。comment の旗は command に写さない。
func TestMergeSweepCommand(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{"PR 2 本とベース", `"prs":[12,7],"base":"main"`, "/merge-sweep #12 #7 --base main"},
		{"base なし", `"prs":[5]`, "/merge-sweep #5"},
		{"--max-fix は command に写さない", `"prs":[5],"base":"dev","comment":"--max-fix 5"`, "/merge-sweep #5 --base dev"},
		{"--review も写さない", `"prs":[5],"comment":"--review fix"`, "/merge-sweep #5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd, profile := queued(t, `"skill":"merge-sweep",`+c.extra)
			if cmd != c.want || profile != "merge-sweep" {
				t.Errorf("command = %q, profile = %q; want %q, merge-sweep", cmd, profile, c.want)
			}
		})
	}
}

// 空きがあれば、送る文面は command → task（固定の 1 文）→ 条件。条件は merge-sweep の profile（共通の条件を全部付ける）→ comment。
func TestMergeSweepSentBody(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	e.Must(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":[12,7],"base":"main","comment":"--max-fix 5"`))
	want, err := render.Dispatch(render.DispatchInput{
		Command: "/merge-sweep #12 #7 --base main", Task: "ousiassllc/swarm-console の PR #12 #7 を merge-sweep で1本の PR にまとめる（ベース main）。",
		Profile: "merge-sweep", ExtraRules: []string{"--max-fix 5"}, Profiles: *e.Deps.Profiles, ReportDir: e.Cfg.ReportDir, Pos: "T1",
	})
	sent := e.Rec.Last().Text
	if err != nil || sent != want {
		t.Errorf("sent = %q\nwant %q (err=%v)", sent, want, err)
	}
	if !strings.Contains(sent, "- マージ・Issue の close・デプロイはしない。\n") || !strings.Contains(sent, "ベースへマージしない") || strings.Contains(sent, "通常マージすること") {
		t.Errorf("merge-sweep の条件がベースへのマージを許さない形ではない:\n%s", sent)
	}
	e = newEnv(t, taskenv.AllFree())
	e.Must(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":[3]`))
	if sent = e.Rec.Last().Text; !strings.Contains(sent, "\nousiassllc/swarm-console の PR #3 を merge-sweep で1本の PR にまとめる。\n") {
		t.Errorf("base なしの task: %q", sent)
	}
}

func TestMergeSweepListShowsPRs(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	id := e.Must(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":[12,7]`))["queue_id"].(string)
	for _, it := range []map[string]any{e.List(t)[0], e.Get(t, id)} {
		if prs, _ := it["prs"].([]any); len(prs) != 2 || prs[0] != float64(12) || prs[1] != float64(7) || it["issues"] != nil || it["pr"] != nil || it["skill"] != "merge-sweep" {
			t.Errorf("項目 = %v", it)
		}
	}
}

// prs は pr-batch と同じ検証（1〜20 個・1 以上・重複なし）。issues・pr・head・close・yes は付けられない。送信も一覧への追加もしない。
func TestMergeSweepInvalidArgs(t *testing.T) {
	var many []string
	for i := 1; i <= 21; i++ {
		many = append(many, strconv.Itoa(i))
	}
	sha := strings.Repeat("a", 40)
	cases := []struct{ name, extra, field string }{
		{"prs なし", `"skill":"merge-sweep"`, "prs"},
		{"prs が空", `"skill":"merge-sweep","prs":[]`, "prs"},
		{"prs が 21 個", `"skill":"merge-sweep","prs":[` + strings.Join(many, ",") + `]`, "prs"},
		{"prs が重複", `"skill":"merge-sweep","prs":[3,4,3]`, "prs"},
		{"prs に 0", `"skill":"merge-sweep","prs":[1,0]`, "prs"},
		{"prs に負", `"skill":"merge-sweep","prs":[-2]`, "prs"},
		{"issues あり", `"skill":"merge-sweep","prs":[1],"issues":[2]`, "issues"},
		{"pr あり", `"skill":"merge-sweep","prs":[1],"pr":2`, "pr"},
		{"head あり", `"skill":"merge-sweep","prs":[1],"head":"` + sha + `"`, "head"},
		{"close あり", `"skill":"merge-sweep","prs":[1],"close":"#3"`, "close"},
		{"yes あり", `"skill":"merge-sweep","prs":[1],"yes":true`, "yes"},
		{"--base を comment に", `"skill":"merge-sweep","prs":[1],"comment":"--base main"`, "comment"},
		{"issue-sweep に prs", `"skill":"issue-sweep","issues":[1],"prs":[2]`, "prs"},
	}
	e := newEnv(t, taskenv.AllFree())
	for _, c := range cases {
		_, err := e.Call(t, "dispatch_task", e.Task(c.extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != c.field {
			t.Errorf("%s: field = %v, want %s", c.name, d["field"], c.field)
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
	e.Must(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":[1]`)) // 1 個・20 個は通る
	e.Must(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":[`+strings.Join(many[:20], ",")+`]`))
}

// 重複の鍵は repo + skill + prs（順序なし）。prs が違う・skill が違う（pr-batch）なら別の依頼。base・comment は見ない。
func TestMergeSweepDuplicateKey(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	first := e.Must(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":[1,2,3]`))["queue_id"]
	for _, prs := range []string{"[3,2,1]", "[2,3,1]"} {
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"merge-sweep","prs":`+prs+`,"base":"other","comment":"別の条件"`))
		d := taskenv.WantErr(t, err, apperr.DuplicateRequest)
		if d["queue_id"] != first || d["state"] != "waiting" {
			t.Errorf("%s: details = %v", prs, d)
		}
	}
	for _, extra := range []string{`"skill":"merge-sweep","prs":[1,2]`, `"skill":"merge-sweep","prs":[1,2,3,4]`, `"skill":"merge-sweep","prs":[4]`, `"skill":"pr-batch","prs":[1,2,3]`} {
		e.Must(t, "dispatch_task", e.Task(extra))
	}
	if len(e.List(t)) != 5 {
		t.Errorf("一覧 = %d 件", len(e.List(t)))
	}
}
