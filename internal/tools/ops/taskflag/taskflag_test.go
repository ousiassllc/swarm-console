package taskflag_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/tools/ops/taskflag"
)

// PRFlow は comment の 1 行目が旗だけでできているときだけ旗を読む。1 語でも違えば旗を 1 つも読まない。
// 語の区切りは半角スペースとタブだけ（全角スペースは区切りにしない）。
func TestPRFlow(t *testing.T) {
	sha := strings.Repeat("a", 40)
	other := strings.Repeat("b", 40)
	cases := []struct {
		name      string
		comment   string
		wantFlags []string
		wantHead  string
	}{
		{"空", "", nil, ""},
		{"--fix", "--fix", []string{"--fix"}, ""},
		{"--post-comments", "--post-comments", []string{"--post-comments"}, ""},
		{"--merge", "--merge", []string{"--merge"}, ""},
		{"書いた順によらず固定の順", "--merge --post-comments --fix", []string{"--fix", "--post-comments", "--merge"}, ""},
		{"重複は 1 つ", "--fix --fix --merge --fix", []string{"--fix", "--merge"}, ""},
		{"--head だけ", "--head " + sha, nil, sha},
		{"--head と旗", "--merge --head " + sha + " --fix", []string{"--fix", "--merge"}, sha},
		{"--head の値が 39 桁", "--head " + sha[1:], nil, ""},
		{"--head の値が大文字", "--head " + strings.ToUpper(sha), nil, ""},
		{"--head の値が無い", "--merge --head", nil, ""},
		{"--head の値が SHA でないと旗も読まない", "--fix --merge --head abc", nil, ""},
		{"--head が 2 回", "--merge --head " + sha + " --head " + other, nil, ""},
		{"連続した半角スペース", "--fix   --merge", []string{"--fix", "--merge"}, ""},
		{"前後の半角スペース", "  --fix --merge  ", []string{"--fix", "--merge"}, ""},
		{"タブ区切り", "--fix\t--merge", []string{"--fix", "--merge"}, ""},
		{"全角スペース区切りは旗にしない", "--fix\u3000--merge", nil, ""},
		{"全角スペースを挟んだ --head", "--merge --head\u3000" + sha, nil, ""},
		{"全角スペースが前にあると旗にしない", "\u3000--merge", nil, ""},
		{"全角スペースが後ろにあると旗にしない", "--merge\u3000", nil, ""},
		{"行末の CR は行の一部ではない", "--fix --merge\r\n補足", []string{"--fix", "--merge"}, ""},
		{"2 行目の旗は見ない", "--fix\n--merge", []string{"--fix"}, ""},
		{"1 行目が文なら 2 行目の旗も読まない", "よろしく\n--merge", nil, ""},
		{"1 行目が空なら旗なし", "\n--merge", nil, ""},
		{"知らない旗が混ざる", "--foo --fix", nil, ""},
		{"旗のあとに文が続く", "--fix 直したら --merge", nil, ""},
		{"旗の直後が日本語", "--fix --mergeしない", nil, ""},
		{"旗の直後が句点", "--merge。", nil, ""},
		{"=つきの値", "--merge=true", nil, ""},
		{"似た旗", "--merge-all --Merge", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			flags, head := taskflag.PRFlow(c.comment)
			if !slices.Equal(flags, c.wantFlags) || head != c.wantHead {
				t.Errorf("PRFlow(%q) = %q, %q; want %q, %q", c.comment, flags, head, c.wantFlags, c.wantHead)
			}
		})
	}
}
