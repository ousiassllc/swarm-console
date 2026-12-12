package ops

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/ops/taskflag"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// マージを頼むスキル（profile=merge）。merge-closeout は 1 本の PR、pr-batch は開いている PR をまとめて（Issue #202）。
const (
	skillMergeCloseout = "merge-closeout"
	skillPRBatch       = "pr-batch"
	skillRefineSweep   = queue.SkillRefineSweep
)

// maxTaskPRs は pr-batch の prs の上限。
const maxTaskPRs = 20

// investigateSkills は profile=investigate になる skill（これだけ。constraints.md）。
var investigateSkills = []string{
	"code-review", "code-review-en", "code-review-git", "code-review-git-en",
	"doc-drift", "doc-drift-en", "doc-drift-git", "doc-drift-git-en",
	"spec-audit", "spec-audit-en", "spec-audit-git",
	"atomic-review", "halt-review", "halt-review-en", "design-review", "design-review-en",
}

// profileForSkill は skill から profile を決める。未知の skill と pr-merge・merge-chain は invalid_args（勝手に merge にしない）。
func profileForSkill(skill string) (string, error) {
	switch {
	case skill == queue.SkillIssueSweep || skill == skillRefineSweep:
		return profileSweep, nil
	case skill == "bug-fix-wt":
		return profileFix, nil
	case skill == skillMergeCloseout || skill == skillPRBatch:
		return config.MergeProfile, nil
	case slices.Contains(investigateSkills, skill):
		return profileInvestigate, nil
	}
	return "", toolkit.InvalidArg("skill")
}

// rejectMergeOnly は merge-closeout 以外の skill に pr・head・close（空文字以外）・yes（true）、pr-batch 以外の skill に prs が付いていたら invalid_args にする。
func rejectMergeOnly(a *taskArgs) error {
	switch {
	case a.PRs != nil:
		return toolkit.InvalidArg("prs")
	case a.PR != nil:
		return toolkit.InvalidArg("pr")
	case a.Head != nil:
		return toolkit.InvalidArg("head")
	case a.Close != nil && *a.Close != "":
		return toolkit.InvalidArg("close")
	case a.Yes != nil && *a.Yes:
		return toolkit.InvalidArg("yes")
	}
	return nil
}

// buildIssues は sweep・fix・investigate の command・task を組む。
// command は slash（/<skill>。plugin_dir があれば /<name>:<skill>）に Issue 番号・comment の先頭のフラグ・--base <base> を並べたもの。
// refine-sweep はリポジトリ全体なので issues は省略できる（付けてもよい。Issue #202）。
func (e *env) buildIssues(a *taskArgs, en *queue.Entry, slash string) error {
	if err := rejectMergeOnly(a); err != nil {
		return err
	}
	if len(a.Issues) > maxTaskIssues || (len(a.Issues) == 0 && en.Profile != profileInvestigate && en.Skill != skillRefineSweep) {
		return toolkit.InvalidArg("issues")
	}
	seen := map[int]bool{}
	tags := make([]string, len(a.Issues))
	for i, n := range a.Issues {
		if n < 1 || seen[n] {
			return toolkit.InvalidArg("issues")
		}
		seen[n] = true
		tags[i] = "#" + strconv.Itoa(n)
	}
	en.Issues = slices.Clone(a.Issues)
	flags := taskflag.Leading(deref(a.Comment))
	parts := append([]string{slash}, tags...)
	parts = append(parts, flags...)
	if en.Base != "" {
		parts = append(parts, "--base", en.Base)
	}
	en.Command = strings.Join(parts, " ")
	target := "リポジトリ " + en.Repo
	if len(tags) > 0 {
		target = en.Repo + " の " + strings.Join(tags, " ")
	}
	en.Task = target + " を " + en.Skill + " で扱う"
	if en.Base != "" {
		en.Task += "（ベース " + en.Base + "）"
	}
	en.Task += "。"
	return nil
}

// buildMerge は skill=merge-closeout の command・task を組む。
// command は /merge-closeout（plugin_dir があれば /<name>:merge-closeout）<pr> --head <sha> [--close "#N #M"] [--yes]（これはスキルの呼び出しで、サーバーが勝手に足すのではない）。
func (e *env) buildMerge(a *taskArgs, en *queue.Entry, slash string) error {
	switch {
	case len(a.Issues) > 0:
		return toolkit.InvalidArg("issues")
	case a.PRs != nil:
		return toolkit.InvalidArg("prs")
	case en.Base != "":
		return toolkit.InvalidArg("base")
	case a.PR == nil || *a.PR < 1:
		return toolkit.InvalidArg("pr")
	case a.Head == nil || !headRE.MatchString(*a.Head):
		return toolkit.InvalidArg("head") // 40 桁の完全 SHA だけ。短い SHA は受け付けない
	}
	en.PR, en.Head = *a.PR, *a.Head
	parts := []string{slash, strconv.Itoa(en.PR), "--head", en.Head}
	if a.Close != nil && *a.Close != "" {
		if !closeRE.MatchString(*a.Close) {
			return toolkit.InvalidArg("close")
		}
		parts = append(parts, "--close", strconv.Quote(strings.Join(strings.Fields(*a.Close), " ")))
	}
	if a.Yes != nil && *a.Yes {
		parts = append(parts, "--yes")
	}
	en.Command = strings.Join(parts, " ")
	en.Task = fmt.Sprintf("%s の PR #%d をマージする。", en.Repo, en.PR)
	return nil
}

// buildPRBatch は skill=pr-batch の command・task を組む（Issue #202）。PR は issues ではなく prs で渡す（1〜20 個・重複なし）。
// command は /pr-batch（plugin_dir があれば /<name>:pr-batch）#<pr>… [--review <fix|ai>] [--max-fix <N>] [--base <base>]。
// --review・--max-fix は comment の先頭に並べた値つきの旗から写す（comment 全文もそのまま末尾の条件に残る）。
func (e *env) buildPRBatch(a *taskArgs, en *queue.Entry, slash string) error {
	switch {
	case len(a.Issues) > 0:
		return toolkit.InvalidArg("issues")
	case a.PR != nil:
		return toolkit.InvalidArg("pr")
	case a.Head != nil:
		return toolkit.InvalidArg("head")
	case a.Close != nil && *a.Close != "":
		return toolkit.InvalidArg("close")
	case a.Yes != nil && *a.Yes:
		return toolkit.InvalidArg("yes")
	case len(a.PRs) == 0 || len(a.PRs) > maxTaskPRs:
		return toolkit.InvalidArg("prs")
	}
	seen := map[int]bool{}
	tags := make([]string, len(a.PRs))
	for i, n := range a.PRs {
		if n < 1 || seen[n] {
			return toolkit.InvalidArg("prs")
		}
		seen[n] = true
		tags[i] = "#" + strconv.Itoa(n)
	}
	flags, ok := taskflag.PRBatch(deref(a.Comment))
	if !ok {
		return toolkit.InvalidArg("comment")
	}
	en.PRs = slices.Clone(a.PRs)
	parts := append([]string{slash}, tags...)
	parts = append(parts, flags...)
	if en.Base != "" {
		parts = append(parts, "--base", en.Base)
	}
	en.Command = strings.Join(parts, " ")
	en.Task = en.Repo + " の PR " + strings.Join(tags, " ") + " を pr-batch でマージまで進める"
	if en.Base != "" {
		en.Task += "（ベース " + en.Base + "）"
	}
	en.Task += "。"
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
