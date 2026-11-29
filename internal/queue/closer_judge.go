package queue

import (
	"context"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// 自動クローズしなかった理由（ログの reason）。完了の 4 条件のどれが満たされなかったか（P-129 の表）。
const (
	whyNotIdle       = "not_idle"              // (4) 質問中（asking）・止まっている（stalled）・unknown など、idle でない
	whyUnverified    = "unverified_pane"       // 別のペインかもしれない（tmux サーバー・エージェントの pid が受理後と違う・分からない）
	whyReportStale   = "report_not_updated"    // (2) 受理のあとに最終報告が更新されていない（無い・リンク・通常ファイルでない）
	whyUnobservable  = "unobservable"          // (3) エージェントのログ・記録・画面を読む手段が無い
	whyLogUnreadable = "log_unobservable"      // (3) ログに作業の行が読めない
	whyLogActive     = "log_active"            // (3) ログが 5 分以内に動いた
	whyTurnRunning   = "turn_running"          // (3) 会話の記録の最後が番の途中（ツールの実行中を含む）
	whyTurnUnread    = "transcript_unreadable" // (3) 会話の記録が読めない
	whyJobs          = "background_jobs"       // (3) バックグラウンドのジョブが動いている
	whyScreen        = "screen_unreadable"     // (3) 画面を読めない
	whyErrored       = "errored"               // (4) 会話の記録の最後が中断・失敗（正常な最終の応答でない）
)

// judge は idle の経過（5 分）以外の条件を、snap のペイン p で確かめる。満たしていれば ""、そうでなければ満たしていない理由。
// 読めないものは満たしていないとする。
func (c *Closer) judge(ctx context.Context, snap *pane.Snapshot, t Target, p *pane.PaneState) string {
	// (4) 質問中・止まっている・unknown などは閉じない。
	if p.State != agent.StateIdle {
		return whyNotIdle
	}
	// 受理したときのペインのままか。
	if snap.ServerStart == "" || snap.ServerStart != t.ServerStart || p.AgentPID == 0 || p.AgentPID != t.AgentPID {
		return whyUnverified
	}
	// (2) 受理のあとに最終報告が更新されている。Lstat はリンクを辿らない（P-30）。
	fi, err := c.lstat(pane.ReportPath(c.dir, t.PanePos))
	if err != nil || !fi.Mode().IsRegular() || !fi.ModTime().After(t.AcceptedAt) {
		return whyReportStale
	}
	ad := c.adapters[p.Agent]
	wp, okLog := ad.(agent.WorkProbe)
	op, okTurn := ad.(agent.OutcomeProbe)
	jp, okJob := ad.(agent.JobProbe)
	if !okLog || !okTurn || !okJob {
		return whyUnobservable
	}
	// (3) ログが IdleWindow 以上止まっている。
	last, ok := wp.LastWork(p.AgentPID, t.AcceptedAt)
	if !ok {
		return whyLogUnreadable
	}
	if snap.At.Sub(last) < IdleWindow {
		return whyLogActive
	}
	// (3)(4) 会話の記録の最後が、正常な最終の応答。番の途中（ツールの実行中を含む）・エラー・中断は閉じない。
	_, out, ok := op.Outcome(p.AgentPID, t.AcceptedAt)
	switch {
	case !ok:
		return whyTurnUnread
	case out == agent.OutcomeRunning:
		return whyTurnRunning
	case out != agent.OutcomeDone:
		return whyErrored
	}
	// (3) バックグラウンドのジョブが無い。
	tail, err := c.panes.Tail(ctx, pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}, jobScreenLines, true)
	if err != nil {
		return whyScreen
	}
	if jp.BackgroundJobs(agent.NewScreen(pane.SplitLines(tail.Text))) {
		return whyJobs
	}
	return ""
}
