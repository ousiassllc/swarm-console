package queue

import (
	"context"
	"errors"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// 自動クローズに失敗した理由（ログの reason。ペインのメモのログにも出す固定の語）。
const (
	reasonArchiveReport = "archive_report_failed"
	reasonArchiveNote   = "archive_note_failed"
	reasonCloseFailed   = "close_failed"
	reasonRefresh       = "refresh_failed"
)

// closeOne は t のペインを予約し、最新の状態で条件を確かめ直してから、控えを取って閉じる。
// 控え（最終報告・メモ）が両方取れたときだけ閉じる。失敗したら閉じず、理由を残して、間を空けて試し直す。
func (c *Closer) closeOne(ctx context.Context, t Target, pr *progress) {
	release, ok := c.s.BeginClose(t)
	if !ok { // 新しい依頼が受理された・別の予約が入った
		return
	}
	defer release()
	ctx = context.WithoutCancel(ctx) // 閉じ始めたら、終了でも最後までやる

	fresh, err := c.panes.Refresh(ctx)
	if err != nil {
		c.fail(ctx, t, pr, reasonRefresh, err)
		return
	}
	p, ok := fresh.Find(t.Pane)
	if !ok || p.State != agent.StateIdle {
		pr.idleSince = time.Time{} // 取り直したら idle でなかった。数え直す
		return
	}
	if why := c.judge(ctx, fresh, t, p); why != "" {
		c.log.Debug("自動クローズの条件を満たしていません（取り直し）", "queue_id", t.QueueID, "pane", p.LocalPos(), "why", why)
		return
	}

	var note *notes.Note
	if n, ok := c.notes.Get(p.ID); ok {
		note = n
	}
	at := c.s.clk.Now()
	res, err := c.archiver.Archive(ctx, ArchiveRequest{PaneID: p.ID, Pos: t.PanePos, QueueID: t.QueueID, At: at, Note: note})
	if err != nil {
		reason := reasonArchiveReport
		if ae := (*ArchiveError)(nil); errors.As(err, &ae) && ae.Stage == StageNote {
			reason = reasonArchiveNote
		}
		c.fail(ctx, t, pr, reason, err)
		return
	}
	if err := c.close(ctx, pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos()}); err != nil {
		if derr := c.archiver.Discard(res); derr != nil {
			c.log.Warn("閉じられなかったペインの控えを消せませんでした", "queue_id", t.QueueID, "err", derr)
		}
		if workingLate(err) { // 取り直したあとに動き出した。失敗ではなく、数え直す
			pr.idleSince = time.Time{}
			c.log.Info("自動クローズの直前にペインが動き出したため、閉じませんでした", "queue_id", t.QueueID, "pane", p.LocalPos())
			return
		}
		c.fail(ctx, t, pr, reasonCloseFailed, err)
		return
	}
	c.s.Closed(t)
	delete(c.progress, t.Pane)
	c.s.events.Closed(Event{
		QueueID: t.QueueID, Session: t.Session, Pane: p.ReportPos(), PaneLocal: p.LocalPos(), PaneID: p.ID,
		Repo: t.Repo, Skill: t.Skill, Issues: append([]int(nil), t.Issues...), PR: t.PR, Title: t.Title,
		ReportArchive: res.Report, NoteArchive: res.Note, At: at,
	})
}

// fail は閉じられなかったことを残す。ログ（コードと次の試行まで）と、ペインのメモのログ（理由が前回と違うときだけ。固定の文）。
// 間は 1 分から倍にして 30 分まで、CloseMaxFailures 回続いたらあきらめる（無限に試さない）。
func (c *Closer) fail(ctx context.Context, t Target, pr *progress, reason string, err error) {
	pr.failures++
	delay := min(CloseRetryBase<<(pr.failures-1), CloseRetryMax)
	pr.retryAt = c.s.clk.Now().Add(delay)
	c.log.Warn("自動クローズできませんでした", "queue_id", t.QueueID, "pane", t.PanePos, "reason", reason,
		"code", string(apperr.As(err).Code), "err", err, "failures", pr.failures, "retry_in", delay.String())
	text := "自動クローズを見送りました（" + reason + "）。" + delay.String() + " あとにやり直します"
	if pr.failures >= CloseMaxFailures {
		pr.gaveUp = true
		text = "自動クローズをあきらめました（" + reason + "）。pane_close で手で閉じてください"
		c.log.Warn("自動クローズをあきらめました", "queue_id", t.QueueID, "pane", t.PanePos, "reason", reason)
	}
	if pr.lastReason == reason && !pr.gaveUp {
		return
	}
	pr.lastReason = reason
	if _, lerr := c.notes.Log(ctx, t.Pane, text); lerr != nil {
		c.log.Warn("自動クローズの理由をペインのメモに残せませんでした", "queue_id", t.QueueID, "err", lerr)
	}
}
