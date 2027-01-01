// Package pane はペイン台帳・位置解決・スナップショット・サンプラー・ロック・操作の実行を担うドメインの中心。
package pane

import (
	"context"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/host"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/reportvalues"
	"github.com/ousiassllc/swarm-console/internal/tmux"
)

// 警告コード（API 仕様 §5.1 panes_status）。
const (
	WarnLayoutChanged   = "layout_changed"
	WarnTmuxUnavailable = "tmux_unavailable"
	WarnSessionMissing  = "session_missing"
	WarnPaneUnreadable  = "pane_unreadable"
)

// Warning はスナップショットの警告。Session が空でなければそのセッションの警告
// （セッションを絞った応答にはそのセッションの分と Session が空のものだけを載せる）。
type Warning struct {
	Code    string
	Message string
	Session string
}

// Layout は panes_status の layout。Cols は段ごとの列数（上の段から）。
type Layout struct {
	Rows int
	Cols []int
}

// PaneState は 1 ペインのスナップショット上の状態（ER §4）。作ったあと変更しない。
type PaneState struct { //nolint:revive // render・tools が使う公開契約の名前
	ID        string // %12
	Pos       string // T1 / work:B2 / w1.T2（固定名があればそれ）。セッションを絞った応答（ForSession）では Local
	Local     string // セッション内の位置（接頭辞なし。T1 / w1.T2。固定名があればそれ）
	Fixed     bool   // pane_names の固定名が付いている（Local・GlobalPos とも固定名。セッションをまたいで一意）
	GlobalPos string // 接頭辞つきの位置。ForSession が Pos を Local に替えても、最終報告のファイル名はこれで決める
	Session   string
	Window    int
	PaneIndex int
	Top       int
	Left      int

	Agent         string // omp | claude | codex。"" は null
	AgentPID      int    // プロセス木から見つけたエージェントの pid。画面だけで決めたとき・エージェントなしは 0（会話の記録を読むのに使う。Issue #120）
	State         agent.State
	Title         string
	Cwd           string
	Elapsed       string // "42m"。"" は null
	Activity      string // 120 字で切り済み。"" は null
	ActivityTrunc bool   // 切ったか（JSON の pane の truncated になる）
	ChangedAgo    string // "20s"・"1h05m"。"" は null
	ScreenHash    string
	ChangedAt     time.Time
	ReportExists  bool
	Note          *notes.Summary // メモがなければ nil
	// PluginDir はこのペインのエージェント（claude）を plugin_dir つきで起動したときの plugin_dir（検証済みの実パス）。plugin なし・不明は ""（JSON ではキーごと出さない。Issue #210）。
	// スナップショットを作る pane は知らない。plugin_dir を覚えている queue の記録から、panes_status が返す直前に足す。
	PluginDir string
	// Reserved は専用のペイン（dispatch_task の依頼を流さない。pane_reserve。Issue #234）。専用でないペインは false（JSON ではキーごと出さない）。
	// スナップショットを作る pane は知らない。専用の指定を持つ queue から、panes_status が返す直前に足す（PluginDir と同じ）。
	Reserved bool
	// Subagents はこのペインのエージェントが動かしているサブエージェントの一覧（agent.SubagentProbe）。無い・読めないときは nil（JSON ではキーごと出さない。Issue #220）。
	// スナップショットを作る pane は読まない。panes_status が返す直前に足す（PluginDir と同じ）。
	Subagents []agent.Subagent
}

// Snapshot は不変のスナップショット。At が report の時刻になる。
type Snapshot struct {
	At   time.Time
	Host host.Status
	// 以下は FR-REP-10 の値。スナップショットを作るときにまとめて入れ、描画はこれだけを使う。
	Usage    reportvalues.Usage
	Omp      reportvalues.Omp
	Update   UpdateInfo
	Auth     []host.Auth // agent.Builtin の順
	Layout   Layout
	Panes    []PaneState // 位置順（セッション順 → ウィンドウ → 段 → 列）
	Warnings []Warning
	// TmuxSession は対象セッションのいずれかが存在するか（host_status.tmux_session）。
	TmuxSession bool
	// ServerStart は tmux サーバーの起動時刻（#{start_time}）。サーバーが無い・読めないときは ""。
	// ペイン ID（%N）は tmux の再起動で使い回されるので、webhook の台帳が再起動を見分けるのに使う。
	ServerStart string
}

// ReportPos は最終報告ファイル名（<位置>.md）に使う位置。セッションごとに別の名前になる（接頭辞つき）。
func (p *PaneState) ReportPos() string {
	if p.GlobalPos != "" {
		return p.GlobalPos
	}
	return p.Pos
}

// LocalPos はセッション内の位置（接頭辞なし）。Local が空（スナップショットを組み立てていない手組みの値）なら Pos。
func (p *PaneState) LocalPos() string {
	if p.Local != "" {
		return p.Local
	}
	return p.Pos
}

