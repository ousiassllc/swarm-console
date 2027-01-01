package autoclose

import (
	"context"

	"github.com/ousiassllc/swarm-console/internal/queue"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
)

// まだ閉じられないが、待てば満たすかもしれない理由（ログの why。閉じるかどうかは決めない）。
const (
	whyNotIdle      = "not_idle"           // 質問中（asking）・止まっている（stalled）・unknown など、idle でない
	whyUnverified   = "unverified_pane"    // 別のペインかもしれない（tmux サーバー・エージェントの pid が受理後と違う・分からない）
	whyReportStale  = "report_not_updated" // 受理のあとに最終報告が書かれていない（無い・リンク・通常ファイルでない）
	whyReportUnread = "report_unreadable"  // 最終報告を読めない
	whyJobs         = "background_jobs"    // 画面にバックグラウンドのジョブの行がある
	whyScreen       = "screen_unreadable"  // 画面を読めない
)

// verdict は 1 回の判定の結果。wait が空でなければ、まだ決めない（確かめ直す）。keep が空でなければ、閉じないと決めた（Close… の語）。
// どちらも空なら閉じてよい。
type verdict struct {
	wait       string
	keep       string
	summary    reportsummary.Summary
	reportPath string
}

// judge は snap のペイン p で、閉じる条件（idle の 2 回目を除く）を確かめる。読めないものは満たしていないとする。
func (c *Closer) judge(ctx context.Context, snap *pane.Snapshot, t queue.Target, p *pane.PaneState) verdict {
	if p.State != agent.StateIdle {
		return verdict{wait: whyNotIdle}
	}
	// 受理したときのペインのままか。
	if snap.ServerStart == "" || snap.ServerStart != t.ServerStart || p.AgentPID == 0 || p.AgentPID != t.AgentPID {
		return verdict{wait: whyUnverified}
	}
	// 受理のあとに最終報告が書かれている。リンクは辿らない（P-30）。
	v := verdict{reportPath: pane.ReportPath(c.dir, t.PanePos)}
	data, mtime, ok, err := c.readReport(v.reportPath, reportsummary.WindowBytes)
	switch {
	case err != nil:
		v.wait = whyReportUnread
		return v
	case !ok || !mtime.After(t.AcceptedAt):
		v.wait = whyReportStale
		return v
	}
	// 状態行で決める（「結果」などの自由文は読まない）。完了以外は、閉じないと決める。
	v.summary = reportsummary.FromBytes(data)
	if v.keep = statusKeep(v.summary); v.keep != "" {
		return v
	}
	jp, okJob := c.adapters[p.Agent].(agent.JobProbe)
	if !okJob {
		v.keep = queue.CloseUnobservable
		return v
	}
	// バックグラウンドのジョブの行が無い（完了と書く前に終わらせる決まり。画面の判定は保険）。
	tail, err := c.panes.Tail(ctx, pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}, jobScreenLines, true)
	if err != nil {
		v.wait = whyScreen
		return v
	}
	if jp.BackgroundJobs(agent.NewScreen(pane.SplitLines(tail.Text))) {
		v.wait = whyJobs
	}
	return v
}

// statusKeep は要点の状態行が「完了」でなければ、閉じない理由（Close… の語）を返す。完了なら ""。
func statusKeep(s reportsummary.Summary) string {
	switch {
	case !s.OK || s.Status == "":
		return queue.CloseStatusMissing
	case s.Status == reportsummary.StatusDone:
		return ""
	case s.Status == reportsummary.StatusPending:
		return queue.CloseStatusPending
	case s.Status == reportsummary.StatusFailed:
		return queue.CloseStatusFailed
	}
	return queue.CloseStatusUnknown
}
