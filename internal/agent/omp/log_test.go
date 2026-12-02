package omp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Issue #113: omp のログ（~/.omp/logs/omp.<日付>.<pid>.log）から、作業の跡の最後の時刻を読む。

func entry(ts, msg string) string {
	return `{"timestamp":"` + ts + `","level":"debug","pid":1,"message":"` + msg + `","provider":"anthropic"}` + "\n"
}

func writeLog(t *testing.T, dir, name string, lines ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLastWorkReadsModelCallsOnly(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "omp.2026-11-20.4242.log",
		entry("2026-11-20T15:10:36.606+09:00", "Usage fetch requested"),
		entry("2026-11-20T15:10:41.065+09:00", "Provider in-flight limit wait completed"),
		entry("2026-11-20T15:11:00.192+09:00", "Provider in-flight limit blocked request"),
		"not json\n",
		entry("2026-11-20T15:15:37.637+09:00", "Usage fetch queued"),
		entry("2026-11-20T15:15:38.087+09:00", "codex-auto-reset: plan"),
	)
	a := &adapter{logDir: dir}
	since := time.Date(2026, 11, 20, 15, 10, 48, 0, time.FixedZone("", 9*3600))

	at, ok := a.LastWork(4242, since)
	want := time.Date(2026, 11, 20, 15, 11, 0, 192_000_000, time.FixedZone("", 9*3600))
	if !ok || !at.Equal(want) {
		t.Fatalf("LastWork = %v, %v, want %v（定期の Usage fetch などは数えない）", at, ok, want)
	}
	if _, ok := a.LastWork(4242, want.Add(time.Millisecond)); ok {
		t.Error("since より後に作業の行が無いのに ok")
	}
}

// 起動中の行や定期の更新だけのログは、作業の跡ではない（起動したまま止まっているペインを working にしない）。
func TestLastWorkIgnoresIdleNoise(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "omp.2026-11-20.77.log",
		entry("2026-11-20T15:10:36.606+09:00", "Usage fetch requested"),
		entry("2026-11-20T15:10:37.100+09:00", "claude-auto-reset: plan"),
		entry("2026-11-20T15:10:38.094+09:00", "MCP prompt commands refreshed"),
	)
	if at, ok := (&adapter{logDir: dir}).LastWork(77, time.Time{}); ok {
		t.Fatalf("作業していないログで ok: %v", at)
	}
}

// pid が違うログ（末尾が同じ数字で終わる別の pid を含む）は読まない。ログが無い・ディレクトリが無いときは ok=false。
func TestLastWorkMatchesExactPid(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "omp.2026-11-20.1242.log", entry("2026-11-20T15:11:00.000+09:00", "Provider in-flight limit wait completed"))
	a := &adapter{logDir: dir}
	if _, ok := a.LastWork(242, time.Time{}); ok {
		t.Error("別の pid（1242）のログを読んだ")
	}
	if _, ok := a.LastWork(1242, time.Time{}); !ok {
		t.Error("pid 1242 のログを読めない")
	}
	if _, ok := (&adapter{logDir: filepath.Join(dir, "none")}).LastWork(1242, time.Time{}); ok {
		t.Error("ディレクトリが無いのに ok")
	}
}

// 大きなログは末尾だけを読む。先頭の古い作業の行は見ず、末尾の新しい行を拾う。
func TestLastWorkReadsOnlyTailOfLargeLog(t *testing.T) {
	dir := t.TempDir()
	filler := strings.Repeat(entry("2026-11-20T15:00:00.000+09:00", "Usage fetch queued"), logTailBytes/90)
	writeLog(t, dir, "omp.2026-11-20.9.log",
		entry("2026-11-20T14:00:00.000+09:00", "Provider in-flight limit wait completed"), // 先頭（読まない）
		filler,
		entry("2026-11-20T15:30:00.000+09:00", "Provider in-flight limit wait completed"),
	)
	at, ok := (&adapter{logDir: dir}).LastWork(9, time.Time{})
	if !ok || at.Hour() != 15 || at.Minute() != 30 {
		t.Fatalf("末尾の行を拾えない: %v %v", at, ok)
	}
}

// 日付をまたいで同じ pid のログが複数あるとき、作業の行は古い日付のログにだけあることがある（受理が前の日の夜、完了後に日付が変わって新しいログには起動時の行しか無い）。
// 更新が新しいログ 1 つだけを読むと、作業の行が見つからず「ログを読めない」になって自動クローズが永久に閉じない。
func TestLastWorkReadsEveryLogOfSamePidAcrossDates(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "omp.2026-12-01.3231339.log",
		entry("2026-12-01T23:23:49.742+09:00", "title-generator: fork reply"),
	)
	writeLog(t, dir, "omp.2026-12-02.3231339.log", // 更新は新しいが、作業の行は無い
		entry("2026-12-02T09:04:04.988+09:00", "Usage fetch requested"),
	)
	old := time.Date(2026, 12, 1, 23, 59, 0, 0, time.FixedZone("", 9*3600))
	newer := old.Add(9*time.Hour + 5*time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "omp.2026-12-01.3231339.log"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "omp.2026-12-02.3231339.log"), newer, newer); err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 12, 1, 23, 23, 37, 0, time.FixedZone("", 9*3600))
	at, ok := (&adapter{logDir: dir}).LastWork(3231339, since)
	want := time.Date(2026, 12, 1, 23, 23, 49, 742_000_000, time.FixedZone("", 9*3600))
	if !ok || !at.Equal(want) {
		t.Fatalf("LastWork = %v, %v, want %v（古い日付のログの作業の行を読む）", at, ok, want)
	}
}

// 両方のログに作業の行があれば、いちばん新しい行を返す。since より前に止まったログは読まない。
func TestLastWorkTakesLatestAcrossLogsAndSkipsStaleOnes(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "omp.2026-12-01.50.log", entry("2026-12-01T23:50:00.000+09:00", "Provider in-flight limit wait completed"))
	writeLog(t, dir, "omp.2026-12-02.50.log", entry("2026-12-02T00:10:00.000+09:00", "Provider in-flight limit wait completed"))
	writeLog(t, dir, "omp.2026-11-30.50.log", entry("2026-11-30T10:00:00.000+09:00", "Provider in-flight limit wait completed"))
	jst := time.FixedZone("", 9*3600)
	for name, mt := range map[string]time.Time{
		"omp.2026-11-30.50.log": time.Date(2026, 11, 30, 10, 0, 0, 0, jst),
		"omp.2026-12-01.50.log": time.Date(2026, 12, 1, 23, 50, 0, 0, jst),
		"omp.2026-12-02.50.log": time.Date(2026, 12, 2, 0, 10, 0, 0, jst),
	} {
		if err := os.Chtimes(filepath.Join(dir, name), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	a := &adapter{logDir: dir}
	at, ok := a.LastWork(50, time.Date(2026, 12, 1, 23, 0, 0, 0, jst))
	if !ok || !at.Equal(time.Date(2026, 12, 2, 0, 10, 0, 0, jst)) {
		t.Fatalf("LastWork = %v, %v, want 2026-12-02T00:10", at, ok)
	}
	if _, ok := a.LastWork(50, time.Date(2026, 12, 2, 0, 11, 0, 0, jst)); ok {
		t.Error("since より後に作業の行が無いのに ok")
	}
}
