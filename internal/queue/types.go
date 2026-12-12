// Package queue は dispatch_task の順番待ち（Issue #177。FR-DIS-11〜）を持つ。
// 待ちの一覧・空きペインの選択・予約（空き→予約中→作業中）・重複判定・永続化を、1 つのロック（Scheduler）で扱う。
// 送信そのもの（tmux の操作）はロックの外で行う。
package queue

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// State は一覧に出る状態。作業中（受理のあと）は一覧に出さず、ペインの state（working）で表す。
type State string

// 一覧に出る状態は 3 つだけ。starting は予約から受理（accepted）まで。
const (
	StateWaiting  State = "waiting"
	StateStarting State = "starting"
	StateFailed   State = "failed"
)

const (
	// IDPrefix は queue_id の接頭辞。続けて 32 桁の小文字 hex（16 バイトの暗号学的乱数）。
	IDPrefix = "q_"
	// FailedRetention は failed を一覧と重複判定に残す期間。
	FailedRetention = 7 * 24 * time.Hour
)

var idRE = regexp.MustCompile(`^q_[0-9a-f]{32}$`)

// ValidID は s が queue_id の形（q_ ＋ 32 桁の小文字 hex）か。
func ValidID(s string) bool { return idRE.MatchString(s) }

// NewID は新しい queue_id を作る。
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("queue_id の乱数を作れません: %w", err)
	}
	return IDPrefix + hex.EncodeToString(b[:]), nil
}

// Entry は 1 件の依頼。送信に要るもの（command・task・メモなど）は組み立て済みで持つ
// （指示文の {report_path} だけは送り先のペインが決まってから埋めるので、render は送るときに行う）。
type Entry struct {
	ID       string    `json:"queue_id"`
	QueuedAt time.Time `json:"queued_at"`
	State    State     `json:"state"`
	Session  string    `json:"session"`
	Repo     string    `json:"repo"`
	Base     string    `json:"base,omitempty"`
	Skill    string    `json:"skill"`
	Issues   []int     `json:"issues,omitempty"`
	PR       int       `json:"pr,omitempty"`
	PRs      []int     `json:"prs,omitempty"` // pr-batch の PR 番号（Issue #202。重複判定の鍵は順序なし）
	Head     string    `json:"head,omitempty"`
	Title    string    `json:"title"`
	Comment  string    `json:"comment,omitempty"`

	// 送信の内容（検証済み）。Model・Thinking は shell のペインを起動するときだけ使う。
	Agent      string                     `json:"agent"`
	Cwd        string                     `json:"cwd"`
	Model      string                     `json:"model,omitempty"`
	Thinking   string                     `json:"thinking,omitempty"`
	Profile    string                     `json:"profile"`
	Command    string                     `json:"command,omitempty"`
	Task       string                     `json:"task"`
	ExtraRules []string                   `json:"extra_rules,omitempty"`
	Note       map[string]json.RawMessage `json:"note,omitempty"`

	// Pane・PanePos は starting のとき予約中のペイン（tmux ID・位置）。failed には、送ろうとしたペインを残す。
	Pane      string     `json:"pane,omitempty"`
	PanePos   string     `json:"pane_pos,omitempty"`
	PaneLocal string     `json:"pane_local,omitempty"` // セッション内の位置（webhook の pane）
	FailedAt  *time.Time `json:"failed_at,omitempty"`
	Reason    string     `json:"reason,omitempty"`

	// SendingAt は送り始めた時刻（予約しただけなら nil）。送る直前に保存し、再起動のとき「送ったかもしれない」依頼を見分ける（Reconcile）。
	SendingAt *time.Time `json:"sending_at,omitempty"`
	// Resends は accepted: false のあとの自動の再送の回数（MaxResends まで）。保存するので、再起動でも戻らない。
	Resends int `json:"resends,omitempty"`
	// NoAutoClose は dispatch_task の autoclose: false（Issue #180 仕様 5）。受理しても自動クローズの対象にしない（同じペインで続きを流すとき）。
	// 既定（autoclose: true）を false のゼロ値で持つので、前の queue.json もそのまま読める。
	NoAutoClose bool `json:"no_autoclose,omitempty"`
	// NotifyID は dispatch_task の notify_id（通知先のマスターの ID。Issue #195）。空ならデフォルトの送り先（[webhook]）。
	// この依頼の queue.started・queue.failed・pane.idle_report は、この送り先だけに届ける。
	NotifyID string `json:"notify_id,omitempty"`
	// PluginDir は dispatch_task の plugin_dir（検証済みの実パス。Issue #203）。shell のペインを起動するときだけ --plugin-dir に渡す。重複判定の鍵には入れない。
	PluginDir string `json:"plugin_dir,omitempty"`
	// Front は先頭へ入れた（front: true・queue_move_front）依頼。次に先頭へ入れる依頼の位置（先頭へ入れた順）を決める（Issue #201）。
	Front bool `json:"front,omitempty"`
}

