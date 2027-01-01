package autoclose

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ousiassllc/swarm-console/internal/queue"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue/archive"
)

// errNoteNotArchived はメモがあるのに、その控えが取れたと確かめられなかったこと（Issue #180 仕様 3）。
var errNoteNotArchived = errors.New("queue: メモの控えを確かめられませんでした")

// closeOne は t のペインを予約し、最新の状態で条件を確かめ直してから、控えを取って閉じる。
// 順番は 最終報告の控え → メモの控え → 両方そろったのを確かめる → pane_close。どれかが失敗したら閉じず、closed: false と理由を通知する。
func (c *Closer) closeOne(ctx context.Context, t queue.Target, pr *progress) {
	release, ok := c.s.BeginClose(t)
	if !ok { // 新しい依頼が受理された・別の予約が入った
		return
	}
	defer release()
	ctx = context.WithoutCancel(ctx) // 閉じ始めたら、終了でも最後までやる

	fresh, err := c.panes.Refresh(ctx)
	if err != nil {
		c.log.Warn("自動クローズの前にペインを取り直せませんでした", "queue_id", t.QueueID, "pane", t.PanePos, "err", err)
		return // 取り直せないだけ。次の観測で確かめ直す
	}
	p, ok := fresh.Find(t.Pane)
	if !ok || p.State != agent.StateIdle {
		pr.idleSince = time.Time{} // 取り直したら idle でなかった。数え直す
		return
	}
	v := c.judge(ctx, fresh, t, p)
	switch {
	case v.wait != "":
		pr.judgeAfter = c.s.Clock().Now().Add(judgeInterval)
		c.log.Info("自動クローズの条件を満たしていません（取り直し）", "queue_id", t.QueueID, "pane", p.LocalPos(), "why", v.wait)
		return
	case v.keep != "":
		c.settle(t, p, pr, v, archive.Result{}, false, false)
		return
	}

	note, _ := c.notes.Get(p.ID)
	res, err := c.archiver.Archive(ctx, archive.Request{PaneID: p.ID, Pos: t.PanePos, QueueID: t.QueueID, At: c.s.Clock().Now(), Note: note})
	if err == nil && note != nil && res.Note == "" {
		err = &archive.Error{Stage: archive.StageNote, Err: errNoteNotArchived}
		c.discard(t, res)
	}
	if err != nil {
		v.keep = queue.CloseArchiveReport
		if ae := (*archive.Error)(nil); errors.As(err, &ae) && ae.Stage == archive.StageNote {
			v.keep = queue.CloseArchiveNote
		}
		c.fail(ctx, t, v.keep, err)
		c.settle(t, p, pr, v, archive.Result{}, false, false)
		return
	}
	// 控えを置いたので、pane_close は最終報告をその控えの場所へ移して置き換える（archive/ に同じ最終報告が 2 つできない。Issue #182）。
	cres, err := c.close(ctx, pane.Ref{ID: p.ID, Pos: p.ReportPos(), Local: p.LocalPos(), ReportArchive: res.Report})
	if err != nil {
		c.discard(t, res)
		if queue.WorkingLate(err) { // 取り直したあとに動き出した。失敗ではない（作業中になったので、対象からも外れる）
			pr.idleSince = time.Time{}
			c.log.Info("自動クローズの直前にペインが動き出したため、閉じませんでした", "queue_id", t.QueueID, "pane", p.LocalPos())
			return
		}
		v.keep = queue.CloseFailed
		c.fail(ctx, t, v.keep, err)
		c.settle(t, p, pr, v, archive.Result{}, false, false)
		return
	}
	if note != nil && !cres.NoteArchived {
		// 閉じたあと。控え（.note.json）は取れているので閉じた扱いのまま、履歴へ移せなかったことだけを残す。
		c.log.Warn("自動クローズで閉じたペインのメモを履歴へ移せませんでした（控えは archive/ にあります）", "queue_id", t.QueueID, "pane", p.LocalPos(), "note_archive", res.Note)
	}
	v.keep = queue.CloseDone
	c.settle(t, p, pr, v, res, true, cres.NoteArchived)
}

// discard は閉じなかったときに、作った控えを消す（元の最終報告とメモは残っているので、控えを溜めない）。
func (c *Closer) discard(t queue.Target, res archive.Result) {
	if err := c.archiver.Discard(res); err != nil {
		c.log.Warn("閉じなかったペインの控えを消せませんでした", "queue_id", t.QueueID, "err", err)
	}
}

// settle は閉じるかどうかを決めた t を自動クローズの対象から外し、pane.idle_report を 1 回だけ出す。
// 決める前に対象から外れていた（置いていた通知は FlushHeldReports が出す）ときは出さない。
func (c *Closer) settle(t queue.Target, p *pane.PaneState, pr *progress, v verdict, res archive.Result, closed, noteArchived bool) {
	delete(c.progress, t.Pane)
	afterTimeout, ok := c.s.Settle(t)
	if !ok {
		return
	}
	r := queue.Report{
		Event: queue.Event{
			QueueID: t.QueueID, NotifyID: t.NotifyID, Session: t.Session, Pane: p.ReportPos(), PaneLocal: p.LocalPos(), PaneID: p.ID,
			Repo: t.Repo, Skill: t.Skill, Issues: slices.Clone(t.Issues), PR: t.PR, Title: t.Title, At: c.s.Clock().Now(),
		},
		AcceptedAt: t.AcceptedAt, IdleSince: pr.idleSince, Closed: closed, CloseReason: v.keep,
		Summary: v.summary, ReportPath: v.reportPath, Note: p.Note, ReportArchive: res.Report, NoteArchive: res.Note, NoteArchived: noteArchived, AfterTimeout: afterTimeout,
	}
	c.s.Events().IdleReport(r)
}

// fail は控え・close の失敗を残す。ログ（理由・コード）と、ペインのメモのログ（固定の文。パスや本文は書かない）。
func (c *Closer) fail(ctx context.Context, t queue.Target, reason string, err error) {
	c.log.Warn("自動クローズできませんでした", "queue_id", t.QueueID, "pane", t.PanePos, "reason", reason,
		"code", string(apperr.As(err).Code), "err", err)
	text := "自動クローズしませんでした（" + reason + "）。pane_close で手で閉じてください"
	if _, lerr := c.notes.Log(ctx, t.Pane, text); lerr != nil {
		c.log.Warn("自動クローズの理由をペインのメモに残せませんでした", "queue_id", t.QueueID, "err", lerr)
	}
}
