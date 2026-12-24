package ops

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/ops/taskflag"
	"github.com/ousiassllc/swarm-console/internal/tools/ops/taskskill"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// maxTaskPRs は pr-batch・merge-sweep の prs の上限。
const maxTaskPRs = 20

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

// buildIssues は sweep・fix・investigate の command・task を組む（issues の省略は調査系・refine-sweep（Issue #202）と taskskill.CommentOnlyNote）。
// command は slash（/<skill>。plugin_dir があれば /<name>:<skill>）に Issue 番号・comment の先頭のフラグ・--base <base> を並べたもの。
func (e *env) buildIssues(a *taskArgs, en *queue.Entry, slash string) error {
	if err := rejectMergeOnly(a); err != nil {
		return err
	}
	note := taskskill.CommentOnlyNote(en.Skill, a.Issues, deref(a.Comment))
	if len(a.Issues) > maxTaskIssues || (len(a.Issues) == 0 && note == "" && en.Profile != taskskill.ProfileInvestigate && en.Skill != taskskill.RefineSweep) {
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
	en.Task += "。" + note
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
	case a.Head == nil || !taskflag.HeadRE.MatchString(*a.Head):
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

// buildPRFlow は skill=pr-flow の command・task・profile を組む（Issue #224）。対象は pr（PR 番号 1 つ）だけ。
// issues・prs・close・yes・base は付けられない（invalid_args）。head は --merge のとき必須（40 桁の小文字 hex。無い・形違いは invalid_args）で、--merge が無くても付いていれば形を確かめて渡す。
// command は /pr-flow（plugin_dir があれば /<name>:pr-flow）#<pr> [--fix] [--post-comments] [--merge] [--head <sha>]。
// 旗は comment の 1 行目が旗（--fix・--post-comments・--merge・--head <sha>）だけでできているときだけ写す（旗のあとに文が続く 1 行目は旗として読まず、--merge も効かない）。
// 1 行目の --head <sha> がある場合は head 引数と同じでなければ invalid_args（field: head。head 引数が無いときも）。
// 1 行目の語は半角スペース・タブだけで区切る（全角スペースは区切りにしない）。
// --merge が付いたときだけ profile を pr-flow-merge（通常マージを許す）にする。付いていなければ pr-flow（マージ禁止のまま）。
func (e *env) buildPRFlow(a *taskArgs, en *queue.Entry, slash string) error {
	for _, f := range []struct {
		field string
		set   bool
	}{
		{"issues", len(a.Issues) > 0}, {"prs", a.PRs != nil},
		{"close", a.Close != nil && *a.Close != ""}, {"yes", a.Yes != nil && *a.Yes}, {"base", en.Base != ""},
	} {
		if f.set {
			return toolkit.InvalidArg(f.field)
		}
	}
	if a.PR == nil || *a.PR < 1 {
		return toolkit.InvalidArg("pr")
	}
	en.PR = *a.PR
	flags, commentHead := taskflag.PRFlow(deref(a.Comment))
	if commentHead != "" && (a.Head == nil || *a.Head != commentHead) { // 1 行目の --head は head 引数と同じ値で渡す（head 引数が無いと黙って捨てることになるので断る）
		return toolkit.InvalidArg("head")
	}
	merge := slices.Contains(flags, taskflag.FlagMerge)
	if a.Head != nil || merge { // --merge には 40 桁の完全 SHA の head が必須。無くても付いていれば形を確かめて --head で渡す（omp には送らず断る）
		if a.Head == nil || !taskflag.HeadRE.MatchString(*a.Head) {
			return toolkit.InvalidArg("head")
		}
		en.Head = *a.Head
		flags = append(flags, "--head", en.Head)
	}
	if merge {
		if en.Profile = config.PRFlowMergeProfile; e.Profiles.Profiles[en.Profile].Name == "" {
			return toolkit.InvalidArg("skill")
		}
	}
	en.Command = strings.Join(append([]string{slash, "#" + strconv.Itoa(en.PR)}, flags...), " ")
	en.Task = fmt.Sprintf("%s の PR #%d を pr-flow で扱う", en.Repo, en.PR)
	if len(flags) > 0 {
		en.Task += "（" + strings.Join(flags, " ") + "）"
	}
	en.Task += "。"
	return nil
}

// buildPRs は skill=pr-batch・merge-sweep の command・task を組む（Issue #202・#216）。PR は issues ではなく prs で渡す（1〜20 個・重複なし）。
// command は /<skill>（plugin_dir があれば /<name>:<skill>）#<pr>… [旗…] [--base <base>]。
// 旗は pr-batch だけ：--review <fix|ai>・--max-fix <N> を comment の先頭に並べた値つきの旗から写す（comment 全文もそのまま末尾の条件に残る）。merge-sweep は写さない。
func (e *env) buildPRs(a *taskArgs, en *queue.Entry, slash string) error {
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
	var flags []string
	what := " を merge-sweep で1本の PR にまとめる"
	if en.Skill == taskskill.PRBatch {
		var ok bool
		if flags, ok = taskflag.PRBatch(deref(a.Comment)); !ok {
			return toolkit.InvalidArg("comment")
		}
		what = " を pr-batch でマージまで進める"
	}
	en.PRs = slices.Clone(a.PRs)
	parts := append([]string{slash}, tags...)
	parts = append(parts, flags...)
	if en.Base != "" {
		parts = append(parts, "--base", en.Base)
	}
	en.Command = strings.Join(parts, " ")
	en.Task = en.Repo + " の PR " + strings.Join(tags, " ") + what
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
