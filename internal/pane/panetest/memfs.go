package panetest

import (
	"io/fs"
	"os"
	"path"
	"sort"
	"sync"
	"time"
)

// MemFS はメモリ上の pane.ReportFS。
type MemFS struct {
	mu    sync.Mutex
	files map[string][]byte
	dirs  map[string]os.FileMode
	modes map[string]os.FileMode
}

// NewMemFS は空のファイルシステムを作る。
func NewMemFS() *MemFS {
	return &MemFS{files: map[string][]byte{}, dirs: map[string]os.FileMode{}, modes: map[string]os.FileMode{}}
}

// Put はファイルを置く（空でもよい）。
func (m *MemFS) Put(p string, data string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[p] = []byte(data)
}

// Has はファイルがあるか。
func (m *MemFS) Has(p string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.files[p]
	return ok
}

// Files はファイルのパス一覧（昇順）。
func (m *MemFS) Files() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.files))
	for p := range m.files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// DirMode は MkdirAll で作ったディレクトリの権限。
func (m *MemFS) DirMode(p string) (os.FileMode, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	md, ok := m.dirs[p]
	return md, ok
}

type memInfo struct {
	name string
	size int64
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0o600 }
func (i memInfo) ModTime() time.Time { return time.Time{} }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }

// Lstat はファイルの情報（ディレクトリは対象外。リンクは持たない）。
func (m *MemFS) Lstat(p string) (fs.FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.files[p]
	if !ok {
		return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrNotExist}
	}
	return memInfo{path.Base(p), int64(len(d))}, nil
}

// ReadHead は内容の先頭（最大 max バイト）。
func (m *MemFS) ReadHead(p string, limit int) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.files[p]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
	}
	return d[:min(len(d), limit)], nil
}

// MkdirAll はディレクトリを記録する。
func (m *MemFS) MkdirAll(p string, perm os.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dirs[p] = perm
	return nil
}

// Rename はファイルを移す。
func (m *MemFS) Rename(from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.files[from]
	if !ok {
		return &fs.PathError{Op: "rename", Path: from, Err: fs.ErrNotExist}
	}
	delete(m.files, from)
	m.files[to] = d
	if md, ok := m.modes[from]; ok {
		delete(m.modes, from)
		m.modes[to] = md
	}
	return nil
}

// Chmod はファイルの権限を記録する（ファイルが無ければ ErrNotExist）。
func (m *MemFS) Chmod(p string, mode os.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[p]; !ok {
		return &fs.PathError{Op: "chmod", Path: p, Err: fs.ErrNotExist}
	}
	m.modes[p] = mode
	return nil
}

// Mode は Chmod で付けたファイルの権限。付けていなければ Put で置いたままの 0644 を返す。
func (m *MemFS) Mode(p string) os.FileMode {
	m.mu.Lock()
	defer m.mu.Unlock()
	if md, ok := m.modes[p]; ok {
		return md
	}
	return 0o644
}
