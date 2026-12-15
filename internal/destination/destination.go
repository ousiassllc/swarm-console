// Package destination は完了通知（webhook）の送り先のマスターを SQLite に持つ（Issue #195）。
// 送り先は ID・名前・URL。dispatch_task は ID だけを指し、URL はこのマスターにだけある。
// 登録・一覧・削除・署名の鍵（secret）の登録・更新は MCP のツール（notify_add・notify_list・notify_remove・notify_set_secret）とサーバーの CLI（notify add・list・remove・secret）の両方でできる。
// secret は書き込み専用。読み出し・一覧は設定済みかどうか（HasSecret）だけで、値は送るときに Route が使う。
// サーバーと CLI は別のプロセスで同じファイルを開くので、送るたびにマスターを引く（キャッシュしない）。
// URL にトークンが入る受け手もあるので、URL は config.Secret に入れてログ・エラー文に出さない（NFR-SEC-18）。
package destination

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite" // database/sql の "sqlite" ドライバ（cgo 不要。リリースは CGO_ENABLED=0）

	"github.com/ousiassllc/swarm-console/internal/config"
)

// schemaVersion は PRAGMA user_version に持つ版。これより新しいファイルは開かない。
const schemaVersion = 2

// MaxNameRunes は名前の長さの上限（rune 数）。
const MaxNameRunes = 64

// 失敗の種類。呼び出し側（MCP のツール・CLI）が errors.Is で見分ける。
var (
	// ErrNotFound は ID の送り先が無い。
	ErrNotFound = errors.New("通知先が見つかりません")
	// ErrDuplicateName は同じ名前の送り先がすでにある。
	ErrDuplicateName = errors.New("同じ名前の通知先がすでにあります")
	// ErrInvalidName は名前が空・長すぎる・制御文字を含む。
	ErrInvalidName = errors.New("名前は 1〜64 字で、前後の空白・制御文字は使えません")
	// ErrInvalidURL は URL が https（http はループバックだけ）でない。値は含めない。
	ErrInvalidURL = errors.New("url は https://… の URL にしてください（http はループバックのアドレスと localhost だけ。ユーザー名・パスワードは URL に書けません）")
	// ErrInvalidSecret は secret に改行・制御文字がある（[webhook] secret と同じ検査）。値は含めない。
	ErrInvalidSecret = errors.New("secret に改行・制御文字は使えません")
	// ErrInvalidID は ID の形が正しくない。
	ErrInvalidID = errors.New("通知先 ID の形が正しくありません")
)

// IDPrefix は通知先 ID の接頭辞。続けて 16 桁の小文字 hex（8 バイトの暗号学的乱数）。
const IDPrefix = "nd_"

var idRE = regexp.MustCompile(`^nd_[0-9a-f]{16}$`)

// ValidID は s が通知先 ID の形か。
func ValidID(s string) bool { return idRE.MatchString(s) }

// Destination は送り先 1 つ。
type Destination struct {
	ID        string
	Name      string
	URL       config.Secret // 値は Reveal だけで取り出す（ログ・エラー文に出さない）
	Secret    config.Secret // 署名の鍵。空なら署名を付けない（[webhook] secret と同じ）。値は Reveal だけで取り出す
	CreatedAt time.Time
}

// HasSecret は署名の鍵が設定されているか（一覧・応答に出すのはこの真偽だけ）。
func (d Destination) HasSecret() bool { return d.Secret != "" }

