package claude

import (
	"regexp"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

var _ agent.InputReader = (*adapter)(nil)

// pasteMarkRE は長い貼り付けが入力欄に載るときの印（`[Pasted text #1 +20 lines]`）。
var pasteMarkRE = regexp.MustCompile(`\[Pasted text #\d+`)

// InputText は入力欄（上下を罫線で挟まれた `❯` の行）の文字。2 行以上に広がった入力欄は idle と読めないので、ここでも読まない。
func (a *adapter) InputText(s agent.Screen) (text string, pasted bool) {
	lines := agent.TrimScreen(s.Lines)
	i := a.inputIndex(lines)
	if i < 0 {
		return "", false
	}
	text = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), "❯>"))
	return text, pasteMarkRE.MatchString(text)
}
