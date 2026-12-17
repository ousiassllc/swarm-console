package agent

import "time"

// SubagentState はサブエージェント 1 件の状態（SubagentProbe）。
type SubagentState string

// サブエージェントの状態。running 以外は、動いていない。
const (
	// SubagentRunning は番の途中で、エージェントのプロセスが生きている間に記録が書かれている。
	SubagentRunning SubagentState = "running"
	// SubagentDone は最終の応答（stopReason=stop）で終わった。
	SubagentDone SubagentState = "done"
	// SubagentAborted は中断で終わった。
	SubagentAborted SubagentState = "aborted"
	// SubagentError は失敗で終わった。
	SubagentError SubagentState = "error"
	// SubagentStopped は番の途中のまま止まった（親が終了した・プロセスが落ちた）。長さの上限など知らない stopReason もここに入れる。
	SubagentStopped SubagentState = "stopped"
)

// Subagent は、ペインのエージェントが動かしているサブエージェント 1 件（SubagentProbe。Issue #220）。
// 親子関係は Parent で表し（孫は子の ID を持つ）、一覧は平らに返す。
type Subagent struct {
	// Agent はどのエージェントのサブエージェントか（アダプタ名。omp・claude）。panes_status の agent と同じ値。
	Agent string
	// ID は一覧の中で一意（omp は記録のファイル名の `.jsonl` を除いたもの。孫は `<親の ID>.<名前>`）。Name は表示用の名前（ID の最後の部分）。
	ID   string
	Name string
	// Parent は親のサブエージェントの ID。ペインのエージェント本体の直下なら空。
	Parent string
	State  SubagentState
	// Stage・Pct はサブエージェント自身が報告した段階と進捗（%。0〜100）。報告が無ければ空・nil。
	Stage string
	Pct   *int
	// StartedAt・UpdatedAt は記録の最初と最後のやり取りの時刻。Elapsed は running なら StartedAt から now まで、それ以外は StartedAt から UpdatedAt まで。
	StartedAt time.Time
	UpdatedAt time.Time
	Elapsed   time.Duration
	// CtxTokens は最後のモデル呼び出しのトークン数（会話の大きさの目安。窓の大きさは分からないので割合にはしない）。
	CtxTokens int
	// CostUSD はこのサブエージェントのモデル呼び出しの費用の合計（米ドル）。
	CostUSD float64
	// Log はサブエージェントの会話の記録（ログ）のパス。
	Log string
	// RecentFile は、このサブエージェントが最後に書き換えたファイル。分からなければ空。
	RecentFile string
}

// SubagentProbe は、ペインのエージェントがサブエージェントを動かし、その会話の記録がファイルに残るアダプタが、Adapter に加えて実装する（omp。Issue #220）。
// panes_status が、omp のペインのサブエージェントの一覧を返すのに使う。Claude Code も同じ形で実装できる。
type SubagentProbe interface {
	// Subagents は pid のプロセスのサブエージェントの一覧（開始の古い順）。動いているものと、終わって間もないもの。
	// サブエージェントが無い・記録が読めないときは空。
	Subagents(pid int, now time.Time) []Subagent
}

// AnyRunning は subs に running のサブエージェントが 1 つでもあるか。ペインの状態を working にするかの判定（Issue #222）。
func AnyRunning(subs []Subagent) bool {
	for _, s := range subs {
		if s.State == SubagentRunning {
			return true
		}
	}
	return false
}
