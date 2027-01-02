package auth

import (
	"errors"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/destination"
)

const (
	notifyA = "nd_00000000000000aa"
	notifyB = "nd_00000000000000bb"
)

// 通知先は発行と同時に付けられ、あとから差し替え・解除できて、開き直さなくても次の認証から効く。
func TestNotifyIDAddSetClear(t *testing.T) {
	f := newFixture(t)
	tok, err := AddWithNotify(f.path, "bot", ScopeOps, f.clk.Now(), notifyA)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		c, err := f.a.Authenticate("Bearer " + tok)
		if err != nil || c.NotifyID != want {
			t.Fatalf("NotifyID = %q (%v), want %q", c.NotifyID, err, want)
		}
		infos, err := List(f.path)
		if err != nil || infos[2].NotifyID != want || infos[0].NotifyID != "" {
			t.Fatalf("List = %+v (%v)", infos, err)
		}
	}
	check(notifyA)
	for _, id := range []string{notifyB, "", notifyA} {
		if err := SetNotify(f.path, "bot", id); err != nil {
			t.Fatal(err)
		}
		check(id)
		if id == "" && strings.Contains(readFile(t, f.path), "notify_id") {
			t.Error("解除したのに notify_id のキーが残っています")
		}
	}
}

// 失効したら notify_id も消える。失効済みは set-notify --clear で外せないので、残ると、戻した古い版が tokens.toml を読めない。
func TestRevokeRemovesNotifyID(t *testing.T) {
	f := newFixture(t)
	if _, err := AddWithNotify(f.path, "bot", ScopeOps, f.clk.Now(), notifyA); err != nil {
		t.Fatal(err)
	}
	if err := Revoke(f.path, "bot", f.clk.Now()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, f.path); strings.Contains(got, "notify_id") {
		t.Errorf("失効したのに notify_id のキーが残っています:\n%s", got)
	}
}

// 無い名前・失効済み・形の違う ID には書かない。
func TestSetNotifyRejects(t *testing.T) {
	f := newFixture(t)
	if err := Revoke(f.path, "rep", f.clk.Now()); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, f.path)
	for name, args := range map[string][2]string{"無い名前": {"nobody", notifyA}, "失効済み": {"rep", notifyA}, "失効済みの解除": {"rep", ""}} {
		if err := SetNotify(f.path, args[0], args[1]); err == nil {
			t.Errorf("%s: エラーにならない", name)
		}
	}
	if err := SetNotify(f.path, "adm", "nd_x"); !errors.Is(err, destination.ErrInvalidID) {
		t.Errorf("形の違う ID: %v", err)
	}
	if _, err := AddWithNotify(f.path, "new", ScopeOps, f.clk.Now(), "nd_x"); !errors.Is(err, destination.ErrInvalidID) {
		t.Errorf("形の違う ID の発行: %v", err)
	}
	if got := readFile(t, f.path); got != before {
		t.Errorf("断ったのに書き換わりました:\n%s", got)
	}
}

// 手で書いた形の違う notify_id は、他の項目と同じく読み込みを拒否する（エラーにハッシュも書かれた値も出さない）。空は未設定。
func TestOpenValidatesNotifyID(t *testing.T) {
	f := newFixture(t)
	hash := "sha256:" + strings.Repeat("a", 64)
	body := "[[token]]\nname = \"x\"\nscope = \"ops\"\nhash = \"" + hash + "\"\ncreated_at = \"2026-10-31T22:00:00+09:00\"\nnotify_id = "
	writeRaw(t, f.path, body+"\"bot-a\"\n", 0o600)
	_, err := Open(f.path, f.clk, nil)
	if err == nil || !strings.Contains(err.Error(), "notify_id") || strings.Contains(err.Error(), hash) || strings.Contains(err.Error(), "bot-a") {
		t.Fatalf("err = %v", err)
	}
	writeRaw(t, f.path, body+"\"\"\n", 0o600)
	if _, err := Open(f.path, f.clk, nil); err != nil {
		t.Fatalf("空の notify_id: %v", err)
	}
}