// Key は重複判定の鍵。repo + skill + （pr があれば pr、prs があれば prs、なければ issues を順序なしで正規化）。comment・title は見ない。
func (e *Entry) Key() string { return Key(e.Repo, e.Skill, e.Issues, e.PR, e.PRs) }

// Key は Entry.Key と同じ規則で鍵を作る。repo は大文字小文字を区別しない（GitHub と同じ）。
func Key(repo, skill string, issues []int, pr int, prs []int) string {
	target := "issues:" + joinSorted(issues)
	if pr != 0 {
		target = "pr:" + strconv.Itoa(pr)
	} else if len(prs) > 0 {
		target = "prs:" + joinSorted(prs)
	}
	return strings.ToLower(repo) + "\x00" + skill + "\x00" + target
}

func joinSorted(nums []int) string {
	sorted := slices.Clone(nums)
	slices.Sort(sorted)
	parts := make([]string, len(sorted))
	for i, n := range sorted {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func (e *Entry) clone() Entry {
	c := *e
	c.Issues = slices.Clone(e.Issues)
	c.PRs = slices.Clone(e.PRs)
	c.ExtraRules = slices.Clone(e.ExtraRules)
	if e.FailedAt != nil {
		t := *e.FailedAt
		c.FailedAt = &t
	}
	if e.SendingAt != nil {
		t := *e.SendingAt
		c.SendingAt = &t
	}
	if e.Note != nil {
		c.Note = make(map[string]json.RawMessage, len(e.Note))
		for k, v := range e.Note {
			c.Note[k] = slices.Clone(v)
		}
	}
	return c
}

// active は受理された（ペインが作業中の）依頼の重複判定用の記録。一覧には出さない。
// 受理したペインが idle・shell に戻るか消えるまで残す（working・asking・stalled など、それ以外の間は残す）。
type active struct {
	Key        string    `json:"key"`
	QueueID    string    `json:"queue_id"`
	Session    string    `json:"session"`
	Pane       string    `json:"pane"`
	PanePos    string    `json:"pane_pos"`
	AcceptedAt time.Time `json:"accepted_at"`

	// 以下は自動クローズの通知（pane.idle_report）に載せる、依頼の識別（Entry と同じ項目。comment・task・note は持たない）。
	Repo   string `json:"repo,omitempty"`
	Skill  string `json:"skill,omitempty"`
	Issues []int  `json:"issues,omitempty"`
	PR     int    `json:"pr,omitempty"`
	Title  string `json:"title,omitempty"`

	// NoAutoClose は受理したときの autoclose: false。idle に戻っても自動クローズの対象（closable）に移さない。
	NoAutoClose bool `json:"no_autoclose,omitempty"`
	// NotifyID は受理した依頼の通知先 ID（Entry.NotifyID と同じ。自動クローズの pane.idle_report の送り先）。
	NotifyID string `json:"notify_id,omitempty"`
	// Cwd は sweep_status が .sweep/ を探す作業フォルダ（古い記録には無い）。PluginDir は受理した依頼の plugin_dir（idle に戻ったとき panePlugin に覚える）。
	Cwd       string `json:"cwd,omitempty"`
	PluginDir string `json:"plugin_dir,omitempty"`
}

// panePlugin は plugin_dir つきで起動したエージェントが idle にいるペインの記録（Issue #203）。起動し直されたペインを取り違えないよう、そのときの pid と tmux サーバーの起動時刻を持つ。
type panePlugin struct {
	Pane        string `json:"pane"`
	Dir         string `json:"dir"`
	ServerStart string `json:"server_start"`
	AgentPID    int    `json:"agent_pid"`
}

// closable は自動クローズの対象（Issue #177 決定事項 7）：dispatch_task が受理して、ペインが idle に戻った（active から外れた）依頼。
// ペイン ID（%N）は tmux の再起動で使い回され、利用者がペインでエージェントを起動し直すこともあるので、
// idle に戻った時点の tmux サーバーの起動時刻とエージェントの pid を持ち、違っていれば（別のペインとみなして）外す。
// ペインごとに 1 件（同じペインへの新しい受理で置き換わる）。
type closable struct {
	active
	ServerStart string `json:"server_start"`
	AgentPID    int    `json:"agent_pid"`
	// Held は webhook が出さずに置いている pane.idle_report（HoldsIdleReport が true を返したとき）。無ければ nil。
	Held *HeldReport `json:"held,omitempty"`
	// Resumed は Held を置いたあと、ペインが動き出した（omp の再開など）間 true。Held は外さず、待つ上限にも数えない（通知は次の入力待ちで出す）。
	Resumed bool `json:"resumed,omitempty"`
	// TimedOut は wait_timeout の通知を出した（Held は外した）対象。続きの通知（閉じた・閉じない）は event_id を変えて出す。
	TimedOut bool `json:"timed_out,omitempty"`
}
