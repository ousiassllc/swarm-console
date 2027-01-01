package closerig

import (
	"context"
	"slices"
	"sync"

	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
)

// FakeNotes は autoclose.NoteSource。メモと、残されたログの行を持つ。
type FakeNotes struct {
	mu   sync.Mutex
	Note *notes.Note
	logs []string
}

// Get はメモの写しを返す。
func (n *FakeNotes) Get(string) (*notes.Note, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.Note == nil {
		return nil, false
	}
	c := *n.Note
	return &c, true
}

// Log は行を記録する。
func (n *FakeNotes) Log(_ context.Context, _, text string) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.logs = append(n.logs, text)
	return len(n.logs), nil
}

// LogLines は残されたログの行。
func (n *FakeNotes) LogLines() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.logs)
}

// FakeArchiver は archive.Archiver。呼び出しを数え、errs の順に失敗を返す（尽きたら成功。成功のときは inner に任せる）。
// dropNote なら、成功してもメモの控えのパスを返さない（控えが取れたと確かめられない）。
type FakeArchiver struct {
	mu        sync.Mutex
	Inner     archive.Archiver
	Errs      []error
	DropNote  bool
	calls     int
	Discarded []archive.Result
}

// Archive は archive.Archiver の実装。
func (a *FakeArchiver) Archive(ctx context.Context, req archive.Request) (archive.Result, error) {
	a.mu.Lock()
	a.calls++
	var err error
	if len(a.Errs) > 0 {
		err, a.Errs = a.Errs[0], a.Errs[1:]
	}
	drop := a.DropNote
	a.mu.Unlock()
	if err != nil {
		return archive.Result{}, err
	}
	res, err := a.Inner.Archive(ctx, req)
	if drop {
		res.Note = ""
	}
	return res, err
}

// Discard は呼び出しを記録して inner に任せる。
func (a *FakeArchiver) Discard(res archive.Result) error {
	a.mu.Lock()
	a.Discarded = append(a.Discarded, res)
	a.mu.Unlock()
	return a.Inner.Discard(res)
}

// CallCount は Archive の回数。
func (a *FakeArchiver) CallCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}
