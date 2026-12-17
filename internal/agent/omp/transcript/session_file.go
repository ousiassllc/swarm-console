package transcript

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SessionFile は pid の omp が開いているセッションの記録。無ければ ""。
// procDir は /proc（空なら /proc）、root は omp のセッションの記録の置き場（空なら ~/.omp/agent/sessions）。どちらもテストだけが替える。
// 開いているファイルは /proc/<pid>/fd で分かる。親のセッションの直下の記録だけを選ぶ（助言役の __advisor.jsonl やサブエージェントの記録は、セッションの名前のフォルダの中にある）。
func SessionFile(procDir, root string, pid int) string {
	if procDir == "" {
		procDir = "/proc"
	}
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(home, ".omp", "agent", "sessions")
	}
	fdDir := filepath.Join(procDir, strconv.Itoa(pid), "fd")
	fds, err := os.ReadDir(fdDir)
	if err != nil {
		return ""
	}
	var best string
	var bestTime time.Time
	for _, fd := range fds {
		target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
		if err != nil || !isSessionFile(root, target) {
			continue
		}
		info, err := os.Stat(target)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if best == "" || info.ModTime().After(bestTime) {
			best, bestTime = target, info.ModTime()
		}
	}
	return best
}

// isSessionFile は path が root/<フォルダ>/<名前>.jsonl の形（__ で始まる補助の記録でない）かを返す。
func isSessionFile(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 2 || parts[0] == ".." {
		return false
	}
	return strings.HasSuffix(parts[1], ".jsonl") && !strings.HasPrefix(parts[1], "__")
}
