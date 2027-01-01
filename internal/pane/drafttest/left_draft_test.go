package drafttest

import (
	"context"
	"errors"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent/agenttest"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// 覚えている指示があっても、入力欄に残っていると読めないときは C-c を打たない。空の入力欄への C-c で終了するエージェント
// （指示文がシェルに貼られる）と、人の打ちかけの下書きを守る。残っていれば捨ててから貼る（Issue #258）。
func TestNextPasteSendsCtrlCOnlyWhenDraftIsInInput(t *testing.T) {
	const rest = "この依頼文の最後の行は、入力欄に残ったかどうかを末尾の 30 字で見分けられる長さにする。"
	const text = "1 行目の依頼。\n" + rest
	prompts := map[string]string{"claude": "❯", "codex": "›", "omp": "╰─"}
	for _, tc := range []struct {
		name, agent, input string
		ctrlC              int
	}{
		{"claude・空", "claude", "", 0},
		{"claude・人の下書き", "claude", "typed by a person", 0},
		{"claude・残っている", "claude", rest, 1},
		{"codex・空", "codex", "", 0},
		{"codex・人の下書き", "codex", "typed by a person", 0},
		{"codex・残っている", "codex", rest, 1},
		{"omp・空", "omp", "", 0},
		{"omp・貼り付けの印", "omp", "📄 #9", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixtureWith(t, func(e *panetest.Env) { e.Adapters[tc.agent] = agenttest.New(t, tc.agent) })
			screen := func(input string) string { return inputScreen(t, tc.agent, "idle.txt", prompts[tc.agent], input) }
			ref := f.single(screen(""), []string{tc.agent})
			f.env.Tmux.OnOp(func(o panetest.Op) {
				if o.Kind == "keys" && o.Keys[0] == "Enter" {
					f.env.Tmux.SetCaptureErr("%0", errors.New("capture"))
				}
			})
			dispatch := func() (pane.DispatchResult, error) {
				return run(t, f.env.Clock, func() (pane.DispatchResult, error) {
					return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: tc.agent, Text: text})
				})
			}
			if res, err := dispatch(); err != nil || !res.Undecided() {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			f.env.Tmux.SetCaptureErr("%0", nil)
			f.env.Tmux.SetScreen("%0", screen(tc.input))
			if _, err := dispatch(); err != nil {
				t.Fatal(err)
			}
			if c := f.env.Tmux.CountKeys("C-c"); c != tc.ctrlC || f.countPastes() != 2 {
				t.Fatalf("C-c=%d（want %d） 貼り付け=%d", c, tc.ctrlC, f.countPastes())
			}
		})
	}
}

// claude は /スキル名 の 1 行目を打ってから残りを貼る。貼り付けに失敗して 1 行目だけが残っていれば、次の指示の前に捨てる。
func TestNextPasteClearsTypedFirstLineOfFailedPaste(t *testing.T) {
	f := newFixtureWith(t, func(e *panetest.Env) { e.Adapters["claude"] = agenttest.New(t, "claude") })
	screen := func(input string) string { return inputScreen(t, "claude", "idle.txt", "❯", input) }
	ref := f.single(screen(""), []string{"claude"})
	dispatch := func(text string) (pane.DispatchResult, error) {
		return run(t, f.env.Clock, func() (pane.DispatchResult, error) {
			return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: "claude", Text: text})
		})
	}
	f.env.Tmux.FailPaste(errors.New("paste"))
	if res, err := dispatch("/impl #1\n1 件目の依頼の本文。"); err == nil || !res.Sent {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	f.env.Tmux.FailPaste(nil)
	f.env.Tmux.SetScreen("%0", screen("/impl #1"))
	before := len(f.env.Tmux.Ops())
	if _, err := dispatch("/review #2\n次の依頼の本文。"); err != nil {
		t.Fatal(err)
	}
	if got := f.env.Tmux.OpStrings()[before:]; got[0] != "keys %0 C-c" {
		t.Fatalf("打った 1 行目を捨てずに次を入れた: %q", got)
	}
}
