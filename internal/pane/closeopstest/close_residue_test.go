package closeopstest

import (
	"context"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// ternResidue は tern の応答が fish の入力欄に残ったもの（Issue #193）。
const ternResidue = `tsp;e;{"ev":"ack"}`

// residueShell は tide（枠付きプロンプト）の fish を真似る擬似シェル。入力欄（buf）に文字列を足し、Enter で実行する。
// tern の応答が入力欄に残っている間（dirty）は、Enter を押しても実行されず（文字列がつながったまま）、C-c で空になる。
//   - atExit: 終了コマンドでシェルに戻った時点から残っている。
//   - dirty: 残っている（Enter が効かない）。
//   - lateOnce: 最初の clear のあとに残る（C-c と C-u で空にしたあとに応答が届く）。
//   - stuck: C-c を送っても空にならない。
type residueShell struct {
	f        *fixture
	top      string
	buf      string
	dirty    bool
	atExit   bool
	lateOnce bool
	stuck    bool
	cleared  int
}

// render は入力欄の中身を載せた画面。空なら実機の画面そのまま。
func (s *residueShell) render() string {
	if s.buf == "" {
		return s.top + "\n╰─❮                                                                                                                   ─╯"
	}
	return s.top + "\n╰─❮ " + s.buf + "   ─╯"
}

func (s *residueShell) leave() { s.f.becomeShell(s.render()) }

func (s *residueShell) onOp(o panetest.Op) {
	switch {
	case o.Kind == "literal":
		s.buf += o.Text
		if o.Text != "/exit" { // エージェントが動いている間は、エージェントの画面のまま
			s.f.env.Tmux.SetScreen("%0", s.render())
		}
	case o.Kind == "keys" && len(o.Keys) > 0 && o.Keys[0] == "C-c":
		if !s.stuck {
			s.buf, s.dirty = "", false
		}
		s.f.env.Tmux.SetScreen("%0", s.render())
	case o.Kind == "keys" && o.Keys[0] == "Enter":
		switch {
		case s.dirty:
		case s.buf == "/exit":
			s.buf = ""
			if s.atExit {
				s.buf, s.dirty = ternResidue, true
			}
			s.leave()
			return
		case s.buf == "clear":
			s.buf = ""
			s.cleared++
			if s.lateOnce && s.cleared == 1 {
				s.buf, s.dirty = ternResidue, true
			}
		default:
			s.buf = ""
		}
		s.f.env.Tmux.SetScreen("%0", s.render())
	}
}

func newResidueShell(t *testing.T, f *fixture) *residueShell {
	t.Helper()
	top := strings.SplitN(readScreen(t, "tide-framed-prompt.txt"), "\n", 2)[0]
	s := &residueShell{f: f, top: top}
	f.env.Tmux.OnOp(s.onOp)
	return s
}

// 終了したエージェントの入力欄に tern の応答が残っていても、C-c と C-u で空にしてから cd ~ と clear を 1 つずつ送り、
// きれいなプロンプトに戻れば ok: true・メモを履歴へ移す（Issue #193）。
func TestCloseClearsTernResidueBeforeCdAndClear(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	f.env.Notes.SetSummary("%0", notes.Summary{From: "agent-b"})
	s := newResidueShell(t, f)
	s.atExit = true
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.NoteArchived || s.buf != "" {
		t.Fatalf("res = %+v buf = %q", res, s.buf)
	}
	if want := []string{"/exit", "cd ~", "clear", "title"}; !equalStrings(res.Steps, want) {
		t.Fatalf("steps = %v", res.Steps)
	}
	wantOps := []string{
		"keys %0 C-c", `literal %0 "/exit"`, "keys %0 Enter",
		"keys %0 C-c C-u",
		`literal %0 "cd ~"`, "keys %0 Enter",
		`literal %0 "clear"`, "keys %0 Enter",
		`title %0 ""`,
	}
	if got := opStrings(f); !equalStrings(got, wantOps) {
		t.Fatalf("ops = %v", got)
	}
}

// 1 回目の片付けのあとに応答が残ったときは、もう 1 回だけやり直し、ok: true になる。
func TestCloseRetriesOnceWhenResidueReturns(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenShell(), nil)
	f.env.Notes.SetSummary("%0", notes.Summary{From: "agent-b"})
	s := newResidueShell(t, f)
	s.lateOnce = true
	f.becomeShell(s.render())
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.NoteArchived || s.buf != "" {
		t.Fatalf("res = %+v buf = %q", res, s.buf)
	}
	if want := []string{"cd ~", "clear", "title"}; !equalStrings(res.Steps, want) {
		t.Fatalf("steps = %v", res.Steps)
	}
	wantOps := []string{
		"keys %0 C-c C-u", `literal %0 "cd ~"`, "keys %0 Enter", `literal %0 "clear"`, "keys %0 Enter", `title %0 ""`,
		"keys %0 C-c C-u", `literal %0 "cd ~"`, "keys %0 Enter", `literal %0 "clear"`, "keys %0 Enter",
	}
	if got := opStrings(f); !equalStrings(got, wantOps) {
		t.Fatalf("ops = %v", got)
	}
}

// やり直しても残るときは、3 回目はやらず ok: false・メモを移さない。
func TestCloseGivesUpAfterOneRetry(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenShell(), nil)
	f.env.Notes.SetSummary("%0", notes.Summary{From: "agent-b"})
	s := newResidueShell(t, f)
	s.dirty, s.stuck, s.buf = true, true, ternResidue
	f.becomeShell(s.render())
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || res.NoteArchived || len(f.env.Notes.Archives()) != 0 {
		t.Fatalf("res = %+v", res)
	}
	if n := f.env.Tmux.CountKeys("C-c"); n != 2 {
		t.Fatalf("C-c は 2 回（1 回だけやり直す）: %d", n)
	}
}
