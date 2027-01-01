package closeopstest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// draftAgent は入力欄を持つ擬似エージェント。打った字は入力欄の末尾に足され、C-c で空になり、Enter で送信される。
// 入力欄が /exit だけなら終了し、それ以外は指示として送信される（submitted に残る）。
func (f *fixture) draftAgent(draft string) (submitted *[]string) {
	var sent []string
	shell := false
	f.env.Tmux.OnOp(func(o panetest.Op) {
		switch {
		case o.Kind == "literal":
			draft += o.Text
		case o.Kind == "keys" && o.Keys[0] == "C-c":
			draft = ""
		case o.Kind == "keys" && o.Keys[0] == "Enter":
			switch {
			case !shell && draft == "/exit":
				shell = true
				f.becomeShell("~ $ ")
			case !shell:
				sent = append(sent, draft)
				f.env.Tmux.SetScreen("%0", panetest.ScreenWorking("omp", "1", "作業中"))
			case draft == "clear":
				f.becomeShell("~ $ ")
			}
			draft = ""
		}
	})
	return &sent
}

// 入力欄に残った指示があるペインを閉じても、その文字は送らない（Issue #259）。
func TestCloseDiscardsDraftWithoutSubmittingIt(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	submitted := f.draftAgent("残っていた指示\n次の行 ")
	res, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if err != nil || !res.OK {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if len(*submitted) != 0 {
		t.Fatalf("残っていた文字が送られた: %q", strings.Join(*submitted, "|"))
	}
}

// 失敗のエラーには、コードと、メモを履歴へ移したか（移していない）が付く。
func TestCloseErrorSaysNoteWasNotArchived(t *testing.T) {
	f := newFixture(t)
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	_, err := run(t, f.env.Clock, func() (pane.CloseResult, error) { return f.op.Close(context.Background(), ref) })
	if code(err) != apperr.ExitTimeout {
		t.Fatalf("err = %v", err)
	}
	// クライアントに返る本文（空にならない）。
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if uerr := json.Unmarshal([]byte(toolkit.ErrorText(err)), &body); uerr != nil {
		t.Fatal(uerr)
	}
	if body.Error.Code != "exit_timeout" || body.Error.Details["note_archived"] != false {
		t.Fatalf("body = %+v", body)
	}
}
