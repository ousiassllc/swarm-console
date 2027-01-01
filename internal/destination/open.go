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
