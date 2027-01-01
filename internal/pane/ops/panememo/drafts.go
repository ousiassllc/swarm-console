package panememo

import (
	"sync"
	"time"
)

// Draft は貼ったが受理を確かめていない指示。入力欄に残っているかもしれない。
type Draft struct {
	Text  string
	Since time.Time // 貼る前の時刻（会話の記録は、これ以降を見る）
}

// Drafts は Draft をペインごとに覚える（サーバーのメモリだけ。Issue #258）。受理を確かめるか、入力欄を片付けたら消す。
// 覚えているペインに次の指示を貼るときは、先に入力欄を片付ける（残った指示と混ざって送られないように）。
type Drafts struct {
	mu sync.Mutex
	m  map[string]Draft
}

// NewDrafts は空の Drafts を作る。
func NewDrafts() *Drafts { return &Drafts{m: map[string]Draft{}} }

// Put は id のペインに貼った指示を覚える。
func (d *Drafts) Put(id string, v Draft) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.m[id] = v
}

// Get は id のペインに覚えている指示。
func (d *Drafts) Get(id string) (Draft, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	v, ok := d.m[id]
	return v, ok
}

// Forget は id の指示を忘れる。
func (d *Drafts) Forget(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.m, id)
}
