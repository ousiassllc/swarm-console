package toolkit

import (
	"io"
	"log/slog"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/host"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/safety"
)

// Deps はツールが使う依存。Registry・Ops・Notes・Host は差し替えられる（テストではフェイク）。
type Deps struct {
	Cfg       *config.Config
	Registry  pane.Registry
	Ops       pane.Ops
	Notes     notes.Store
	Safety    *safety.Policy
	Host      host.Host
	Profiles  *config.Profiles
	Templates *render.Templates
	Queue     *queue.Scheduler // dispatch_task の順番待ち・ペインの予約（dispatch と共通のロック。Issue #177）
	// Adapters はアダプタ名 → アダプタ。panes_status がサブエージェントの一覧を読むのに使う（agent.SubagentProbe。Issue #220）。nil なら一覧は載らない。
	Adapters map[string]agent.Adapter
	// ToolProbes はエージェント名 → ツール呼び出しの読み取り（pane_tool_calls・pane_tool_output。Issue #227）。載っていないエージェントのペインは unsupported_agent。nil なら全部 unsupported_agent。
	ToolProbes map[string]agent.ToolCallProbe
	// Destinations は完了通知の送り先のマスター（notify_add・notify_list・notify_remove・dispatch_task の notify_id。Issue #195）。
	Destinations *destination.Store
	Clock        clock.Clock // nil なら clock.Real
	Logger       *slog.Logger
	FileGet      *FileGetHooks // テスト専用。本番は nil
}

// FileGetHooks は file_get の競合（確認のあとの差し替え・肥大化）と読み取り量をテストで起こす・見るための差し込み点。
// 本番の配線では nil のまま使う。各フィールドは nil なら何もしない。
type FileGetHooks struct {
	// BeforeOpen は確認のあと、open の直前に呼ばれる（途中のディレクトリの差し替えを起こす）。
	BeforeOpen func(resolved string)
	// WrapReader は開いたファイルの確認のあと、読み取りの直前に呼ばれ、返した Reader から読む
	// （ファイルを大きくする・読んだバイト数を数える）。
	WrapReader func(r io.Reader) io.Reader
}

// Env はハンドラが共有する、既定値を埋めた依存。
type Env struct {
	Deps
	Detect notes.SecretDetector
}

// Now は現在時刻。
func (e *Env) Now() time.Time { return e.Clock.Now() }
