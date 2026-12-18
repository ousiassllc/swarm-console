package toolcalls

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// pid が開いているセッションの記録（root/<作業ディレクトリ>/<名前>.jsonl。/proc/<pid>/fd のリンク）を読む。記録の無い pid は空・見つからない。
func TestProbeReadsSessionOpenedByPID(t *testing.T) {
	base := t.TempDir()
	proc, root := filepath.Join(base, "proc"), filepath.Join(base, "sessions")
	dir := filepath.Join(root, "--work--")
	fd := filepath.Join(proc, "4242", "fd")
	for _, d := range []string{dir, fd} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	path := write(t, "s1.jsonl", userLine(1, "x"), callLine(2, "toolUse", toolCall("c1", "bash", `{"command":"ls"}`)), resultLine(3, "c1", false, "ok"))
	if err := os.Rename(path, filepath.Join(dir, "s1.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "s1.jsonl"), filepath.Join(fd, strconv.Itoa(5))); err != nil {
		t.Fatal(err)
	}
	p := Probe{ProcDir: proc, SessionsDir: root}
	page, err := p.ToolCalls(4242, 10, 0)
	if err != nil || page.LogID != "s1" || len(page.Calls) != 1 || page.Calls[0].Output != "ok" || page.Calls[0].ResultLine != 3 {
		t.Fatalf("ToolCalls = %+v, %v", page, err)
	}
	if tc, logID, ok, err := p.ToolOutput(4242, "c1"); err != nil || !ok || logID != "s1" || tc.Output != "ok" {
		t.Errorf("ToolOutput = %+v, %q, %v, %v", tc, logID, ok, err)
	}
	if page, err := p.ToolCalls(999, 10, 0); err != nil || len(page.Calls) != 0 || page.LogID != "" {
		t.Errorf("記録の無い pid = %+v, %v", page, err)
	}
	if _, _, ok, err := p.ToolOutput(999, "c1"); ok || err != nil {
		t.Errorf("記録の無い pid で ToolOutput ok=%v err=%v", ok, err)
	}
	if got := Probes(); len(got) != 1 || got["omp"] == nil {
		t.Errorf("Probes = %v", got)
	}
}
