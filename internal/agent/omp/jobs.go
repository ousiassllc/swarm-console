package omp

import (
	"regexp"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

var _ agent.JobProbe = (*adapter)(nil)

// jobsLine は omp の画面が、バックグラウンドのジョブ・サービスの実行中を出す行。次のどれか（記号や括弧が前後に付いても当たる）。
//   - `waiting on 1 job` ・ `waiting on 2 services`（以前の表示）
//   - `Waiting for background job bg_1`（ジョブの完了を待っている間）
//   - `Stopped waiting · 1 background job still running`（待つのをやめたあとも動いている。N 件のときは `3 background jobs still running`）
//
// 完了した行（`Background job completed [bash] bg_1`）には当たらない。
// 画面の本文に同じ文が出ていても当たる（誤って「ジョブあり」になるだけで、閉じない側に倒れる）。
var jobsLine = regexp.MustCompile(`(?i)\b(?:waiting on [0-9]+ (?:background )?(?:job|service)s?|waiting for background jobs?|stopped waiting\W+[0-9]+ background jobs? still running)\b`)

// BackgroundJobs は画面のどこかに、ジョブを待っている行があるか。
func (a *adapter) BackgroundJobs(s agent.Screen) bool {
	for _, l := range s.Lines {
		if jobsLine.MatchString(l) {
			return true
		}
	}
	return false
}

// waitLine は omp の待機ツールの行（`▸ wait: Waiting for subagents`）。行頭の記号 1 字は付いても付かなくてもよい（Issue #218）。
var waitLine = regexp.MustCompile(`(?i)^\s*\S?\s*wait:\s*waiting for\b`)

// Waiting はステータス行より上の最後の本文の行が待機の行か。
func (a *adapter) Waiting(s agent.Screen) bool {
	lines := agent.TrimScreen(s.Lines)
	idx := a.statusIndex(lines)
	return idx >= 0 && agent.LastBodyLineMatches(lines, idx, waitLine)
}
