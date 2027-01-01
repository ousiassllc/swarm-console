package drafttest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	_ "github.com/ousiassllc/swarm-console/internal/agent/claude"
	_ "github.com/ousiassllc/swarm-console/internal/agent/codex"
	_ "github.com/ousiassllc/swarm-console/internal/agent/omp"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// inputScreen は実画面 file の入力欄（空か案内文の行）に text が載った画面。
func inputScreen(t *testing.T, name, file, prompt, text string) string {
	t.Helper()
	lines := agent.SampleLines(agenttest.Text(t, name, file))
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], prompt) {
			lines[i] = strings.TrimSpace(prompt + " " + text)
			return strings.Join(lines, "\n")
		}
	}
	t.Fatalf("%s/%s に入力欄がありません", name, file)
	return ""
}

// 会話の記録で確かめられないエージェントは、画面が読めなかった間に受理して終えたかもしれないので、idle だけでは送れていないと決めない（Issue #258）。
// 入力欄に指示か貼り付けの印が残っていると読めるときだけ NotDelivered にし、読めなければ不明のまま（再送しない）。
func TestConfirmNeedsEvidenceWithoutRecord(t *testing.T) {
	const rest = "この依頼文の最後の行は、入力欄に残ったかどうかを末尾の 30 字で見分けられる長さにする。"
	const text = "1 行目の依頼。\n" + rest
	for _, tc := range []struct {
		name, agent, file, prompt, input string
		left                             bool
	}{
		{"claude・空", "claude", "idle.txt", "❯", "", false},
		{"claude・案内文", "claude", "idle.txt", "❯", `Try "refactor <filepath>"`, false},
		{"claude・印", "claude", "idle.txt", "❯", "/impl #1 [Pasted text #1 +20 lines]", true},
		{"claude・本文", "claude", "idle.txt", "❯", rest, true},
		{"codex・案内文", "codex", "idle.txt", "›", "Ask Codex to do anything", false},
		{"codex・印", "codex", "idle.txt", "›", "[Pasted Content 1234 chars]", true},
		{"codex・本文", "codex", "idle.txt", "›", rest, true},
		{"記録の無い omp・空", "omp", "idle.txt", "╰─", "", false},
		{"記録の無い omp・印", "omp", "idle.txt", "╰─", "📄 #9", true},
	} {
		for how, confirm := range map[string]bool{"確かめ直し": true, "待ちの終わり": false} {
			t.Run(tc.name+"・"+how, func(t *testing.T) {
				f := newFixtureWith(t, func(e *panetest.Env) { e.Adapters[tc.agent] = agenttest.New(t, tc.agent) })
				ref := f.single(inputScreen(t, tc.agent, tc.file, tc.prompt, ""), []string{tc.agent})
				var readableAt time.Time // ここまで画面が読めない
				f.env.Tmux.OnOp(func(o panetest.Op) {
					if o.Kind == "keys" && o.Keys[0] == "Enter" && readableAt.IsZero() {
						readableAt = f.env.Clock.Now().Add(f.env.Cfg.AcceptTimeout - time.Second)
						f.env.Tmux.SetScreen("%0", inputScreen(t, tc.agent, tc.file, tc.prompt, tc.input))
						f.env.Tmux.SetCaptureErr("%0", errors.New("capture"))
					}
				})
				if !confirm {
					f.env.Tmux.OnCapture(func() {
						if !readableAt.IsZero() && !f.env.Clock.Now().Before(readableAt) {
							f.env.Tmux.SetCaptureErr("%0", nil)
						}
					})
				}
				dispatch := func(confirm bool) (pane.DispatchResult, error) {
					return run(t, f.env.Clock, func() (pane.DispatchResult, error) {
						return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: tc.agent, Text: text, Confirm: confirm})
					})
				}
				res, err := dispatch(false)
				wantC := 0
				if confirm {
					if err != nil || !res.Undecided() {
						t.Fatalf("res=%+v err=%v", res, err)
					}
					f.env.Tmux.SetCaptureErr("%0", nil)
					res, err = dispatch(true)
					if tc.left {
						wantC = 1
					}
				}
				if err != nil || res.Accepted || !res.Unknown || res.NotDelivered != tc.left || res.Undecided() || res.Proceeds() == tc.left {
					t.Fatalf("res=%+v err=%v, want NotDelivered %v", res, err, tc.left)
				}
				if c := f.env.Tmux.CountKeys("C-c"); c != wantC || f.countPastes() != 1 {
					t.Fatalf("C-c=%d（want %d） 貼り付け=%d", c, wantC, f.countPastes())
				}
			})
		}
	}
}
