package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/destination"
)

// ErrNameInUse は Add の name が既に使われている（失効済みを含む）ときのエラー。errors.Is で判定する。
var ErrNameInUse = errors.New("名前が既に使われています")

// manageMu は tokens.toml の読み → 書きをプロセス内で直列化する。
// 別プロセスとは直列化されない（flock は lockTokens が取る。同じプロセスの goroutine 同士は flock では直列化されないので、こちらも要る）。
var manageMu sync.Mutex

// Add は新しいトークンを発行して tokens.toml に追記し、平文を返す。
// 読み → 書きは tokens.toml.lock の flock でプロセス間も直列化する（取れなければ何も書かずにエラー）。
// 平文は保存しない（返すだけ）。name は一意で、失効済みの名前も再利用できない。
// sessions があればそのセッションだけを許可する（allowed_sessions）。無ければキーを書かず、config の sessions すべてを許可する。
func Add(path, name string, scope Scope, now time.Time, sessions ...string) (string, error) {
	return AddWithNotify(path, name, scope, now, "", sessions...)
}

// AddWithNotify は Add に加えて、通知先の ID（notify_id。空なら未設定）も 1 回の書き込みで付ける。
// ID がマスターにあるかは呼び出し側が確かめる（ここは形だけ）。
func AddWithNotify(path, name string, scope Scope, now time.Time, notifyID string, sessions ...string) (string, error) {
	if err := checkNotifyID(notifyID); err != nil {
		return "", err
	}
	if len(sessions) > 0 {
		if err := checkAllowedSessions(sessions); err != nil {
			return "", err
		}
	}
	if err := ValidateName(name); err != nil {
		return "", err
	}
	if !validScope(scope) {
		return "", fmt.Errorf("scope は %s か %s にしてください", ScopeReport, ScopeOps)
	}
	unlock, err := lockTokens(path, true)
	if err != nil {
		return "", err
	}
	defer unlock()
	recs, err := readRecords(path)
	if err != nil {
		return "", err
	}
	for _, r := range recs {
		if r.Name == name {
			return "", fmt.Errorf("%w: %s（失効済みの名前も再利用できません）", ErrNameInUse, name)
		}
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("乱数を取得できません: %w", err)
	}
	plaintext := "sc_" + base64.RawURLEncoding.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(plaintext))
	recs = append(recs, record{
		Name:            name,
		Scope:           string(scope),
		Hash:            "sha256:" + hex.EncodeToString(sum[:]),
		CreatedAt:       now.Format(time.RFC3339),
		AllowedSessions: slices.Clone(sessions),
		NotifyID:        notifyID,
	})
	if err := writeRecords(path, recs); err != nil {
		return "", err
	}
	return plaintext, nil
}

// Revoke は name のトークンに revoked_at を付け、notify_id は消す。失効済みは SetNotify で外せないので、残すと、
// notify_id を知らない古い版に戻したときに tokens.toml 全体が読めなくなる。
// 存在しない名前・既に失効済みの名前はエラー。Add と同じロックで直列化する。
func Revoke(path, name string, now time.Time) error {
	return update(path, name, func(r *record) {
		r.RevokedAt = now.Format(time.RFC3339)
		r.NotifyID = ""
	})
}

// SetNotify は name のトークンの通知先の ID を書き換える（空なら解除）。
// 存在しない名前・失効済みの名前はエラー。Add と同じロックで直列化する。
func SetNotify(path, name, notifyID string) error {
	if err := checkNotifyID(notifyID); err != nil {
		return err
	}
	return update(path, name, func(r *record) { r.NotifyID = notifyID })
}

func checkNotifyID(id string) error {
	if id != "" && !destination.ValidID(id) {
		return destination.ErrInvalidID
	}
	return nil
}

// update は失効していない name のトークンを change で書き換える。
func update(path, name string, change func(*record)) error {
	unlock, err := lockTokens(path, false)
	if err != nil {
		return err
	}
	defer unlock()
	recs, err := readRecords(path)
	if err != nil {
		return err
	}
	for i := range recs {
		if recs[i].Name != name {
			continue
		}
		if recs[i].RevokedAt != "" {
			return fmt.Errorf("名前 %s は既に失効済みです", name)
		}
		change(&recs[i])
		return writeRecords(path, recs)
	}
	return fmt.Errorf("名前 %s のトークンはありません", name)
}

// ValidateName は token add の名前の形式を検査する（Add と同じ規則。`setup` が入力中に確かめるために使う）。
func ValidateName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("名前は %s に合う必要があります", namePattern)
	}
	return nil
}
