// Package taskstart は dispatch_task の model・thinking の検証と、omp のときの省略時の既定を持つ。
package taskstart

import (
	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// dispatch_task の model・thinking の既定（omp のとき。Issue #177 決定事項 13）。
const (
	defaultModel    = "anthropic/claude-sonnet-5-5"
	defaultThinking = "high"
)

// Options は model・thinking を検証して返す。omp のときだけ省略時の既定（anthropic/claude-sonnet-5-5・high）を使う
// （claude・codex には omp のモデル名も thinking（codex は不可）も合わないので、指定された分だけ渡す）。
func Options(agentName string, model, thinking *string) (agent.StartOptions, error) {
	if agentName == "omp" {
		if model == nil {
			m := defaultModel
			model = &m
		}
		if thinking == nil {
			t := defaultThinking
			thinking = &t
		}
	}
	opts, err := agent.NewStartOptions(agentName, model, thinking)
	if err != nil {
		return opts, apperr.As(err)
	}
	return opts, nil
}
