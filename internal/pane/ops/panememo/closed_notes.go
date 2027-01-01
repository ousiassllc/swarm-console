// Package panememo は ops.Operator がペインごとに覚えておくこと（サーバーのメモリだけ）を持つ。
package panememo

import "sync"

// ClosedNotes は pane_close がメモを履歴へ移したペインを覚えておく（サーバーのメモリだけ。Issue #180 仕様 8）。
//
// 同じペインへの 2 回目以降の pane_close（応答を受け取れずに呼び直した・同時に 2 本呼んだ）は、1 回目が移したあとなので
// 現行メモが無く、そのままでは note_archived: false になる。メモは失われていないのに「移せなかった」と読めてしまうので、
// そのペインのエージェントを閉じてから新しく動かしていない間は、1 回目に移したことを note_archived: true として返す。
//
// 印はペインがエージェントの動いている状態（idle など shell 以外）で pane_close・pane_start・dispatch を受けたとき、
// または tmux サーバーが起動し直したとき（ペイン ID が使い回される）に消える。
type ClosedNotes struct {
	mu sync.Mutex
	m  map[string]string // ペイン ID → 移したときの tmux サーバーの起動時刻
}

// NewClosedNotes は空の ClosedNotes を作る。
func NewClosedNotes() *ClosedNotes { return &ClosedNotes{m: map[string]string{}} }

// Mark は id のペインのメモを、起動時刻 serverStart の tmux サーバーで履歴へ移したことを覚える。
func (c *ClosedNotes) Mark(id, serverStart string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[id] = serverStart
}

// Forget は id の印を消す。
func (c *ClosedNotes) Forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, id)
}

// Archived は id のペインのメモを、同じ tmux サーバーで前の pane_close が履歴へ移したか。
func (c *ClosedNotes) Archived(id, serverStart string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.m[id]
	return ok && s == serverStart
}
