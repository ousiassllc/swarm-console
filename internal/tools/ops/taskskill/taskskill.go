// Package taskskill は dispatch_task が受け付ける skill と、その profile の対応を、1 つの表で持つ（constraints.md。Issue #212）。
// tools/list の skill の enum（Names）と受付の判定（Profile）は、どちらもこの表から作る。片方だけ足して食い違わない。
// pr-merge・merge-chain などここに無い名前は受け付けない。
package taskskill

import (
	"strings"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/queue/requestkey"
)

// 組み込みの profile 名。merge・pr-batch・merge-sweep は profiles.default.toml の組み込みの定義（config）。
const (
	ProfileSweep       = "sweep"
	ProfileFix         = "fix"
	ProfileInvestigate = "investigate"
)

// MergeCloseout・PRBatch・MergeSweep・RefineSweep・PRFlow・BugFixWT・Impl・ResolveConflicts は skill ごとに command・引数の形が違うもの。
const (
	PRFlow           = "pr-flow"
	MergeCloseout    = "merge-closeout"
	PRBatch          = "pr-batch"
	MergeSweep       = "merge-sweep"
	RefineSweep      = "refine-sweep"
	BugFixWT         = requestkey.BugFixWT
	Impl             = requestkey.Impl
	ResolveConflicts = "resolve-conflicts"
)

var table = []struct{ skill, profile string }{
	{"issue-sweep", ProfileSweep}, {RefineSweep, ProfileSweep},
	{BugFixWT, ProfileFix}, {Impl, ProfileFix}, {ResolveConflicts, ProfileFix},
	{MergeCloseout, config.MergeProfile}, {PRBatch, config.PRBatchProfile}, {MergeSweep, config.MergeSweepProfile},
	{PRFlow, config.PRFlowProfile}, // --merge が付いた依頼は profile だけ pr-flow-merge に変わる（taskcmd の buildPRFlow）
	{"code-review", ProfileInvestigate}, {"code-review-en", ProfileInvestigate}, {"code-review-git", ProfileInvestigate}, {"code-review-git-en", ProfileInvestigate},
	{"doc-drift", ProfileInvestigate}, {"doc-drift-en", ProfileInvestigate}, {"doc-drift-git", ProfileInvestigate}, {"doc-drift-git-en", ProfileInvestigate},
	{"spec-audit", ProfileInvestigate}, {"spec-audit-en", ProfileInvestigate}, {"spec-audit-git", ProfileInvestigate},
	{"atomic-review", ProfileInvestigate}, {"halt-review", ProfileInvestigate}, {"halt-review-en", ProfileInvestigate},
	{"design-review", ProfileInvestigate}, {"design-review-en", ProfileInvestigate},
}

// Names は受け付ける skill の名前（表の順）。tools/list の dispatch_task の skill の enum になる。
func Names() []string {
	names := make([]string, len(table))
	for i, s := range table {
		names[i] = s.skill
	}
	return names
}

// Profile は skill の profile。受け付けない skill は ok=false。
func Profile(skill string) (profile string, ok bool) {
	for _, s := range table {
		if s.skill == skill {
			return s.profile, true
		}
	}
	return "", false
}

// CommentOnlyNote は、issues が無く comment に内容がある bug-fix-wt（Issue #240）・impl（Issue #254）のとき、task の後ろに足す文を返す。ほかは ""。
// comment 本文は command に入れず、条件（extra_rules）で渡す。引数なしの bug-fix-wt・impl スキルはユーザーへのヒアリングを始めるので、内容の場所を書く。
func CommentOnlyNote(skill string, issues []int, comment string) string {
	if len(issues) > 0 || strings.TrimSpace(comment) == "" {
		return ""
	}
	switch skill {
	case BugFixWT:
		return "対象の Issue は無い。直す内容は、下の「条件」の末尾に書いてある。それをバグ報告として扱い、症状のヒアリングから始めない。"
	case Impl:
		return "対象の Issue は無い。実装する内容は、下の「条件」の末尾に書いてある。それを要件として扱い、要件のヒアリングから始めない。"
	}
	return ""
}
