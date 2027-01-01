package app

import (
	"fmt"
	"log/slog"
	"os"

	_ "github.com/ousiassllc/swarm-console/internal/agent/allagents" // 組み込みアダプタの登録（FR-AD-4）

	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/reportvalues"
)

// valuesSource は pane.Values。omp の使用状況・更新確認（収集器）と、swarm-console 自身の更新状態（updateRuntime）を束ねる。
type valuesSource struct {
	*reportvalues.Collector
	up *updateRuntime
}

func (v valuesSource) UpdateInfo() pane.UpdateInfo { return v.up.UpdateInfo() }

// newValuesCollector は `omp usage --json`・`omp update --check` の収集器を作る（NFR-OPS-12）。
// 実行ファイルは `[agents.omp] command` の先頭の語（既定 omp）。テストは UpdateEnv で Runner を差し替える。
func newValuesCollector(cfg *config.Config, logger *slog.Logger, o options) (*reportvalues.Collector, error) {
	env := o.env
	home := env.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("ホームフォルダを決められません: %w", err)
		}
		home = h
	}
	runner := env.ValuesRunner
	if runner == nil {
		var command string
		if ov, ok := cfg.Agents["omp"]; ok && ov.Command != nil {
			command = *ov.Command
		}
		runner = &reportvalues.ExecRunner{Command: command, Home: home}
	}
	var clk clock.Clock = clock.Real{}
	switch {
	case env.ValuesClock != nil:
		clk = env.ValuesClock
	case env.Clock != nil:
		clk = env.Clock
	}
	return reportvalues.New(reportvalues.Options{
		Runner: runner, Clock: clk, Logger: logger,
		UsageCheck: cfg.UsageCheck, UsageInterval: cfg.UsageInterval,
		OmpCheck: cfg.UpdateCheck, OmpInterval: cfg.UpdateCheckInterval,
		UsageFirstDelay: env.ValuesFirstDelay, OmpFirstDelay: env.ValuesFirstDelay,
	}), nil
}