// Find は ID または位置（大文字小文字を区別しない）でペインを探す。
func (s *Snapshot) Find(arg string) (*PaneState, bool) { return findPane(s, arg) }

// Ref は解決済みのペイン参照。Pos は接頭辞つきの位置（最終報告のファイル名に使う）、Local はセッション内の位置。
// ReportArchive は Close のときだけ使う。自動クローズが閉じる前に最終報告の控えを置いたパスで、空でなければ pane_close は
// 最終報告を新しい archive/ ファイルへ移さず、この控えの場所へ移して置き換える（最終報告の archive/ を 1 つにする。Issue #182）。
type Ref struct {
	ID            string
	Pos           string
	Local         string
	ReportArchive string
}

// Tail は pane_tail の結果。
type Tail struct {
	Text      string
	Truncated bool
}

// Registry は読み取り側（機能要件 §4.1）。スナップショットが snapshot_ttl 以内ならキャッシュ、古ければ singleflight で取り直す。
type Registry interface {
	Current(ctx context.Context) (*Snapshot, error)
	// Refresh は強制再取得。
	Refresh(ctx context.Context) (*Snapshot, error)
	// Tail は最後の lines 行。raw=false なら Clean 済み（agent が unknown なら raw 相当）。
	// 1 行 500 字・全体 20,000 字で切り、切ったら Truncated。
	Tail(ctx context.Context, ref Ref, lines int, raw bool) (Tail, error)
	// Card は質問カード。asking でなければ (nil, nil)。agent が unknown なら apperr.UnsupportedAgent。
	Card(ctx context.Context, ref Ref) (*agent.Card, error)
}

// PickResult は ask_pick の結果。
type PickResult struct {
	OK         bool
	State      agent.State
	Picked     *agent.Option // 選んだ選択肢（text のときは nil）。answers で答えたときは nil（Answers を見る）
	CardClosed bool
	// Answers は answers で答えたときの、質問ごとの答え（質問の順）。n・text で答えたときは nil。
	Answers []PickedAnswer
}

// PickAnswer は ask_pick の answers の 1 つ（質問 1 つへの答え）。N・Ns・Text のどれか 1 つだけを入れる（Text は「その他」に打つ文字）。ただし Ns と Text は一緒に入れられる。
// Ns は複数選択の質問に、チェックを付ける番号をまとめて渡す（Issue #235）。ちょうどその番号だけにチェックが付いた状態で確定する。
// Ns と Text を一緒に入れると、そのチェックを付けたうえで「その他」に Text を入れて、1 問の答えとして確定する（Issue #237）。N は Ns・Text と一緒に入れない。
type PickAnswer struct {
	N    int
	Ns   []int
	Text string
}

// PickedAnswer は answers の 1 つを送った結果。Question は質問の番号（1 始まり）。選択肢を選んだときは Picked、「その他」に打ったときは Custom（本文は返さない）。
// チェックと「その他」を一緒に答えたときは、選択肢（Picked か Picks）と Custom の両方が入る。
// tern の画面で、会話の記録に確定した答えが複数選択で 2 つ以上の選択肢だったときは、Picked ではなく Picks に全部入れる（選択肢の順）。
type PickedAnswer struct {
	Question int
	Picked   *agent.Option
	Picks    []agent.Option
	Custom   bool
}

// SendResult は send_text の結果。Reaction・ReactionBasis は、すでに working・stalled のペインへ送ったときだけ入る（Issue #120）。
// idle のペインへの送信は、これまでどおり working になったかだけで受理を決め、Reaction は空。
type SendResult struct {
	OK       bool
	State    agent.State
	Accepted bool
	// Unknown は Enter を送ったが受理を確かめきれなかったこと（Accepted は false。失敗とは扱わない。Issue #258）。
	Unknown       bool
	Chars         int
	Reaction      agent.Reaction
	ReactionBasis string
}

// EscapeResult は send_escape の結果。
type EscapeResult struct {
	OK          bool
	State       agent.State
	Interrupted bool
}

// StartResult は pane_start の結果。
type StartResult struct {
	OK    bool
	State agent.State
	Agent string
	Cwd   string
	Title string // "agent: ..." 付きの最終タイトル
	// StartCommand は model・thinking を指定して起動したときだけ、実際に送った起動コマンドの 1 行（指定なしは ""）。
	StartCommand string
}

// CloseResult は pane_close の結果。
type CloseResult struct {
	OK           bool
	State        agent.State
	Steps        []string
	NoteArchived bool
}

