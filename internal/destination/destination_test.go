package destination_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/destination"
)

const hook = "https://bot.example.com/hooks/PATH-SECRET?token=QUERY-SECRET"

func open(t *testing.T, path string) *destination.Store {
	t.Helper()
	s, err := destination.Open(path, func() time.Time { return time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func dbPath(t *testing.T) string { return filepath.Join(t.TempDir(), "data", "swarm-console.db") }

// 登録・一覧（登録順）・取得・削除。URL は Secret に入り、fmt に渡しても出ない。ファイルは 0600。
func TestAddListGetRemove(t *testing.T) {
	ctx := context.Background()
	path := dbPath(t)
	s := open(t, path)
	a, err := s.Add(ctx, "bot-a", hook, "", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Add(ctx, "ボット B", "http://127.0.0.1:9/x", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !destination.ValidID(a.ID) || a.ID == b.ID || a.Origin() != "https://bot.example.com" {
		t.Errorf("a = %+v", a)
	}
	if got := fmt.Sprintf("%v %+v %s", a.URL, a, a.URL); strings.Contains(got, "SECRET") {
		t.Errorf("URL が fmt に出ています: %s", got)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != a.ID || list[1].ID != b.ID || list[1].Name != "ボット B" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	got, err := s.Get(ctx, a.ID)
	if err != nil || got.URL.Reveal() != hook || !got.CreatedAt.Equal(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if has, err := s.Any(ctx); err != nil || !has {
		t.Errorf("Any = %v, %v", has, err)
	}
	if err := s.Remove(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, a.ID); !errors.Is(err, destination.ErrNotFound) {
		t.Errorf("削除後の Get = %v", err)
	}
	if err := s.Remove(ctx, a.ID); !errors.Is(err, destination.ErrNotFound) {
		t.Errorf("2 回目の Remove = %v", err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("ファイル = %v, %v", fi, err)
	}
}

// 名前・URL・ID の検証。エラー文に URL を含めない。重複した名前は断る（消せば同じ名前を使える）。
func TestValidation(t *testing.T) {
	ctx := context.Background()
	s := open(t, dbPath(t))
	for _, name := range []string{"", " x", "x ", "a\nb", strings.Repeat("あ", destination.MaxNameRunes+1)} {
		if _, err := s.Add(ctx, name, hook, "", ""); !errors.Is(err, destination.ErrInvalidName) {
			t.Errorf("name=%q: %v", name, err)
		}
	}
	if _, err := s.Add(ctx, strings.Repeat("あ", destination.MaxNameRunes), hook, "", ""); err != nil {
		t.Errorf("上限ちょうどの名前: %v", err)
	}
	for _, u := range []string{"", "http://example.com/x", "https://user:pw@example.com/x", "ftp://example.com/", "https:///x", "not a url", "https://example.com/\x00"} {
		_, err := s.Add(ctx, "x", u, "", "")
		if !errors.Is(err, destination.ErrInvalidURL) || (u != "" && strings.Contains(err.Error(), "example.com")) {
			t.Errorf("url=%q: %v", u, err)
		}
	}
	d, err := s.Add(ctx, "dup", hook, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, "dup", hook, "", ""); !errors.Is(err, destination.ErrDuplicateName) {
		t.Errorf("重複 = %v", err)
	}
	if err := s.Remove(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, "dup", hook, "", ""); err != nil {
		t.Errorf("消したあとの同じ名前: %v", err)
	}
	for _, id := range []string{"", "x", "nd_ZZ", "nd_0123456789abcdef0", "q_0123456789abcdef"} {
		if _, err := s.Get(ctx, id); !errors.Is(err, destination.ErrInvalidID) {
			t.Errorf("Get(%q) = %v", id, err)
		}
		if err := s.Remove(ctx, id); !errors.Is(err, destination.ErrInvalidID) {
			t.Errorf("Remove(%q) = %v", id, err)
		}
	}
	if _, err := s.Get(ctx, "nd_0000000000000000"); !errors.Is(err, destination.ErrNotFound) {
		t.Errorf("無い ID = %v", err)
	}
}

// サーバーと CLI は別のプロセスで同じファイルを開く。片方の登録・削除は、開き直さずに、もう片方で見える。同時の登録も壊れない。
func TestTwoHandlesShareTheFile(t *testing.T) {
	ctx := context.Background()
	path := dbPath(t)
	server, cli := open(t, path), open(t, path)
	d, err := cli.Add(ctx, "from-cli", hook, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := server.Get(ctx, d.ID); err != nil || got.Name != "from-cli" {
		t.Fatalf("サーバー側の Get = %+v, %v", got, err)
	}
	if err := cli.Remove(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Get(ctx, d.ID); !errors.Is(err, destination.ErrNotFound) {
		t.Errorf("CLI で消したのにサーバーに残っています: %v", err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := server
			if i%2 == 1 {
				s = cli
			}
			if _, err := s.Add(ctx, fmt.Sprintf("n%d", i), hook, "", ""); err != nil {
				t.Errorf("同時の Add %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	if list, err := server.List(ctx); err != nil || len(list) != 8 {
		t.Errorf("List = %d 件, %v", len(list), err)
	}
}

// 閉じて開き直しても残る。新しい版のファイルは開かない（古い版のサーバーが壊さない）。
func TestPersistsAndRefusesNewerSchema(t *testing.T) {
	ctx := context.Background()
	path := dbPath(t)
	s, err := destination.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Add(ctx, "keep", hook, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := open(t, path)
	if got, err := s2.Get(ctx, d.ID); err != nil || got.Name != "keep" {
		t.Fatalf("開き直したあとの Get = %+v, %v", got, err)
	}
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	if _, err := destination.Open(path, nil); err == nil || !strings.Contains(err.Error(), "新しすぎ") {
		t.Errorf("新しい版のファイルを開けてしまった: %v", err)
	}
}

const key = "KEY-SECRET-0f8a41"

// secret は登録・更新・消去ができ、Get は設定済みかどうかと（Reveal で）値を返す。fmt に渡しても値は出ない。ファイルは 0600 のまま。
func TestSecretAddSetClear(t *testing.T) {
	ctx := context.Background()
	path := dbPath(t)
	s := open(t, path)
	signed, err := s.Add(ctx, "signed", hook, key, "")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.Add(ctx, "plain", hook, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !signed.HasSecret() || plain.HasSecret() {
		t.Fatalf("HasSecret: signed=%v plain=%v", signed.HasSecret(), plain.HasSecret())
	}
	if got := fmt.Sprintf("%v %+v %#v %s", signed.Secret, signed, signed, signed.Secret); strings.Contains(got, key) {
		t.Errorf("secret が fmt に出ています: %s", got)
	}

	const next = "KEY-ROTATED-77c1"
	if err := setSecret(ctx, s, plain.ID, next); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, plain.ID); err != nil || got.Secret.Reveal() != next || !got.HasSecret() {
		t.Fatalf("更新のあとの Get = %+v, %v", got, err)
	}
	if err := setSecret(ctx, s, signed.ID, ""); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 2 || list[0].HasSecret() || !list[1].HasSecret() {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("権限 = %v, %v", fi, err)
	}
}

// 形の誤り・無い ID は、secret の値をエラー文に入れずに断る。制御文字つきの secret は登録も更新もできない（[webhook] secret と同じ）。
func TestSecretErrorsDoNotLeakValue(t *testing.T) {
	ctx := context.Background()
	s := open(t, dbPath(t))
	bad := "KEY-LEAK-9e4b\nX-Injected: 1"
	if _, err := s.Add(ctx, "x", hook, bad, ""); !errors.Is(err, destination.ErrInvalidSecret) || strings.Contains(err.Error(), "KEY-LEAK") {
		t.Errorf("制御文字つきの Add = %v", err)
	}
	if list, _ := s.List(ctx); len(list) != 0 {
		t.Errorf("断ったのに登録された: %+v", list)
	}
	d, err := s.Add(ctx, "ok", hook, key, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := setSecret(ctx, s, d.ID, bad); !errors.Is(err, destination.ErrInvalidSecret) || strings.Contains(err.Error(), "KEY-LEAK") {
		t.Errorf("制御文字つきの Update = %v", err)
	}
	if got, _ := s.Get(ctx, d.ID); got.Secret.Reveal() != key {
		t.Errorf("断った更新で secret が変わった")
	}
	if err := setSecret(ctx, s, "nd_0000000000000000", key); !errors.Is(err, destination.ErrNotFound) || strings.Contains(err.Error(), "KEY-SECRET") {
		t.Errorf("無い ID = %v", err)
	}
	if err := setSecret(ctx, s, "x", key); !errors.Is(err, destination.ErrInvalidID) {
		t.Errorf("形の違う ID = %v", err)
	}
}

// secret の列が無い版 1 のファイルを開くと、登録済みの送り先を残したまま列を足す（署名なしのまま）。
func TestMigratesSchemaV1KeepsDestinations(t *testing.T) {
	ctx := context.Background()
	path := dbPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE notify_destinations (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, url TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`INSERT INTO notify_destinations VALUES ('nd_0123456789abcdef', 'old', 'https://bot.example.com/x', '2026-12-09T09:00:00Z')`,
		`PRAGMA user_version = 1`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()

	s := open(t, path)
	got, err := s.Get(ctx, "nd_0123456789abcdef")
	if err != nil || got.Name != "old" || got.HasSecret() {
		t.Fatalf("移行後の Get = %+v, %v", got, err)
	}
	if err := setSecret(ctx, s, got.ID, key); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Get(ctx, got.ID); got.Secret.Reveal() != key {
		t.Errorf("移行後に secret を書けない")
	}
}
