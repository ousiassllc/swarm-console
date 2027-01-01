package codex

import (
	"regexp"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

var _ agent.InputReader = (*adapter)(nil)

// pasteMarkRE は長い貼り付けが入力欄に載るときの印（`[Pasted Content 1234 chars]`）。実画面では未確認（codex の既知の表示から）。
var pasteMarkRE = regexp.MustCompile(`\[Pasted Content \d+ chars`)

// InputText は入力欄（最後の `› ` の行と、その続きの行）の文字。下の案内（空行で区切られた最後のまとまり）は含めない。
func (a *adapter) InputText(s agent.Screen) (text string, pasted bool) {
	lines := agent.TrimScreen(s.Lines)
	i := a.inputIndex(lines)
	if i < 0 {
		return "", false
	}
	end := len(lines)
	for j := len(lines) - 1; j > i; j-- {
		if lines[j] == "" {
			end = j
			break
		}
	}
	text = strings.Join(strings.Fields(strings.Replace(strings.Join(lines[i:end], " "), "›", "", 1)), " ")
	return text, pasteMarkRE.MatchString(text)
}
