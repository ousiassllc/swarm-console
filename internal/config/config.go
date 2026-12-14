// Package config は config.toml・profiles.toml の読み込み・検証・既定値を扱う（ER §5・§6）。
package config

import (
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Config は検証済みの config.toml。Load（別ファイル）が組み立てる。
// 期間・パスはすべて既定値適用・`~` 展開・Clean 済み。
type Config struct {
	ListenAddr     string
	TmuxSocket     string
	Sessions       []string
	DefaultSession string
	DefaultLang    string // "ja" | "en"

	PollInterval     time.Duration
	SnapshotTTL      time.Duration
	StalledAfter     time.Duration
	LayoutWarningTTL time.Duration
	AcceptTimeout    time.Duration
	StartTimeout     time.Duration
	LockTimeout      time.Duration

	// UpdateCheck は serve の定期確認（FR-UPD-7）、UpdateAuto は見つけた新しい版への自己更新（FR-UPD-19）。
	// UpdateCheck が false なら UpdateAuto に関わらず確認も入れ替えもしない。
	UpdateCheck         bool
	UpdateCheckInterval time.Duration // 1h 以上
	UpdateAuto          bool

	// UsageCheck は serve が `omp usage --json` で使用状況を取るか（FR-REP-12・NFR-OPS-12）。UsageInterval は 1m 以上。
	// omp の更新確認（FR-REP-15）は UpdateCheck・UpdateCheckInterval に従う。
	UsageCheck    bool
	UsageInterval time.Duration

	// AutoClose は [autoclose]（Issue #180）。自動クローズの対象から外すセッション・ペイン。既定は空。
	AutoClose AutoClose
	// Ops は [ops]。dispatch（手動の投入）を呼べるクライアント。既定（キーなし）は全員。
	Ops Ops

	// Webhook は [webhook] と [webhook.sessions."<名前>"]（FR-STATE-1〜8）。送り先が 1 つも無ければオフ（既定）。
	Webhook Webhook

	TitlePrefix  string
	AllowedRoots []string
	DeniedPaths  []string
	FileRoots    []string
	DiskMounts   []string
	ReportDir    string

	// FileGetRoots は file_get が読んでよい根の追加分（既定は空。常に許すペインの cwd・ReportDir に足す）。
	// FileGetMaxBytes は file_get が返す 1 ファイルの上限（バイト。既定 DefaultFileGetMaxBytes）。
	FileGetRoots    []string
	FileGetMaxBytes int64

	// PluginRoots は dispatch_task の plugin_dir（Claude Code の plugin のフォルダ。Issue #203）を置いてよいフォルダ（その下だけ受ける）。
	// 既定は ~/.nefos-base/skills/。シンボリックリンク解決済み。
	PluginRoots []string

	// PaneNames は固定名。キーは "<セッション>:<ウィンドウ>.<ペイン番号>"、値は名前。
	PaneNames map[string]string
	// Agents は [agents.<name>] の上書き。キーは omp・claude・codex。
	Agents map[string]agent.Overrides

	// 設定フォルダ・データの場所（config.toml のキーではない。Load が決める）。
	ConfigDir        string // ~/.config/swarm-console
	TokensPath       string // ConfigDir/tokens.toml
	TemplatesDir     string // ConfigDir/templates
	NotesPath        string // ~/.local/share/swarm-console/notes.json
	ProfilesPath     string // ConfigDir/profiles.toml
	WebhookStatePath string // ~/.local/share/swarm-console/webhook-state.json（webhook の送信済みの台帳）
	QueuePath        string // ~/.local/share/swarm-console/queue.json（dispatch_task の順番待ち。Issue #177）
}

// Profile は dispatch の条件のひな形 1 つ。
type Profile struct {
	Name  string
	Rules []string
	// NoCommon が true のとき（profiles.toml の inherit_common = false）、共通の条件（[common]）を付けず、この Rules だけを条件にする。
	// 省略（false）は共通の条件を付ける（今までどおり）。ゼロ値が既存の挙動になるよう、既定 true の inherit_common を反転して持つ。
	NoCommon bool
	// OmitCommon は共通の条件のうち、この profile では付けない行（profiles.toml の omit_common）。共通の条件と文面が完全に一致する行を外す。
	// 一致する行が無ければ何もしない（共通を書き換えた profiles.toml でも組み込みの merge が起動できる）。
	OmitCommon []string
}

// Profiles は profiles.toml（または組み込みの初期値）。
type Profiles struct {
	Common   []string
	Profiles map[string]Profile
}
