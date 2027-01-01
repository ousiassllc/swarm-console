package taskexttests_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// pr-flow の head（Issue #224 の続き）。40 桁の小文字 hex の完全 SHA。--merge のとき必須で、--head <sha> として command に載る。
var hexSHA = "0123456789abcdef0123456789abcdef01234567"

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// (a) --merge と正しい head: omp に届く依頼文に --merge と --head <SHA> が載り、通常マージを許す条件になる。head はキューの項目にも残る。
func TestPRFlowMergeWithHeadSendsHead(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	res := e.Must(t, "dispatch_task", e.Task(`"skill":"pr-flow","pr":9,"head":"`+hexSHA+`","comment":"--merge"`))
	if res["accepted"] != true {
		t.Fatalf("応答 = %v", res)
	}
	sent := e.Rec.Last().Text
	if !strings.HasPrefix(sent, "/pr-flow #9 --merge --head "+hexSHA+"\n") {
		t.Errorf("command に --merge と --head <sha> が無い:\n%s", sent)
	}
	if !strings.Contains(sent, "gh pr merge --merge") || strings.Contains(sent, "- マージ・Issue の close・デプロイはしない。\n") {
		t.Errorf("通常マージを許す条件になっていない:\n%s", sent)
	}
	w := newEnv(t, taskenv.AllWorking)
	g := w.Get(t, w.Must(t, "dispatch_task", w.Task(`"skill":"pr-flow","pr":9,"head":"`+hexSHA+`","comment":"--merge"`))["queue_id"].(string))
	if g["head"] != hexSHA {
		t.Errorf("queue_get の head = %v", g["head"])
	}
}

// (b) --merge なのに head が無い（省略・null）: invalid_args（field: head）。omp に送らず、キューにも入れない。
func TestPRFlowMergeWithoutHeadRejected(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	for _, extra := range []string{
		`"skill":"pr-flow","pr":9,"comment":"--merge"`,
		`"skill":"pr-flow","pr":9,"head":null,"comment":"--fix --post-comments --merge"`,
	} {
		_, err := e.Call(t, "dispatch_task", e.Task(extra))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "head" {
			t.Errorf("%s: field = %v", extra, d["field"])
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
}

// (c) head が 40 桁の小文字 hex でない（短い・長い・hex 以外・大文字・空・前後の空白）: --merge の有無によらず invalid_args（field: head）。送らない。
func TestPRFlowInvalidHeadRejected(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	bad := []string{
		"abc1234", hexSHA[:39], hexSHA + "0", strings.Repeat("g", 40), strings.Repeat("z", 40),
		strings.ToUpper(hexSHA), "", " " + hexSHA, hexSHA + "\n", "--merge",
	}
	for _, head := range bad {
		for _, comment := range []string{"--merge", "--fix", ""} {
			extra := `"skill":"pr-flow","pr":9,"head":` + quote(head) + `,"comment":` + quote(comment)
			_, err := e.Call(t, "dispatch_task", e.Task(extra))
			if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "head" {
				t.Errorf("head %q・comment %q: field = %v", head, comment, d["field"])
			}
		}
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送信 %d 件・一覧 %d 件", e.Rec.Total(), len(e.List(t)))
	}
}

// --merge が無いとき、head があれば --head <sha> として渡す（マージは許さない）。無くても受け付ける。
func TestPRFlowHeadWithoutMergePassedThrough(t *testing.T) {
	cmd, profile := queued(t, `"skill":"pr-flow","pr":4,"head":"`+hexSHA+`","comment":"--fix"`)
	if cmd != "/pr-flow #4 --fix --head "+hexSHA || profile != "pr-flow" {
		t.Errorf("command = %q, profile = %q", cmd, profile)
	}
	if cmd, profile = queued(t, `"skill":"pr-flow","pr":4`); cmd != "/pr-flow #4" || profile != "pr-flow" {
		t.Errorf("command = %q, profile = %q", cmd, profile)
	}
}

// (d) --merge が無いときは、head があってもマージ禁止のまま（共通のマージ禁止が残り、マージを許す文が無い）。
func TestPRFlowHeadWithoutMergeStaysForbidden(t *testing.T) {
	for _, comment := range []string{"", "--fix --post-comments", `--fix\n--merge`, "--mergeしない"} {
		e := newEnv(t, taskenv.AllFree())
		extra := `"skill":"pr-flow","pr":4,"head":"` + hexSHA + `"`
		if comment != "" {
			extra += `,"comment":"` + comment + `"`
		}
		e.Must(t, "dispatch_task", e.Task(extra))
		sent := e.Rec.Last().Text
		if !strings.Contains(sent, "- マージ・Issue の close・デプロイはしない。\n") || !strings.Contains(sent, "この PR をマージしない") {
			t.Errorf("comment %q: マージ禁止が付いていない:\n%s", comment, sent)
		}
		for _, allowed := range []string{"通常のマージコミット", "gh pr merge --merge", "マージしてよい"} {
			if strings.Contains(sent, allowed) {
				t.Errorf("comment %q: --merge が無いのにマージを許す文 %q がある:\n%s", comment, allowed, sent)
			}
		}
	}
}

// head は merge-closeout と pr-flow だけ。ほかの skill に付けると、今までどおり invalid_args。
func TestHeadOnOtherSkillsStillInvalid(t *testing.T) {
	e := newEnv(t, taskenv.AllFree())
	for _, extra := range []string{`"skill":"issue-sweep","issues":[1]`, `"skill":"pr-batch","prs":[1]`, `"skill":"merge-sweep","prs":[1]`, `"skill":"code-review"`} {
		_, err := e.Call(t, "dispatch_task", e.Task(extra+`,"head":"`+hexSHA+`"`))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "head" {
			t.Errorf("%s: field = %v", extra, d["field"])
		}
	}
}
