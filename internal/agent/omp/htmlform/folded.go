package htmlform

import (
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// lastFolded は at の行より上の、最後の閉じた質問の行の次の位置（無ければ 0）。
func lastFolded(rows []string, at int) int {
	for i := at - 1; i >= 0; i-- {
		if inlineFoldedRE.MatchString(rows[i]) {
			return i + 1
		}
	}
	return 0
}

// foldedQuestions は開いている質問の選択肢（open）の外にある、閉じた質問の行。
func foldedQuestions(rows []string, open inlineSpan) []agent.FoldedQuestion {
	var out []agent.FoldedQuestion
	for i := 0; i < len(rows); i++ {
		if i >= open.start && i < open.end {
			continue
		}
		m := inlineFoldedRE.FindStringSubmatch(rows[i])
		if m == nil {
			continue
		}
		text, end := foldedText(rows, i)
		i = end - 1
		out = append(out, agent.FoldedQuestion{Text: text, Answered: m[1] == "✓"})
	}
	return out
}

// foldedText は at の行から始まる閉じた質問の文（字下げ 2 字の続きの行をつなぐ）と、その次の行の位置。
func foldedText(rows []string, at int) (text string, end int) {
	parts := []string{inlineFoldedRE.FindStringSubmatch(rows[at])[2]}
	for end = at + 1; end < len(rows); end++ {
		r := rows[end]
		if !strings.HasPrefix(r, "  ") || strings.HasPrefix(r, "   ") || strings.TrimSpace(r) == "" {
			break
		}
		parts = append(parts, strings.TrimSpace(r))
	}
	return JoinWrapped(parts...), end
}
