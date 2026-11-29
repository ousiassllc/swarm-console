package omp

import (
	"regexp"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

var _ agent.JobProbe = (*adapter)(nil)

// jobsLine は omp の画面が、バックグラウンドのジョブ・サービスの実行中を出す行（`<記号> waiting on 1 job`）。
// 画面の本文に同じ文が出ていても当たる（誤って「ジョブあり」になるだけで、閉じない側に倒れる）。
var jobsLine = regexp.MustCompile(`(?i)\bwaiting on [0-9]+ (?:background )?(?:job|service)s?\b`)

// BackgroundJobs は画面のどこかに、ジョブを待っている行があるか。
func (a *adapter) BackgroundJobs(s agent.Screen) bool {
	for _, l := range s.Lines {
		if jobsLine.MatchString(l) {
			return true
		}
	}
	return false
}
