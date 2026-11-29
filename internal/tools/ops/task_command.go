package ops

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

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
	case skill == "issue-sweep":
		return profileSweep, nil
	case skill == "bug-fix-wt":
		return profileFix, nil
	case skill == "merge-closeout":
		return config.MergeProfile, nil
	case slices.Contains(investigateSkills, skill):
		return profileInvestigate, nil
	}
	return "", toolkit.InvalidArg("skill")
}

// rejectMergeOnly は merge-closeout 以外の skill に pr・head・close（空文字以外）・yes（true）が付いていたら invalid_args にする。
func rejectMergeOnly(a *taskArgs) error {
	switch {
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
// command は /<skill> に Issue 番号・comment の先頭のフラグ・--base <base> を並べたもの。
func (e *env) buildIssues(a *taskArgs, en *queue.Entry) error {
	if err := rejectMergeOnly(a); err != nil {
		return err
	}
	if len(a.Issues) > maxTaskIssues || (len(a.Issues) == 0 && en.Profile != profileInvestigate) {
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
	flags := leadingFlags(deref(a.Comment))
	parts := append([]string{"/" + en.Skill}, tags...)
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
// command は /merge-closeout <pr> --head <sha> [--close "#N #M"] [--yes]（これはスキルの呼び出しで、サーバーが勝手に足すのではない）。
func (e *env) buildMerge(a *taskArgs, en *queue.Entry) error {
	switch {
	case len(a.Issues) > 0:
		return toolkit.InvalidArg("issues")
	case en.Base != "":
		return toolkit.InvalidArg("base")
	case a.PR == nil || *a.PR < 1:
		return toolkit.InvalidArg("pr")
	case a.Head == nil || !headRE.MatchString(*a.Head):
		return toolkit.InvalidArg("head") // 40 桁の完全 SHA だけ。短い SHA は受け付けない
	}
	en.PR, en.Head = *a.PR, *a.Head
	parts := []string{mergeCommand, strconv.Itoa(en.PR), "--head", en.Head}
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

// baseFlagRE は単語として現れる --base / --base=（前後が英数字・_・- でない。--baseline や --base-dir には当たらない）。
var baseFlagRE = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])--base(?:$|[^A-Za-z0-9_-])`)

// rejectBaseInComment は comment のどこかに --base（--base=）があれば invalid_args（field=comment）にする。
// ベースは base 引数だけで渡す（command に付く --base と二重にならない）。
func rejectBaseInComment(comment string) error {
	if baseFlagRE.MatchString(comment) {
		return toolkit.InvalidArg("comment")
	}
	return nil
}

// leadingFlags は comment の先頭に並んだ値なしのフラグ（--single-pr など）を、maxCommentFlags 個まで取り出す。
// フラグは「--」＋小文字英数字とハイフンで、直後が行末・空白・ASCII 以外の字のときだけ（--a=b や --a_b は止まる）。
// 取り出したフラグも comment 全文も、そのまま末尾の条件に残る。
func leadingFlags(comment string) []string {
	var flags []string
	rest := comment
	for len(flags) < maxCommentFlags {
		m := flagRE.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		end := m[3]
		if r, _ := utf8.DecodeRuneInString(rest[end:]); end < len(rest) && !unicode.IsSpace(r) && r < utf8.RuneSelf {
			break
		}
		flags = append(flags, rest[m[2]:end])
		rest = rest[end:]
	}
	return flags
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
