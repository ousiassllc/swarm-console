// Package taskskill は dispatch_task が受け付ける skill と、その profile の対応を、1 つの表で持つ（constraints.md。Issue #212）。
// tools/list の skill の enum（Names）と受付の判定（Profile）は、どちらもこの表から作る。片方だけ足して食い違わない。
// pr-merge・merge-chain などここに無い名前は受け付けない。
package taskskill

import "github.com/ousiassllc/swarm-console/internal/config"

// 組み込みの profile 名。merge・pr-batch・merge-sweep は profiles.default.toml の組み込みの定義（config）。
const (
	ProfileSweep       = "sweep"
	ProfileFix         = "fix"
	ProfileInvestigate = "investigate"
)

// MergeCloseout・PRBatch・MergeSweep・RefineSweep・PRFlow は skill ごとに command・引数の形が違うもの。
const (
	PRFlow        = "pr-flow"
	MergeCloseout = "merge-closeout"
	PRBatch       = "pr-batch"
	MergeSweep    = "merge-sweep"
	RefineSweep   = "refine-sweep"
)

var table = []struct{ skill, profile string }{
	{"issue-sweep", ProfileSweep}, {RefineSweep, ProfileSweep},
	{"bug-fix-wt", ProfileFix},
	{MergeCloseout, config.MergeProfile}, {PRBatch, config.PRBatchProfile}, {MergeSweep, config.MergeSweepProfile},
	{PRFlow, config.PRFlowProfile}, // --merge が付いた依頼は profile だけ pr-flow-merge に変わる（task_command.go の buildPRFlow）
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