// Origin は URL の scheme://host[:port] だけ（一覧に見せる分。パス・クエリ・トークンは出さない）。
func (d Destination) Origin() string {
	u, err := url.Parse(d.URL.Reveal())
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Store は送り先のマスター。複数の goroutine から使える。
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open は path の SQLite を開く（無ければフォルダ 0700・ファイル 0600 で作り、表を作る）。
// now は登録の時刻（nil なら time.Now）。
func Open(path string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("通知先のフォルダを作れません: %w", err)
	}
	// 権限は SQLite に任せず、先に 0600 で作る（URL にトークンが入りうる）。
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // config が決めたデータのパス
	if err != nil {
		return nil, fmt.Errorf("通知先のデータベースを開けません: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("通知先のデータベースを開けません: %w", err)
	}
	// サーバーと CLI が同じファイルを開くので、書き込みの衝突は待つ（busy_timeout）。接続は 1 本にして、同じプロセス内の衝突を避ける。
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+pathEscape(path)+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("通知先のデータベースを開けません: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: now}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// pathEscape は file: の URI に入れるパス。? と # と % は URI の区切りなのでエスケープする。
func pathEscape(p string) string {
	return strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(p)
}

// Close はデータベースを閉じる。
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("通知先のデータベースの版を読めません: %w", err)
	}
	if v > schemaVersion {
		return fmt.Errorf("通知先のデータベースの版が新しすぎます（%d。この版は %d まで）", v, schemaVersion)
	}
	if v == schemaVersion {
		return nil
	}
	var err error
	if v == 0 {
		_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS notify_destinations (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL UNIQUE,
		url        TEXT NOT NULL,
		secret     TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`)
	} else { // 版 1（secret の列が無い）から
		_, err = s.db.ExecContext(ctx, `ALTER TABLE notify_destinations ADD COLUMN secret TEXT NOT NULL DEFAULT ''`)
	}
	if err == nil {
		_, err = s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
	}
	if err != nil {
		return fmt.Errorf("通知先の表を作れません: %w", err)
	}
	return nil
}

// Add は送り先を登録して返す。名前は 1〜64 字（前後の空白・制御文字なし）で重複しない。url は https（http はループバックだけ）。
// secret は署名の鍵（空なら署名を付けない。改行・制御文字なし）。
func (s *Store) Add(ctx context.Context, name, rawURL, secret string) (Destination, error) {
	if err := checkName(name); err != nil {
		return Destination{}, err
	}
	if rawURL == "" || config.CheckWebhookURL("url", rawURL) != nil {
		return Destination{}, ErrInvalidURL
	}
	if checkSecret(secret) != nil {
		return Destination{}, ErrInvalidSecret
	}
	id, err := newID()
	if err != nil {
		return Destination{}, err
	}
	d := Destination{ID: id, Name: name, URL: config.Secret(rawURL), Secret: config.Secret(secret), CreatedAt: s.now().UTC().Truncate(time.Second)}
	_, err = s.db.ExecContext(ctx, `INSERT INTO notify_destinations (id, name, url, secret, created_at) VALUES (?, ?, ?, ?, ?)`,
		d.ID, d.Name, rawURL, secret, d.CreatedAt.Format(time.RFC3339))
	switch {
	case err == nil:
		return d, nil
	case isUnique(err):
		return Destination{}, ErrDuplicateName
	}
	return Destination{}, fmt.Errorf("通知先を登録できません: %w", err)
}

// List は登録順（古い順）の送り先。
func (s *Store) List(ctx context.Context) ([]Destination, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, url, secret, created_at FROM notify_destinations ORDER BY created_at, rowid`)
	if err != nil {
		return nil, fmt.Errorf("通知先を読めません: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Destination
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("通知先を読めません: %w", err)
	}
	return out, nil
}

// Get は ID の送り先。無ければ ErrNotFound。
func (s *Store) Get(ctx context.Context, id string) (Destination, error) {
	if !ValidID(id) {
		return Destination{}, ErrInvalidID
	}
	d, err := scan(s.db.QueryRowContext(ctx, `SELECT id, name, url, secret, created_at FROM notify_destinations WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Destination{}, ErrNotFound
	}
	return d, err
}

// SetSecret は ID の送り先の署名の鍵を書き換える（空なら消して、署名を付けない送り先に戻す）。無ければ ErrNotFound。
// サーバーを止めずに、次の送信から効く。
func (s *Store) SetSecret(ctx context.Context, id, secret string) error {
	if !ValidID(id) {
		return ErrInvalidID
	}
	if checkSecret(secret) != nil {
		return ErrInvalidSecret
	}
	res, err := s.db.ExecContext(ctx, `UPDATE notify_destinations SET secret = ? WHERE id = ?`, secret, id)
	if err != nil {
		return fmt.Errorf("通知先の secret を書けません: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// Any は送り先が 1 件でも登録されているか。
func (s *Store) Any(ctx context.Context) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM notify_destinations)`).Scan(&has)
	return has, err
}

// Remove は ID の送り先を消す。無ければ ErrNotFound。
// まだ送っていない通知（outbox の項目・順番待ちの依頼）が消した送り先を指していても、デフォルトの送り先へは回さない（送らずに諦めて、ログに残す）。
func (s *Store) Remove(ctx context.Context, id string) error {
	if !ValidID(id) {
		return ErrInvalidID
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM notify_destinations WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("通知先を消せません: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

type scanner interface{ Scan(dest ...any) error }

func scan(r scanner) (Destination, error) {
	var d Destination
	var rawURL, secret, created string
	if err := r.Scan(&d.ID, &d.Name, &rawURL, &secret, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Destination{}, err
		}
		return Destination{}, fmt.Errorf("通知先を読めません: %w", err)
	}
	d.URL, d.Secret = config.Secret(rawURL), config.Secret(secret)
	d.CreatedAt, _ = time.Parse(time.RFC3339, created) // 自分が書いた形。読めなければゼロ値
	return d, nil
}

func checkName(name string) error {
	n := utf8.RuneCountInString(name)
	if n < 1 || n > MaxNameRunes || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) {
		return ErrInvalidName
	}
	return nil
}

// checkSecret は secret が [webhook] secret と同じ検査（改行・制御文字なし）を通るか。エラーに値は入れない。
func checkSecret(secret string) error { return config.CheckPlainLine("secret", secret) }

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("通知先 ID の乱数を作れません: %w", err)
	}
	return IDPrefix + hex.EncodeToString(b[:]), nil
}

// isUnique は UNIQUE 制約の違反か（modernc の error は "constraint failed: UNIQUE constraint failed: …" の文面を持つ）。
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
