package destination

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // database/sql の "sqlite" ドライバ（cgo 不要。リリースは CGO_ENABLED=0）
)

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
	q.Set("_txlock", "immediate") // トランザクションは migrate だけ。BeginTx の時点で書き込みのロックを取る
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

// upgrades[v-1] は版 v の表を版 v+1 にする SQL。
var upgrades = []string{
	`ALTER TABLE notify_destinations ADD COLUMN secret TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE notify_destinations ADD COLUMN token TEXT NOT NULL DEFAULT ''`,
}

// migrate は版 0 なら表を作り、古い版なら足りない列を足す。書き換えは版の読み直しから 1 つの書き込みトランザクションにする
// （_txlock=immediate）ので、途中で落ちても半端な版は残らず、サーバーと CLI が同時に開いても同じ列を二度足さない。
// 今の版のファイルを開くだけなら、書き込みのロックは取らない。
func (s *Store) migrate(ctx context.Context) error {
	v, err := version(ctx, s.db)
	if err != nil || v == schemaVersion {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("通知先のデータベースを開けません: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // Commit のあとは何もしない
	// ロックを待つあいだに、もう一方のプロセスが書き換え終えていることがある。
	if v, err = version(ctx, tx); err != nil || v == schemaVersion {
		return err
	}
	var stmts []string
	if v == 0 {
		stmts = []string{`CREATE TABLE IF NOT EXISTS notify_destinations (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL UNIQUE,
		url        TEXT NOT NULL,
		secret     TEXT NOT NULL DEFAULT '',
		token      TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`}
	} else {
		stmts = upgrades[v-1:]
	}
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("通知先の表を作れません: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("通知先の表を作れません: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("通知先の表を作れません: %w", err)
	}
	return nil
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// version はファイルの版（PRAGMA user_version）。この版より新しいファイルはエラー。
func version(ctx context.Context, q rowQuerier) (int, error) {
	var v int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("通知先のデータベースの版を読めません: %w", err)
	}
	if v > schemaVersion {
		return 0, fmt.Errorf("通知先のデータベースの版が新しすぎます（%d。この版は %d まで）", v, schemaVersion)
	}
	return v, nil
}
