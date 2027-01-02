// Package notes はペインごとのメモと履歴（notes.json）を扱う（ER §2）。
package notes

import "time"

// Summary は panes_status・report に出すメモの要約（FR-NOTE-3）。
type Summary struct {
	From      string   `json:"from,omitempty"`
	Origin    string   `json:"origin,omitempty"`
	StartedBy string   `json:"started_by,omitempty"`
	Repo      string   `json:"repo,omitempty"`
	Items     []string `json:"items,omitempty"`
	Next      string   `json:"next,omitempty"`
	Model     string   `json:"model,omitempty"`
	Thinking  string   `json:"thinking,omitempty"`
	// AcceptedVia は最後に受理した投入の経路（task | manual。無ければ出さない）。
	AcceptedVia string `json:"accepted_via,omitempty"`
	// NotifyTo は最後に受理した投入の通知先 ID（dispatch_task の notify_id、無ければ呼び出しのトークンの通知先。どちらも無ければ出さない。Issue #195・#198）。
	NotifyTo string `json:"notify_to,omitempty"`
}

// NotifyID は最後に送った指示の通知先 ID（s が nil・無いときは ""）。dispatch_task が通知先（依頼の notify_id、無ければトークンの通知先）つきで送ったときだけ入り、次の指示（通知先なしの依頼・手で流した dispatch）で入れ替わる。
func (s *Summary) NotifyID() string {
	if s == nil {
		return ""
	}
	return s.NotifyTo
}

// IsZero は要約が空かを返す。
func (s Summary) IsZero() bool {
	return s.From == "" && s.Origin == "" && s.StartedBy == "" && s.Repo == "" && len(s.Items) == 0 && s.Next == "" && s.Model == "" && s.Thinking == "" &&
		s.AcceptedVia == "" && s.NotifyTo == ""
}

// ArchiveMeta は履歴へ移すときに添える、閉じたときのペイン情報（ER §2.4）。
type ArchiveMeta struct {
	PaneID string
	Pos    string
	Agent  string // "" は null
	Title  string
	At     time.Time
}

// closed_by の値。
const (
	ClosedByPaneClose   = "pane_close"
	ClosedByVanished    = "vanished"
	ClosedByTmuxRestart = "tmux_restart"
)