// DispatchArgs は組み立て・検証済みの dispatch 入力。指示文は tools 層が render で作る。
type DispatchArgs struct {
	Agent string
	Cwd   string // shell のとき必須。検証済み（safety.CheckCWD 済み）
	Title string // shell のとき必須
	Text  string // 組み立て後の全文（8000 字以内・制御文字検証済み）
	// Start は shell のペインを起動するときの model・thinking（検証済み。idle のペインに指定すると start_options_not_applicable）。
	Start agent.StartOptions
	// DiscardUndelivered は、送れなかった（受理していない根拠がある）ときに、idle を確かめて入力欄の指示を捨てる。
	// 順番待ちの再送のあと（もう送り直さない回）で使う（Issue #258）。
	DiscardUndelivered bool
	// Confirm は貼らずに、前の Dispatch が受理を確かめきれなかった同じ Text を確かめ直す（DispatchResult.Undecided のあと）。
	Confirm bool
	// BeforePaste は検証が通り、指示文を貼る直前に 1 回呼ぶ（何も送らずに断ったときは呼ばない）。nil なら何もしない。
	BeforePaste func()
}

// DispatchResult は dispatch の結果。メモの保存は呼び出し側（tools）が行う。
type DispatchResult struct {
	OK       bool
	State    agent.State
	Accepted bool
	// Unknown は Enter を送ったが受理を確かめきれなかったこと（Accepted は false。失敗とは扱わない。Issue #258）。
	Unknown bool
	// NotDelivered は Unknown のうち、画面が idle で、送れていない根拠があること（会話の記録を読めて指示が無い・Enter のあとずっと画面が読めて
	// 作業中にならなかった・入力欄に指示が残っている）。順番待ちは受理されなかったものとして扱う。
	NotDelivered bool
	Started      bool
	// Sent は指示文を実際に貼り付けて Enter を送ったか。呼び出し側はこれでメモの保存と sent を決める
	// （スナップショットが古くて shell と見た idle のペインでも、貼ったなら true）。
	Sent bool
	// StartCommand は shell から起動し、model・thinking を指定したときだけ、実際に送った起動コマンドの 1 行（それ以外は ""）。
	StartCommand string
}

// Ops は操作側（機能要件 §4.2）。どの操作も同じペインについて排他（lock_timeout 超過で apperr.BusyTimeout）。
// 事前条件を満たさなければ何も送らず *apperr.Error を返す。送信後に期待どおりでなければ OK=false と現在の State を返す。
type Ops interface {
	PickAsk(ctx context.Context, ref Ref, n int, text string) (PickResult, error)
	// PickAnswers は質問フォームの質問を最初から順に、answers で全部答えて Submit まで進める（Issue #185）。
	PickAnswers(ctx context.Context, ref Ref, answers []PickAnswer) (PickResult, error)
	SendText(ctx context.Context, ref Ref, text string) (SendResult, error)
	Escape(ctx context.Context, ref Ref) (EscapeResult, error)
	Start(ctx context.Context, ref Ref, agentName, cwd, title string, opts agent.StartOptions) (StartResult, error)
	Close(ctx context.Context, ref Ref) (CloseResult, error)
	Dispatch(ctx context.Context, ref Ref, a DispatchArgs) (DispatchResult, error)
}

// NoteStore は pane が使うメモ側の口（notes.Store のうち pane が使う部分）。
type NoteStore interface {
	Summaries() map[string]notes.Summary
	Archive(ctx context.Context, meta notes.ArchiveMeta, closedBy string) (bool, error)
	// Log は note_log と同じ検証で 1 行足す（send_escape の自動記録）。
	Log(ctx context.Context, paneID, text string) (int, error)
	ReconcileServer(ctx context.Context, start string) (int, error)
}

// Tmux は pane が使う tmux 側の口（tmux.Client が実装する）。
type Tmux interface {
	// ListPanes は sessions の全ペインを返す。存在しないセッションはエラーにせず結果に含めない。
	ListPanes(ctx context.Context, sessions []string) ([]tmux.PaneInfo, error)
	// Capture は画面の最後から lines 行を capture-pane -p（ANSI なし、折り返し結合なし）で返す。
	Capture(ctx context.Context, id string, lines int) (string, error)
	// PaneMeta は id のペインのシェルの PID とタイトルを返す。tern の画面（TSP）のペインかの判定に使う（Issue #121）。
	PaneMeta(ctx context.Context, id string) (tmux.PaneMeta, error)
	// SendKeys は tmux のキー名（Up・Down・Enter・Escape・数字など）を send-keys する。
	SendKeys(ctx context.Context, id string, keys ...string) error
	// SendLiteral は send-keys -l で文字列をそのまま送る（制御文字は呼び出し側で除外済み）。
	SendLiteral(ctx context.Context, id, text string) error
	// Paste は load-buffer -（標準入力・一意なバッファ名）＋ paste-buffer -p -d で bracketed paste する。失敗・中断したときは自分が作ったバッファを delete-buffer で消す。
	Paste(ctx context.Context, id, text string) error
	// SetTitle は select-pane -T。
	SetTitle(ctx context.Context, id, title string) error
	// ServerStart は #{start_time}（tmux サーバーの起動時刻）。サーバーが無ければ ""。
	ServerStart(ctx context.Context) (string, error)
	// Version は tmux -V の出力。
	Version(ctx context.Context) (string, error)
}
