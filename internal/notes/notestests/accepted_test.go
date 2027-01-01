package notestests

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/notes"
)

// Issue #180 追加の決定 C: accepted_via はサーバーだけが書く（MarkAccepted）。note_set（Set・Check）では書けず、
// ほかの項目を残したまま上書きし、要約（panes_status・webhook の note）と履歴に載る。
func TestMarkAccepted(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, set := range []map[string]any{{"accepted_via": "task"}, {"accepted_via": nil}} {
		_, err := e.s.Set(ctx, "%1", setOf(set))
		wantCode(t, err, apperr.InvalidArgs, "accepted_via")
		wantCode(t, notes.Check(setOf(set), nil), apperr.InvalidArgs, "accepted_via")
	}
	wantCode(t, e.s.MarkAccepted(ctx, "%1", "bot"), apperr.InvalidArgs, "accepted_via")
	if _, ok := e.s.Get("%1"); ok {
		t.Fatal("断った書き込みでメモができた")
	}

	if err := e.s.MarkAccepted(ctx, "%1", notes.AcceptedViaManual); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Summaries()["%1"]; got.AcceptedVia != notes.AcceptedViaManual {
		t.Fatalf("メモが無いペインの要約 = %+v", got)
	}
	e.set("%1", map[string]any{"repo": "o/r"})
	if err := e.s.MarkAccepted(ctx, "%1", notes.AcceptedViaTask); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.s.Get("%1"); n.AcceptedVia != notes.AcceptedViaTask || n.Repo != "o/r" {
		t.Fatalf("上書きのあと = %+v", n)
	}
	if n, _ := e.open().Get("%1"); n == nil || n.AcceptedVia != notes.AcceptedViaTask {
		t.Fatalf("読み直したメモ = %+v", n)
	}
}

// Issue #195: notify_to（最後に送った指示の通知先 ID）はサーバーだけが書く（SetNotifyTo）。note_set では書けず、
// 空にすると消え、ほかの項目を残し、要約（webhook が引く）に載る。メモが無いペインに空を書いてもメモは作らない。
func TestSetNotifyTo(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, set := range []map[string]any{{"notify_to": "nd_0123456789abcdef"}, {"notify_to": nil}} {
		_, err := e.s.Set(ctx, "%1", setOf(set))
		wantCode(t, err, apperr.InvalidArgs, "notify_to")
		wantCode(t, notes.Check(setOf(set), nil), apperr.InvalidArgs, "notify_to")
	}
	if err := e.s.SetNotifyTo(ctx, "%1", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.s.Get("%1"); ok {
		t.Fatal("空を書いただけでメモができた")
	}
	e.set("%1", map[string]any{"repo": "o/r"})
	if err := e.s.SetNotifyTo(ctx, "%1", "nd_0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Summaries()["%1"]; got.NotifyID() != "nd_0123456789abcdef" || got.Repo != "o/r" {
		t.Fatalf("要約 = %+v", got)
	}
	if n, _ := e.open().Get("%1"); n == nil || n.NotifyTo != "nd_0123456789abcdef" {
		t.Fatalf("読み直したメモ = %+v", n)
	}
	if err := e.s.SetNotifyTo(ctx, "%1", ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.s.Get("%1"); n.NotifyTo != "" || n.Repo != "o/r" {
		t.Fatalf("消したあと = %+v", n)
	}
	wantCode(t, e.s.SetNotifyTo(ctx, "bad", "x"), apperr.InvalidArgs, "pane")
}
