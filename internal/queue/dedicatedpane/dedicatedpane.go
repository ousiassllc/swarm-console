// Package dedicatedpane は専用のペイン（Issue #234。API では reserved）の記録。queue.json の dedicated_panes になる。
// 専用のペインは、利用者が手で使うペイン。dispatch_task の依頼を流す先に選ばず、自動クローズの対象にもしない。
// tmux の ID（%12）は tmux の再起動で使い回されるので、セッション名とセッション内の位置（固定名なら固定名）で持つ。位置は大文字小文字を区別しない。
package dedicatedpane

import (
	"slices"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Key は専用のペイン 1 つ（セッション名とセッション内の位置）。
type Key struct {
	Session string `json:"session"`
	Pos     string `json:"pos"`
}

// Records は専用のペインの一覧。
type Records []Key

func (k Key) is(session, local string) bool {
	return k.Session == session && strings.EqualFold(k.Pos, local)
}

// Has は session のセッション内の位置 local のペインが専用か。
func (rs Records) Has(session, local string) bool {
	return slices.ContainsFunc(rs, func(k Key) bool { return k.is(session, local) })
}

// Set は専用の指定を on にした（外した）新しい一覧と、変わったかを返す。rs は書き換えない。
func (rs Records) Set(session, local string, on bool) (Records, bool) {
	if rs.Has(session, local) == on {
		return rs, false
	}
	if on {
		return append(slices.Clone(rs), Key{Session: session, Pos: local}), true
	}
	return slices.DeleteFunc(slices.Clone(rs), func(k Key) bool { return k.is(session, local) }), true
}

// Of は snap のペインのうち専用のものの ID。
func (rs Records) Of(snap *pane.Snapshot) map[string]bool {
	out := map[string]bool{}
	for i := range snap.Panes {
		if p := &snap.Panes[i]; rs.Has(p.Session, p.LocalPos()) {
			out[p.ID] = true
		}
	}
	return out
}
