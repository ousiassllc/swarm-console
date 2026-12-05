package notes

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// Issue #180 追加の決定 C: accepted_via はサーバーだけが書く（MarkAccepted）。note_set（Set・Check）では書けず、
// ほかの項目を残したまま上書きし、要約（panes_status・webhook の note）と履歴に載る。
func TestMarkAccepted(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, set := range []map[string]any{{"accepted_via": "task"}, {"accepted_via": nil}} {
		_, err := e.s.Set(ctx, "%1", setOf(set))
		wantCode(t, err, apperr.InvalidArgs, "accepted_via")
		wantCode(t, Check(setOf(set), nil), apperr.InvalidArgs, "accepted_via")
	}
	wantCode(t, e.s.MarkAccepted(ctx, "%1", "bot"), apperr.InvalidArgs, "accepted_via")
	if _, ok := e.s.Get("%1"); ok {
		t.Fatal("断った書き込みでメモができた")
	}

	if err := e.s.MarkAccepted(ctx, "%1", AcceptedViaManual); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Summaries()["%1"]; got.AcceptedVia != AcceptedViaManual {
		t.Fatalf("メモが無いペインの要約 = %+v", got)
	}
	e.set("%1", map[string]any{"repo": "o/r"})
	if err := e.s.MarkAccepted(ctx, "%1", AcceptedViaTask); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.s.Get("%1"); n.AcceptedVia != AcceptedViaTask || n.Repo != "o/r" {
		t.Fatalf("上書きのあと = %+v", n)
	}
	if n, _ := e.open().Get("%1"); n == nil || n.AcceptedVia != AcceptedViaTask {
		t.Fatalf("読み直したメモ = %+v", n)
	}
}
