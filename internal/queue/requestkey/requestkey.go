// Package requestkey は dispatch_task の依頼の重複判定の鍵を作る。
package requestkey

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// BugFixWT・Impl は、issues が無いとき comment で依頼を見分ける skill（Issue #240・#254）。
const (
	BugFixWT = "bug-fix-wt"
	Impl     = "impl"
)

// Of は重複判定の鍵。repo + skill + （pr があれば pr、prs があれば prs、なければ issues を順序なしで正規化）。repo は大文字小文字を区別しない（GitHub と同じ）。
// issues の無い bug-fix-wt・impl（pr・prs も無い）は、直す・実装する内容が comment なので comment のハッシュで見分ける（commentHash）。ほかは comment を見ない。
func Of(repo, skill string, issues []int, pr int, prs []int, comment string) string {
	var target string
	switch {
	case pr != 0:
		target = "pr:" + strconv.Itoa(pr)
	case len(prs) > 0:
		target = "prs:" + joinSorted(prs)
	case len(issues) == 0 && (skill == BugFixWT || skill == Impl):
		target = "comment:" + commentHash(comment)
	default:
		target = "issues:" + joinSorted(issues)
	}
	return strings.ToLower(repo) + "\x00" + skill + "\x00" + target
}

// commentHash は comment の各行の前後の空白を落として空行を捨て、改行でつないだものの SHA-256（16 進）。前後の空白・空行だけの違いは同じ依頼。
func commentHash(comment string) string {
	var lines []string
	for line := range strings.SplitSeq(comment, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func joinSorted(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range slices.Sorted(slices.Values(nums)) {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}
