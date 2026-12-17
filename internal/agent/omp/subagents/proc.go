package subagents

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// clockTicks は /proc/<pid>/stat の starttime の単位（Linux の USER_HZ。ユーザー空間では常に 100）。
const clockTicks = 100

// ProcessStart は pid のプロセスの起動時刻（/proc/<pid>/stat の starttime と /proc/stat の btime から）。読めなければ 0。
// procDir が空なら /proc（テストだけが替える）。
func ProcessStart(procDir string, pid int) time.Time {
	if procDir == "" {
		procDir = "/proc"
	}
	stat, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "stat")) //nolint:gosec // procDir は /proc（またはテストの替え）
	if err != nil {
		return time.Time{}
	}
	// comm は括弧の中（空白・括弧を含みうる）。最後の `)` の後ろが state（3 番目）から続く。starttime は 22 番目。
	i := strings.LastIndex(string(stat), ") ")
	if i < 0 {
		return time.Time{}
	}
	fields := strings.Fields(string(stat)[i+2:])
	if len(fields) < 20 {
		return time.Time{}
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return time.Time{}
	}
	sys, err := os.ReadFile(filepath.Join(procDir, "stat")) //nolint:gosec // 同上
	if err != nil {
		return time.Time{}
	}
	for _, l := range strings.Split(string(sys), "\n") {
		if v, ok := strings.CutPrefix(l, "btime "); ok {
			boot, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return time.Time{}
			}
			return time.Unix(boot, 0).Add(time.Duration(ticks) * time.Second / clockTicks)
		}
	}
	return time.Time{}
}
