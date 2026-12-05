package config

import (
	"fmt"
	"slices"
	"strings"
)

// AutoClose は [autoclose]（Issue #180 仕様 6）。自動クローズの対象から外すセッションとペインを、ペインの名前をコードに書かずに設定で決める。
// 既定は空（外すものなし）。
type AutoClose struct {
	// ExcludeSessions は丸ごと外すセッション名（sessions にある名前だけ）。
	ExcludeSessions []string
	// ExcludePanes は外すペイン（セッション名とセッション内の位置。固定名なら固定名）。
	ExcludePanes []PaneKey
}

// PaneKey はセッション名とセッション内の位置の組。
type PaneKey struct {
	Session string
	Pos     string
}

// Excluded は session のセッション内の位置 local のペインが、自動クローズの対象から外れているか。位置は大文字小文字を区別しない（ペイン引数の解決と同じ）。
func (a AutoClose) Excluded(session, local string) bool {
	if slices.Contains(a.ExcludeSessions, session) {
		return true
	}
	return slices.ContainsFunc(a.ExcludePanes, func(k PaneKey) bool {
		return k.Session == session && strings.EqualFold(k.Pos, local)
	})
}

// rawAutoClose は [autoclose] のキーそのまま。
type rawAutoClose struct {
	ExcludeSessions []string `toml:"exclude_sessions"`
	// ExcludePanes は "<セッション>:<セッション内の位置>"（例 "0:B3"）。
	ExcludePanes []string `toml:"exclude_panes"`
}

// buildAutoClose は [autoclose] を検証する。セッション名は sessions にあるものだけ。ペインは "<セッション>:<位置>" の形で、位置は空白・制御文字なし。
func buildAutoClose(r rawAutoClose, sessions []string) (AutoClose, error) {
	var a AutoClose
	for _, s := range r.ExcludeSessions {
		if !slices.Contains(sessions, s) {
			return AutoClose{}, fmt.Errorf("autoclose.exclude_sessions に sessions にない名前があります（%q。sessions: %q）", s, sessions)
		}
		a.ExcludeSessions = append(a.ExcludeSessions, s)
	}
	for _, v := range r.ExcludePanes {
		i := strings.IndexByte(v, ':') // tmux のセッション名に ':' は入らない
		if i <= 0 || i == len(v)-1 {
			return AutoClose{}, fmt.Errorf(`autoclose.exclude_panes は "<セッション>:<位置>"（例 "0:B3"）で書いてください（%q）`, v)
		}
		k := PaneKey{Session: v[:i], Pos: v[i+1:]}
		if !slices.Contains(sessions, k.Session) {
			return AutoClose{}, fmt.Errorf("autoclose.exclude_panes に sessions にないセッションがあります（%q。sessions: %q）", v, sessions)
		}
		if strings.ContainsFunc(k.Pos, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			return AutoClose{}, fmt.Errorf("autoclose.exclude_panes の位置に空白・制御文字は使えません（%q）", v)
		}
		a.ExcludePanes = append(a.ExcludePanes, k)
	}
	return a, nil
}
