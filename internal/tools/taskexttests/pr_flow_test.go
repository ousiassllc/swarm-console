package taskexttests_test

import (
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// Issue #224 確かめ方 1: skill: pr-flow と pr を付けた dispatch_task が受け付けられ、PR 番号と旗つきの指示が omp に届く。
// 旗は comment の 1 行目から command に写る（--fix・--post-comments・--merge の順）。comment 全文は末尾の条件にも残る。
func TestPRFlowSentWithPRAndFlags(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	res := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":12,"head":"`+hexSHA+`","comment":"--merge --fix --post-comments\n補足の条件"`))
	if res["accepted"] != true || res["pane"] != "T1" {
		t.Fatalf("応答 = %v", res)
	}
	want, err := render.Dispatch(render.DispatchInput{
		Command: "/pr-flow #12 --fix --post-comments --merge --head " + hexSHA,
		Task:    "ousiassllc/swarm-console の PR #12 を pr-flow で扱う（--fix --post-comments --merge --head " + hexSHA + "）。",
		Profile: "pr-flow-merge", ExtraRules: []string{"--merge --fix --post-comments", "補足の条件"},
		Profiles: *e.Deps.Profiles, ReportDir: e.Cfg.ReportDir, Pos: "T1",
	})
	sent := e.Rec.Last().Text
	if err != nil || sent != want {
		t.Errorf("sent = %q\nwant %q (err=%v)", sent, want, err)
	}
	if !strings.HasPrefix(sent, "/pr-flow #12 --fix --post-comments --merge --head "+hexSHA+"\n") {
		t.Errorf("command に PR 番号と旗が無い:\n%s", sent)
	}
}

// 旗のないとき・一部だけのとき・旗でないものは、command に PR 番号と書いた旗だけが並ぶ。profile は --merge の有無だけで決まる。
func TestPRFlowCommandAndProfile(t *testing.T) {
	cases := []struct{ name, extra, wantCmd, wantProfile string }{
		{"旗なし", `"skill":"pr-flow","pr":7`, "/pr-flow #7", "pr-flow"},
		{"--fix だけ", `"skill":"pr-flow","pr":7,"comment":"--fix"`, "/pr-flow #7 --fix", "pr-flow"},
		{"--post-comments だけ", `"skill":"pr-flow","pr":7,"comment":"--post-comments"`, "/pr-flow #7 --post-comments", "pr-flow"},
		{"--merge だけ", `"skill":"pr-flow","pr":7,"head":"` + hexSHA + `","comment":"--merge"`, "/pr-flow #7 --merge --head " + hexSHA, "pr-flow-merge"},
		{"重複は 1 つ", `"skill":"pr-flow","pr":7,"comment":"--fix --fix"`, "/pr-flow #7 --fix", "pr-flow"},
		// 1 行目が旗だけでできていないときは、1 行目全体が文。旗を 1 つも読まない（旗と同じ語があっても command に写さず、--merge も効かない）。
		{"知らない旗が混ざる 1 行目は旗にしない", `"skill":"pr-flow","pr":7,"comment":"--foo --fix"`, "/pr-flow #7", "pr-flow"},
		{"旗の後ろの文は旗にしない", `"skill":"pr-flow","pr":7,"comment":"--fix 直したら --merge"`, "/pr-flow #7", "pr-flow"},
		{"2 行目の旗は見ない", `"skill":"pr-flow","pr":7,"comment":"--fix\n--merge"`, "/pr-flow #7 --fix", "pr-flow"},
		{"1 行目が文なら旗なし", `"skill":"pr-flow","pr":7,"comment":"よろしく\n--merge"`, "/pr-flow #7", "pr-flow"},
		{"旗の後に文が続く 1 行目", `"skill":"pr-flow","pr":7,"head":"` + hexSHA + `","comment":"--fix --merge は付けない"`, "/pr-flow #7 --head " + hexSHA, "pr-flow"},
		{"--merge の直後が日本語", `"skill":"pr-flow","pr":7,"comment":"--fix --mergeしない"`, "/pr-flow #7", "pr-flow"},
		{"--merge の直後が句点", `"skill":"pr-flow","pr":7,"comment":"--merge。"`, "/pr-flow #7", "pr-flow"},
		{"--head つきの旗だけの 1 行目", `"skill":"pr-flow","pr":7,"head":"` + hexSHA + `","comment":"--head ` + hexSHA + ` --fix --merge"`, "/pr-flow #7 --fix --merge --head " + hexSHA, "pr-flow-merge"},
		{"全角空白の後の --merge は旗にしない", `"skill":"pr-flow","pr":7,"head":"` + hexSHA + `","comment":"--fix　--merge"`, "/pr-flow #7 --head " + hexSHA, "pr-flow"},
		{"--merge に似た旗", `"skill":"pr-flow","pr":7,"comment":"--merge-all --Merge --merge=true"`, "/pr-flow #7", "pr-flow"},
		{"--head の値が SHA でない 1 行目は旗にしない", `"skill":"pr-flow","pr":7,"comment":"--fix --merge --head abc"`, "/pr-flow #7", "pr-flow"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd, profile := queued(t, c.extra)
			if cmd != c.wantCmd || profile != c.wantProfile {
				t.Errorf("command = %q, profile = %q; want %q, %q", cmd, profile, c.wantCmd, c.wantProfile)
			}
		})
	}
}

