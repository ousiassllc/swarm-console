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

	"github.com/ousiassllc/swarm-console/internal/destination"
)

// Issue #262: 通知先ごとのトークン（token）。secret と同じく書き込み専用。

const dummyTok = "TOK-DEST-0f8a41"

func setSecret(ctx context.Context, s *destination.Store, id, secret string) error {
	_, err := s.Update(ctx, id, &secret, nil)
	return err
}

// token は登録・変更・消去ができ、secret と独立に変わる（渡さない方は残る）。fmt に渡しても値は出ない。
func TestTokenAddUpdateClear(t *testing.T) {
	ctx := context.Background()
	s := open(t, dbPath(t))
	d, err := s.Add(ctx, "with-token", hook, key, dummyTok)
	if err != nil {
		t.Fatal(err)
	}
	if !d.HasToken() || d.Token.Reveal() != dummyTok {
		t.Fatalf("Add = %v %v", d.HasToken(), d.HasSecret())
	}
	if got := fmt.Sprintf("%v %+v %#v %s", d.Token, d, d, d.Token); strings.Contains(got, dummyTok) {
		t.Errorf("token が fmt に出ています: %s", got)
	}

	steps := []struct {
		name                  string
		secret, token         *string
		wantSecret, wantToken string
	}{
		{"token の変更", nil, new(dummyTok + "-2"), key, dummyTok + "-2"},
		{"secret だけの変更", new(key + "-2"), nil, key + "-2", dummyTok + "-2"},
		{"token の消去", nil, new(""), key + "-2", ""},
		{"token の設定", nil, new(dummyTok), key + "-2", dummyTok},
		{"両方の消去", new(""), new(""), "", ""},
	}
	for _, st := range steps {
		got, err := s.Update(ctx, d.ID, st.secret, st.token)
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if got.Secret.Reveal() != st.wantSecret || got.Token.Reveal() != st.wantToken || got.HasToken() != (st.wantToken != "") {
			t.Errorf("%s: secret・token が期待と違う（has_secret=%v has_token=%v）", st.name, got.HasSecret(), got.HasToken())
		}
	}
}

// 制御文字つきの token は登録も更新もできず、値はエラー文に入らない。更新を断ったら secret も書き換えない。
func TestTokenRejectsControlCharacters(t *testing.T) {
	ctx := context.Background()
	s := open(t, dbPath(t))
	const bad = "TOK-LEAK-9e4b\r\nX-Injected: 1"
	if _, err := s.Add(ctx, "x", hook, "", bad); !errors.Is(err, destination.ErrInvalidToken) || strings.Contains(err.Error(), "TOK-LEAK") {
		t.Errorf("制御文字つきの Add = %v", err)
	}
	if list, _ := s.List(ctx); len(list) != 0 {
		t.Errorf("断ったのに登録された: %d 件", len(list))
	}
	d, err := s.Add(ctx, "ok", hook, key, dummyTok)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, d.ID, new("OTHER"), new(bad)); !errors.Is(err, destination.ErrInvalidToken) || strings.Contains(err.Error(), "TOK-LEAK") {
		t.Errorf("制御文字つきの Update = %v", err)
	}
	if got, err := s.Get(ctx, d.ID); err != nil || got.Token.Reveal() != dummyTok || got.Secret.Reveal() != key {
		t.Errorf("断った更新で secret・token が変わった: %v", err)
	}
}

// token の列が無い版 2 のファイルを開くと、送り先と secret を残したまま列を足す（token なしのまま）。
func TestMigratesSchemaV2KeepsSecret(t *testing.T) {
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
		`CREATE TABLE notify_destinations (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, url TEXT NOT NULL, secret TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		`INSERT INTO notify_destinations VALUES ('nd_0123456789abcdef', 'old', 'https://bot.example.com/x', 'KEY-V2', '2026-12-15T09:00:00Z')`,
		`PRAGMA user_version = 2`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()

	s := open(t, path)
	got, err := s.Get(ctx, "nd_0123456789abcdef")
	if err != nil || got.Secret.Reveal() != "KEY-V2" || got.HasToken() {
		t.Fatalf("移行後の Get: secret の有無=%v token の有無=%v, %v", got.HasSecret(), got.HasToken(), err)
	}
	if got, err = s.Update(ctx, got.ID, nil, new(dummyTok)); err != nil || got.Token.Reveal() != dummyTok {
		t.Errorf("移行後に token を書けない: %v", err)
	}
}

// サーバーと CLI が同時に古い版のファイルを開いても、列を二度足さず、どちらも開ける。
func TestConcurrentOpenMigratesOnce(t *testing.T) {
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
		`CREATE TABLE notify_destinations (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, url TEXT NOT NULL, secret TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		`PRAGMA user_version = 2`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := destination.Open(path, nil)
			if err != nil {
				t.Errorf("同時の Open: %v", err)
				return
			}
			_ = s.Close()
		}()
	}
	wg.Wait()
}
