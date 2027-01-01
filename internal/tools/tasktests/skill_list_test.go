package tasktests_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// dispatchTaskSkillEnum は tools/list に出る dispatch_task の inputSchema の skill の enum。
func dispatchTaskSkillEnum(t *testing.T, e *taskenv.Env) []string {
	t.Helper()
	tool, ok := e.Tools.Lookup(toolkit.EndpointOps, "dispatch_task")
	if !ok {
		t.Fatal("dispatch_task が /ops にありません")
	}
	schema, _ := tool.Schema.(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	skill, _ := props["skill"].(map[string]any)
	names, ok := skill["enum"].([]string)
	if !ok || len(names) == 0 {
		t.Fatalf("skill に enum がありません: %v", skill)
	}
	return names
}

// skillArgs は skill を 1 件頼む引数（PR を渡す skill と impl は形が違う）。n で重複の鍵（番号）を変える。
func skillArgs(skill string, n int) string {
	switch skill {
	case "pr-flow", "resolve-conflicts":
		return `"skill":"` + skill + `","pr":` + strconv.Itoa(n)
	case "impl":
		return `"skill":"impl","comment":"実装 ` + strconv.Itoa(n) + `"`
	case "merge-closeout":
		return `"skill":"merge-closeout","pr":` + strconv.Itoa(n) + `,"head":"` + strings.Repeat("a", 40) + `"`
	case "pr-batch", "merge-sweep":
		return `"skill":"` + skill + `","prs":[` + strconv.Itoa(n) + `]`
	}
	return `"skill":"` + skill + `","issues":[` + strconv.Itoa(n) + `]`
}

// Issue #212: tools/list の skill の enum と、dispatch_task が実際に受け付ける skill が一致する（片方だけ足して食い違わない）。
// enum の全部を受け付け、enum に無い名前（前回はじかれた 10 個を含め、載せるべきものを載せ忘れていない）は受け付けない。
func TestToolsListSkillEnumMatchesAcceptedSkills(t *testing.T) {
	enum := dispatchTaskSkillEnum(t, taskenv.NewEnv(t, taskenv.AllWorking))
	// 受け付けるはずの 25 個（README・API 仕様の一覧）。enum が過不足なく同じ。
	want := []string{
		"issue-sweep", "refine-sweep", "bug-fix-wt", "impl", "resolve-conflicts", "merge-closeout", "pr-batch", "merge-sweep", "pr-flow",
		"code-review", "code-review-en", "code-review-git", "code-review-git-en",
		"doc-drift", "doc-drift-en", "doc-drift-git", "doc-drift-git-en",
		"spec-audit", "spec-audit-en", "spec-audit-git",
		"atomic-review", "halt-review", "halt-review-en", "design-review", "design-review-en",
	}
	if len(want) != 25 || !slices.Equal(slices.Sorted(slices.Values(enum)), slices.Sorted(slices.Values(want))) {
		t.Errorf("enum = %v\\nwant %v", enum, want)
	}
	// 前回 Nefos Base が見落とした 10 個。
	for _, s := range []string{"code-review-en", "code-review-git", "code-review-git-en", "doc-drift-git", "doc-drift-git-en", "spec-audit-git", "halt-review-en", "design-review-en", "doc-drift-en", "spec-audit-en"} {
		if !slices.Contains(enum, s) {
			t.Errorf("enum に %s がありません", s)
		}
	}

	e := taskenv.NewEnv(t, taskenv.AllWorking) // 空きが無いので、受け付けた依頼は順番待ちに入る（ペインへは何も送らない）
	accepted := map[string]bool{}
	probe := append(slices.Clone(enum), "pr-merge", "merge-chain", "unknown-skill", "Issue-Sweep", "code-review-x", "atomic-review-en", "spec-audit-git-en", "")
	for i, skill := range probe {
		_, err := e.Call(t, "dispatch_task", e.Task(skillArgs(skill, i+1)))
		if err == nil {
			accepted[skill] = true
			continue
		}
		if ae := apperr.As(err); ae.Code != apperr.InvalidArgs || ae.Details["field"] != "skill" {
			t.Errorf("%q: 想定外のエラー %v", skill, err)
		}
	}
	for _, skill := range probe {
		if inEnum := slices.Contains(enum, skill); accepted[skill] != inEnum {
			t.Errorf("%q: 受け付ける = %v, enum にある = %v（一覧と受付がずれている）", skill, accepted[skill], inEnum)
		}
	}
}