// Issue #224 確かめ方 2: pr なし・関係ない番号つきの pr-flow は invalid_args（field 付き）。送信も一覧への追加もしない。
func TestPRFlowInvalidArgs(t *testing.T) {
	cases := []struct{ name, extra, field string }{
		{"pr なし", `"skill":"pr-flow"`, "pr"},
		{"pr が 0", `"skill":"pr-flow","pr":0`, "pr"},
		{"pr が負", `"skill":"pr-flow","pr":-3`, "pr"},
		{"issues あり", `"skill":"pr-flow","pr":1,"issues":[2]`, "issues"},
		{"issues だけ", `"skill":"pr-flow","issues":[2]`, "issues"},
		{"prs あり", `"skill":"pr-flow","pr":1,"prs":[2]`, "prs"},
		{"prs だけ", `"skill":"pr-flow","prs":[2]`, "prs"},
		{"close あり", `"skill":"pr-flow","pr":1,"close":"#3"`, "close"},
		{"yes あり", `"skill":"pr-flow","pr":1,"yes":true`, "yes"},
		{"base あり", `"skill":"pr-flow","pr":1,"base":"main"`, "base"},
		{"--base を comment に", `"skill":"pr-flow","pr":1,"comment":"--base main"`, "comment"},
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
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":1`)) // pr だけなら通る
}

// pr は pr-flow と merge-closeout だけのもの。ほかの skill に付けると、今までどおり invalid_args。
func TestPROnOtherSkillsStillInvalid(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	for _, extra := range []string{`"skill":"issue-sweep","issues":[1],"pr":2`, `"skill":"code-review","pr":2`, `"skill":"pr-batch","prs":[1],"pr":2`} {
		_, err := e.Call(t, "dispatch_task", e.Task(extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "pr" {
			t.Errorf("%s: field = %v", extra, d["field"])
		}
	}
}

// Issue #224 確かめ方 3（最重要）: --merge なしの pr-flow は、共通の「マージ・Issue の close・デプロイはしない。」が付いたまま、通常マージを許す行が無い。
// 旗が --fix・--post-comments だけでも、2 行目以降の --merge でも、--merge に似た旗でも同じ。
func TestPRFlowWithoutMergeStaysForbidden(t *testing.T) {
	const commonNoMerge = "- マージ・Issue の close・デプロイはしない。\n"
	for _, comment := range []string{
		"", "--fix", "--post-comments", "--fix --post-comments",
		`--fix\n--merge`, `よろしく\n--merge`, "--merge-all", "--Merge", "--merge=true", "--mergeしない", "--merge。", "--fix。 --merge",
		"--fix --merge は付けない", "--merge は付けない", "--merge 以外は直さない", "--fix --post-comments --merge しないでね",
	} {
		e := newEnv(t, taskenv.AllFree())
		extra := `"skill":"pr-flow","pr":5`
		if comment != "" {
			extra += `,"comment":"` + comment + `"`
		}
		e.Must(t, "dispatch_task", e.Task(extra))
		sent := e.Rec.Last().Text
		if !strings.Contains(sent, commonNoMerge) || !strings.Contains(sent, "この PR をマージしない") {
			t.Errorf("comment %q: マージ禁止が付いていない:\n%s", comment, sent)
		}
		for _, allowed := range []string{"通常のマージコミット", "gh pr merge --merge", "マージしてよい"} {
			if strings.Contains(sent, allowed) {
				t.Errorf("comment %q: --merge が無いのにマージを許す文 %q がある:\n%s", comment, allowed, sent)
			}
		}
	}
}

// --merge が 1 行目にあるときだけ、共通のマージ禁止の行が外れ、通常マージだけが許される（squash・rebase・--admin・--auto は使わない）。
// 外した行にあった Issue の close・デプロイの禁止は残る。ほかの共通の条件も残る。
func TestPRFlowWithMergeAllowsOnlyNormalMerge(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":5,"head":"`+hexSHA+`","comment":"--merge"`))
	sent := e.Rec.Last().Text
	if strings.Contains(sent, "- マージ・Issue の close・デプロイはしない。\n") {
		t.Errorf("--merge があるのに共通のマージ禁止が残っている:\n%s", sent)
	}
	for _, want := range []string{
		"`gh pr merge --merge`", "squash・rebase・fast-forward・`--admin`・`--auto` は使わない",
		"Issue は close しない", "リリース・タグ・デプロイを手で起こさない", "`--delete-branch` は付けない",
		"force push・rebase・amend・squash・reset・`--no-verify` はしない。", "CI が緑になったら止める。",
		"マージまで済ませたあと（または上の理由で止まるとき）に止まる意味で読む",
	} {
		if !strings.Contains(sent, want) {
			t.Errorf("条件 %q が無い:\n%s", want, sent)
		}
	}
	if strings.Contains(sent, "この PR をマージしない") {
		t.Errorf("--merge があるのにマージしない行が残っている:\n%s", sent)
	}
}

// pr-flow 以外の skill は、comment の 1 行目に --merge があっても共通のマージ禁止のまま（profile も変わらない）。
func TestMergeFlagOnOtherSkillsDoesNotAllowMerge(t *testing.T) {
	for _, extra := range []string{
		`"skill":"issue-sweep","issues":[1]`, `"skill":"refine-sweep"`, `"skill":"bug-fix-wt","issues":[1]`,
		`"skill":"merge-sweep","prs":[1]`, `"skill":"code-review","issues":[1]`,
	} {
		e := newEnv(t, taskenv.AllFree())
		e.Must(t, "dispatch_task", e.Task(extra+`,"comment":"--merge"`))
		sent := e.Rec.Last().Text
		if !strings.Contains(sent, "- マージ・Issue の close・デプロイはしない。\n") {
			t.Errorf("%s: 共通のマージ禁止が外れた:\n%s", extra, sent)
		}
		if strings.Contains(sent, "gh pr merge --merge") || strings.Contains(sent, "pr-flow") {
			t.Errorf("%s: pr-flow のマージの条件が混ざった:\n%s", extra, sent)
		}
	}
	for _, extra := range []string{`"skill":"issue-sweep","issues":[1]`, `"skill":"merge-sweep","prs":[1]`} {
		if _, profile := queued(t, extra+`,"comment":"--merge"`); profile == "pr-flow" || profile == "pr-flow-merge" {
			t.Errorf("%s: profile = %s", extra, profile)
		}
	}
}

// 順番待ち・重複判定・題・メモ・一覧で、対象の PR が分かる。重複の鍵は repo + skill + pr（旗・comment は見ない）。
func TestPRFlowQueueIdentity(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	res := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":12,"comment":"--fix"`))
	first := res["queue_id"].(string)
	if res["state"] != "waiting" {
		t.Fatalf("応答 = %v", res)
	}
	for _, it := range []map[string]any{e.List(t)[0], e.Get(t, first)} {
		if it["pr"] != float64(12) || it["skill"] != "pr-flow" || it["title"] != "swarm-console pr-flow PR #12" || it["issues"] != nil || it["prs"] != nil || it["head"] != nil {
			t.Errorf("項目 = %v", it)
		}
	}
	_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":12,"head":"`+hexSHA+`","comment":"--merge"`))
	if d := taskenv.WantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != first || d["state"] != "waiting" {
		t.Errorf("details = %v", d)
	}
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":13`))
	e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":12,"head":"`+strings.Repeat("b", 40)+`"`))
	if n := len(e.List(t)); n != 3 {
		t.Errorf("一覧 = %d 件", n)
	}
}

// 空きペインへ流れたとき、メモの items に対象の PR が入り、title がペインに付く。
func TestPRFlowNoteAndTitle(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":12`))
	if title := e.Rec.Last().Title; title != "swarm-console pr-flow PR #12" {
		t.Errorf("title = %q", title)
	}
	e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":13,"title":"自分の題"`))
	if title := e.Rec.Last().Title; title != "自分の題" {
		t.Errorf("title = %q", title)
	}
}

// 旗の読み方: comment の 1 行目が旗（--fix・--post-comments・--merge、--head <sha>）だけでできているときだけ旗として読み、--merge が効く。
// 旗のあとに文が続く 1 行目は旗として読まず（--fix なども写さない）、--merge は効かない。head 引数を付けても同じ。
func TestPRFlowMergeOnlyWhenFirstLineIsFlagsOnly(t *testing.T) {
	cases := []struct {
		name, comment string
		wantMerge     bool
	}{
		{"旗だけの 1 行目", "--fix --merge", true},
		{"旗だけの 1 行目に補足の 2 行目", "--merge\n補足の条件", true},
		{"--head つきの旗だけの 1 行目", "--merge --head " + hexSHA, true},
		{"旗のあとに文が続く 1 行目", "--fix --merge は付けない", false},
		{"--merge のあとに文が続く 1 行目", "--merge するかは別途伝える", false},
		{"旗のあとに文が続き、その中に --merge", "--fix 直したら --merge", false},
		{"--head のあとに文が続く 1 行目", "--merge --head " + hexSHA + " を確かめる", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, taskenv.AllFree())
			e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":6,"head":"`+hexSHA+`","comment":`+quote(c.comment)))
			sent := e.Rec.Last().Text
			if got := strings.Contains(sent, "gh pr merge --merge"); got != c.wantMerge {
				t.Errorf("通常マージを許す文の有無 = %v, want %v:\n%s", got, c.wantMerge, sent)
			}
			if got := !strings.Contains(sent, "- マージ・Issue の close・デプロイはしない。\n"); got != c.wantMerge {
				t.Errorf("共通のマージ禁止が外れているか = %v, want %v:\n%s", got, c.wantMerge, sent)
			}
			if c.wantMerge != strings.Contains(strings.SplitN(sent, "\n", 2)[0], "--merge") {
				t.Errorf("command の 1 行目 = %q", strings.SplitN(sent, "\n", 2)[0])
			}
		})
	}
}

// 1 行目の --head <sha> が head 引数と違うときは invalid_args（field: head）。送らない。
func TestPRFlowCommentHeadMustMatchHeadArg(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	other := strings.Repeat("a", 40)
	_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":6,"head":"`+hexSHA+`","comment":"--merge --head `+other+`"`))
	if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "head" {
		t.Errorf("field = %v", d["field"])
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
}

// 1 行目が --head <sha> だけ（または旗と --head だけ）で head 引数も無いときは、黙って捨てずに invalid_args（field: head）で断る。送らない。
// --head の値が head 引数と同じなら今までどおり通る。
func TestPRFlowCommentHeadWithoutHeadArgIsRejected(t *testing.T) {
	for _, comment := range []string{"--head " + hexSHA, "--fix --head " + hexSHA, "--merge --head " + hexSHA} {
		e := newEnv(t, taskenv.AllFree())
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":6,"comment":`+quote(comment)))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "head" {
			t.Errorf("comment %q: field = %v", comment, d["field"])
		}
		if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
			t.Errorf("comment %q: 送信 %d 件・一覧 %d 件", comment, e.Rec.Total(), len(e.List(t)))
		}
	}
	cmd, profile := queued(t, `"skill":"pr-flow","pr":6,"head":"`+hexSHA+`","comment":"--head `+hexSHA+`"`)
	if cmd != "/pr-flow #6 --head "+hexSHA || profile != "pr-flow" {
		t.Errorf("command = %q, profile = %q", cmd, profile)
	}
}
