package opstest

import (
	"context"
	"errors"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// slashAdapter は claude のアダプタと同じく agent.SlashTyper を実装するフェイク（画面の読みは FakeAdapter のまま）。
type slashAdapter struct{ panetest.FakeAdapter }

func (slashAdapter) TypesLeadingSlash() bool { return true }

var _ agent.SlashTyper = slashAdapter{}

// slashFixture は claude（SlashTyper）の idle のペインと、Enter で working になる擬似エージェントを用意する。
func slashFixture(t *testing.T) (*fixture, pane.Ref) {
	t.Helper()
	f := newFixtureWith(t, func(e *panetest.Env) {
		e.Adapters["claude"] = slashAdapter{panetest.FakeAdapter{AgentName: "claude"}}
	})
	ref := f.single(panetest.ScreenIdle("claude"), []string{"claude"})
	typed := false
	f.env.Tmux.OnOp(func(o panetest.Op) {
		switch {
		case o.Kind == "paste" || o.Kind == "literal":
			typed = true
		case o.Kind == "keys" && o.Keys[0] == "Enter" && typed:
			f.env.Tmux.SetScreen("%0", panetest.ScreenWorking("claude", "1", "スキルを実行"))
		}
	})
	return f, ref
}

func dispatchTo(t *testing.T, f *fixture, ref pane.Ref, agentName, text string) pane.DispatchResult {
	t.Helper()
	res, err := run(t, f.env.Clock, func() (pane.DispatchResult, error) {
		return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: agentName, Text: text})
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// claude には、1 行目の /スキル名 を貼らずに打ち、2 行目以降だけを貼る（貼ると先頭の /スキル名 がスラッシュコマンドとして展開されない。Issue #213）。
func TestDispatchClaudeTypesLeadingSlashCommand(t *testing.T) {
	f, ref := slashFixture(t)
	res := dispatchTo(t, f, ref, "claude", "/tp:tskill #1 #2 --single-pr\n\n## やること\nやる\n\n## 条件\n- 条件")
	if want := (pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}); res != want {
		t.Fatalf("res = %+v", res)
	}
	want := []string{
		`literal %0 "/tp:tskill #1 #2 --single-pr "`,
		`paste %0 "\n\n## やること\nやる\n\n## 条件\n- 条件"`,
		"keys %0 Enter",
	}
	if got := opStrings(f); !equalStrings(got, want) {
		t.Fatalf("ops = %v\nwant %v", got, want)
	}
}

// 本文が 1 行しかない・/ で始まらない指示は、claude にもこれまでどおり全文を貼る。
func TestDispatchClaudePastesWholeTextWithoutSlashBody(t *testing.T) {
	for name, text := range map[string]string{
		"1 行だけ":      "/tp:tskill #1",
		"1 行目のあとが空白": "/tp:tskill #1\n \n",
		"/ で始まらない":   "## やること\nやる\n\n## 条件\n- 条件",
		"/ だけの 1 行目": "/\nやる",
	} {
		t.Run(name, func(t *testing.T) {
			f, ref := slashFixture(t)
			dispatchTo(t, f, ref, "claude", text)
			ops := f.env.Tmux.Ops()
			if len(ops) != 2 || ops[0].Kind != "paste" || ops[0].Text != text || ops[1].Kind != "keys" {
				t.Fatalf("ops = %v", opStrings(f))
			}
		})
	}
}

// omp のペインの動きは変わらない（SlashTyper ではないので、全文を 1 回貼る）。
func TestDispatchOmpStillPastesWholeText(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	f.acceptOnPaste()
	dispatchTo(t, f, ref, "omp", instruction)
	want := []string{`paste %0 "/sweep\n\n## やること\nやる\n\n## 条件\n- 条件"`, "keys %0 Enter"}
	if got := opStrings(f); !equalStrings(got, want) {
		t.Fatalf("ops = %v\nwant %v", got, want)
	}
}

// 作業中のペインへの send_text は dispatch ではないので、claude にも全文を貼る（先頭が / でも打たない）。
func TestSendTextClaudePastesWholeText(t *testing.T) {
	f, _ := slashFixture(t)
	ref := pane.Ref{ID: "%0", Pos: "T1"}
	const text = "/tp:tskill #1\n\n本文"
	if _, err := run(t, f.env.Clock, func() (pane.SendResult, error) { return f.op.SendText(context.Background(), ref, text) }); err != nil {
		t.Fatal(err)
	}
	if ops := f.env.Tmux.Ops(); len(ops) < 1 || ops[0].Kind != "paste" || ops[0].Text != text {
		t.Fatalf("ops = %v", opStrings(f))
	}
}

// 打ったあとの貼り付けが失敗したら、1 行目が入力欄に残るので sent は true（accepted は false で、Enter は送らない）。
func TestDispatchClaudePasteFailureAfterTypingReportsSent(t *testing.T) {
	f, ref := slashFixture(t)
	f.env.Tmux.FailPaste(errors.New("paste failed"))
	res, err := run(t, f.env.Clock, func() (pane.DispatchResult, error) {
		return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: "claude", Text: "/tp:tskill #1\n\n本文"})
	})
	if err == nil || res.Accepted || !res.Sent {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, o := range f.env.Tmux.Ops() {
		if o.Kind == "keys" {
			t.Fatalf("貼り付けに失敗したのに Enter を送った: %v", opStrings(f))
		}
	}
}
