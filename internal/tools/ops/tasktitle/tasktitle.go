// Package tasktitle は dispatch_task の title の既定（{リポ名} {skill} {PR #n または #issues}）を組む、文字列だけの部品を持つ。
package tasktitle

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/config"
)

// Default は {リポ名} {skill} {PR #n または #issues}。title の上限（config.MaxTitleRunes 字）に収まらなければ、
// 入らない後ろの Issue を「他 N 件」にまとめる。それでも収まらない（リポ名が長い）ときは上限で切る（渡していない title で断らない）。
// pr は 0 なら付けない。
func Default(repo, skill string, pr int, issues, prs []int) string {
	_, name, _ := strings.Cut(repo, "/")
	parts := []string{name, skill}
	if pr != 0 {
		parts = append(parts, "PR #"+strconv.Itoa(pr))
	}
	head := len(parts)
	for _, n := range issues {
		parts = append(parts, "#"+strconv.Itoa(n))
	}
	for _, n := range prs {
		parts = append(parts, "PR #"+strconv.Itoa(n))
	}
	for k := len(parts); k >= head; k-- {
		title := strings.Join(parts[:k], " ")
		if k < len(parts) {
			title += " 他 " + strconv.Itoa(len(parts)-k) + " 件"
		}
		if utf8.RuneCountInString(title) <= config.MaxTitleRunes {
			return title
		}
	}
	r := []rune(strings.Join(parts[:head], " "))
	return strings.TrimSpace(string(r[:min(len(r), config.MaxTitleRunes)]))
}
