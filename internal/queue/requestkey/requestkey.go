// Package requestkey は dispatch_task の依頼の重複判定の鍵を作る。
package requestkey

import (
	"slices"
	"strconv"
	"strings"
)

// Of は重複判定の鍵。repo + skill + （pr があれば pr、prs があれば prs、なければ issues を順序なしで正規化）。repo は大文字小文字を区別しない（GitHub と同じ）。
func Of(repo, skill string, issues []int, pr int, prs []int) string {
	target := "issues:" + joinSorted(issues)
	if pr != 0 {
		target = "pr:" + strconv.Itoa(pr)
	} else if len(prs) > 0 {
		target = "prs:" + joinSorted(prs)
	}
	return strings.ToLower(repo) + "\x00" + skill + "\x00" + target
}

func joinSorted(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range slices.Sorted(slices.Values(nums)) {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}
