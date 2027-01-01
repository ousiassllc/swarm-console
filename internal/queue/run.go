package queue

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/clock"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tasknote"
)

// SendFunc は予約済みの 1 件を実際に送る処理（tmux の操作）。ロックの外で呼ばれる。
// accepted は omp が指示を受け取ったか（Ops.Dispatch の accepted）。送れなかったときは err を返す。受理されたか決められなければ ErrUnconfirmed。
// c.Confirm なら貼らずに、前に送った指示が受理されたかだけを確かめる。
type SendFunc func(ctx context.Context, c Claim) (accepted bool, err error)

// CloseFunc はペインを閉じる処理（pane_close と同じ経路。ClosePane）。閉じられなかったときは err を返す。
// 閉じられたときは pane_close の結果（note_archived など）も返す。
type CloseFunc func(ctx context.Context, ref pane.Ref) (pane.CloseResult, error)

// failed の理由（Event.Reason・Entry.Reason）。send のエラーのときは、そのエラーコード（tmux_error など）。
const (
	// ReasonNotAccepted は accepted: false で、再送でも受理されなかった（または再送できなかった）。
	ReasonNotAccepted = "not_accepted"
	// ReasonCloseFailed は accepted: false のあと、再送の前にペインを閉じられなかった。
	ReasonCloseFailed = "close_failed"
	// ReasonInterrupted は再起動のとき、送っている最中だった（送ったかどうか確かめられず、作業中でもなかった）。
	ReasonInterrupted = "interrupted"
)

// MaxResends は accepted: false のとき、ペインを閉じて自動で再送する回数の上限（1 回だけ。Issue #177 決定事項 8）。
const MaxResends = 1

// errCloseUnconfirmed は pane_close が片付いた画面を確かめられなかった（ok: false）こと。
var errCloseUnconfirmed = errors.New("queue: ペインを片付けたことを確かめられませんでした")

// ClosePane は pane_close と同じ経路（pane.Ops.Close。終了コマンド・cd ~・clear。git は使わない。worktree とブランチは残る）でペインを閉じる CloseFunc。
// 片付いた画面を確かめられなかった（ok: false）ときもエラーにする。順番待ちの再送と、完了したペインの自動クローズ（Issue #177・#180）が使う。
func ClosePane(o pane.Ops) CloseFunc {
	return func(ctx context.Context, ref pane.Ref) (pane.CloseResult, error) {
		res, err := o.Close(ctx, ref)
		if err != nil {
			return res, err
		}
		if !res.OK {
			return res, errCloseUnconfirmed
		}
		return res, nil
	}
}

// Run は c を send で送り、結果をロックの中で反映する。送る前に「送り始めた」ことを保存する（再起動のとき、送ったか分からない依頼を二重に送らないため）。受理された → 一覧から外し、重複判定用の記録（作業中）を持つ。
// 受理されなかった（accepted: false）→ ペインを closePane で閉じて 1 回だけ再送する（回数は保存し、再起動でも戻らない）。
// 再送も受理されない・閉じられない・送れない → failed（予約を解除し、次の待ちを流せるようにする）。
// 受理されたか決められない（ErrUnconfirmed）→ starting のまま持ち、画面が読めたら確かめ直す（failed ではないので accepted は true）。
// 返す err は send のエラーそのもの（受理されなかっただけなら nil、accepted は false）。closePane が nil なら再送しない。
func (s *Scheduler) Run(ctx context.Context, c Claim, send SendFunc, closePane CloseFunc) (accepted bool, err error) {
	if c.Confirm {
		return s.confirm(ctx, c, send, closePane)
	}
	s.FlushHeldReports() // このペインの前の作業の置いた通知は、指示文を送る前に出す（Issue #261）
	if err := s.markSending(c); err != nil {
		s.requeue(c)
		return false, err
	}
	accepted, err = send(ctx, c)
	if errors.Is(err, ErrUnconfirmed) {
		s.holdUnconfirmed(c)
		return true, nil
	}
	if err == nil && accepted {
		s.markAccepted(c)
		return true, nil
	}
	if err != nil {
		s.Fail(c, string(apperr.As(err).Code))
		return false, err
	}
	return s.resend(ctx, c, send, closePane)
}

// resend は受理されなかった c のペインを閉じ、1 回だけ送り直す。
func (s *Scheduler) resend(ctx context.Context, c Claim, send SendFunc, closePane CloseFunc) (bool, error) {
	if closePane == nil {
		s.Fail(c, ReasonNotAccepted)
		return false, nil
	}
	ok, err := s.noteResend(c)
	if err != nil {
		s.Fail(c, string(apperr.As(err).Code))
		return false, err
	}
	if !ok {
		s.Fail(c, ReasonNotAccepted)
		return false, nil
	}
	if _, err := closePane(ctx, c.Ref); err != nil {
		if WorkingLate(err) { // 受理が画面に出るのが遅れていただけ。作業中のペインへ重ねて送らない
			s.log.Warn("受理されなかった依頼のペインが作業中でした。再送せず受理として扱います", "queue_id", c.Entry.ID, "pane", c.Ref.Pos)
			s.markAccepted(c)
			return true, nil
		}
		s.log.Warn("受理されなかった依頼のペインを閉じられませんでした", "queue_id", c.Entry.ID, "pane", c.Ref.Pos, "code", string(apperr.As(err).Code))
		s.Fail(c, ReasonCloseFailed)
		return false, nil
	}
	c.PaneState = agent.StateShell // 閉じたあとの shell から起動して送る（model・thinking もここで効く）
	c.Entry.Resends = MaxResends   // 送る側に、もう送り直さない回だと伝える
	accepted, err := send(ctx, c)
	switch {
	case errors.Is(err, ErrUnconfirmed):
		s.holdUnconfirmed(c)
		return true, nil
	case err != nil:
		s.Fail(c, string(apperr.As(err).Code))
		return false, err
	case !accepted:
		s.Fail(c, ReasonNotAccepted)
		return false, nil
	}
	s.markAccepted(c)
	return true, nil
}

// WorkingLate は pane_close が invalid_state で、ペインが作業中（working・asking・stalled）だったことか。
func WorkingLate(err error) bool {
	ae := apperr.As(err)
	if ae.Code != apperr.InvalidState {
		return false
	}
	st, _ := ae.Details["state"].(string)
	switch agent.State(st) {
	case agent.StateWorking, agent.StateAsking, agent.StateStalled:
		return true
	}
	return false
}

// markSending は c を送り始めることを保存する。保存できなければ送らない（再起動で二重に送るのを避ける）。
func (s *Scheduler) markSending(c Claim) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, _ := s.entryLocked(c.Entry.ID)
	if e == nil {
		return apperr.New(apperr.NotFound, "field", "queue_id")
	}
	now := s.clk.Now()
	prev := e.SendingAt
	e.SendingAt = &now
	if err := s.saveLocked(); err != nil {
		e.SendingAt = prev
		return err
	}
	return nil
}

// noteResend は再送の回数を 1 つ増やして保存する。すでに MaxResends 回なら false。保存できなければエラー（ペインには触れない）。
func (s *Scheduler) noteResend(c Claim) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, _ := s.entryLocked(c.Entry.ID)
	if e == nil || e.Resends >= MaxResends {
		return false, nil
	}
	e.Resends++
	if err := s.saveLocked(); err != nil {
		e.Resends--
		return false, err
	}
	return true, nil
}

// requeue は送り始められなかった c を waiting に戻して予約を解除する（保存できなかったとき）。
func (s *Scheduler) requeue(c Claim) {
	s.mu.Lock()
	s.undoClaimLocked(&c)
	s.saveBestEffortLocked()
	s.mu.Unlock()
}

// markAccepted は c を一覧から外し、作業中として重複判定用に残す（accepted 後）。
func (s *Scheduler) markAccepted(c Claim) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acceptClaimLocked(c)
}

func (s *Scheduler) acceptClaimLocked(c Claim) {
	if c.PaneState == agent.StateShell && c.Entry.NoteGiven { // 起動した。queue_get の note も、ペインのメモと同じく起動の引数が勝つ
		c.Entry.Note = tasknote.WithStart(c.Entry.Note, agent.StartOptions{Model: c.Entry.Model, Thinking: c.Entry.Thinking})
	}
	at := c.sentAt
	if at.IsZero() {
		at = s.clk.Now()
	}
	s.acceptLocked(&c.Entry, c.Ref.ID, c.Ref.Pos, at)
}

// acceptLocked は e を一覧から外し、受理済みの記録（作業中）に移す。e は entries の要素でもよい（先に必要な項目を写す）。at は受理した時刻。
func (s *Scheduler) acceptLocked(e *Entry, paneID, panePos string, at time.Time) {
	a := active{
		Key: e.Key(), QueueID: e.ID, Session: e.Session, Pane: paneID, PanePos: panePos, AcceptedAt: at,
		Repo: e.Repo, Skill: e.Skill, Issues: slices.Clone(e.Issues), PR: e.PR, Title: e.Title, NoAutoClose: e.NoAutoClose, NotifyID: e.NotifyID,
		Cwd: e.Cwd, PluginDir: e.PluginDir,
	}
	if e.NoteGiven {
		a.Noted = &noted{QueuedAt: e.QueuedAt, PRs: slices.Clone(e.PRs), Head: e.Head, Note: cloneNote(e.Note)}
	}
	if _, i := s.entryLocked(e.ID); i >= 0 {
		s.removeLocked(i)
	}
	delete(s.reserved, paneID)
	s.dropClosableLocked(paneID) // 同じペインに新しい依頼が受理された。前の依頼の自動クローズの対象は外す
	s.active = append(s.active, a)
	s.saveBestEffortLocked()
}

// AcceptDispatch は通常の dispatch（ペイン指定。人が手で流す作業）が受理されたことを記録する。手で流した作業は自動クローズの対象にしない（Issue #180 追加の決定 A。対象は dispatch_task の受理だけ）。そのペインの前の依頼の自動クローズの対象は外す（同じペインで新しい作業が始まった）。
func (s *Scheduler) AcceptDispatch(ref pane.Ref) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dropClosableLocked(ref.ID) {
		s.saveBestEffortLocked()
	}
}

// Fail は予約中（starting）の c を failed にしてペインの予約を解除する。failed は 7 日、一覧と重複判定に残る。予約が解けるので、次の待ちを流せるよう Wake も出す。
func (s *Scheduler) Fail(c Claim, reason string) {
	s.mu.Lock()
	ev, ok := s.failLocked(c.Entry.ID, c.Ref, reason)
	s.mu.Unlock()
	if ok {
		s.events.Failed(ev)
	}
	s.Kick()
}

// failLocked は id を failed にして予約を解く。entry が無ければ ok は false。
func (s *Scheduler) failLocked(id string, ref pane.Ref, reason string) (Event, bool) {
	delete(s.reserved, ref.ID)
	e, _ := s.entryLocked(id)
	if e == nil {
		return Event{}, false
	}
	now := s.clk.Now()
	e.State, e.FailedAt, e.Reason = StateFailed, &now, reason
	s.saveBestEffortLocked()
	ev := eventOf(e, ref, now)
	ev.Reason = reason
	return ev, true
}

// Wake は、待ちを流せるかもしれない変化（待ちが入った・取り消された・ペインの予約が解けたなど）を知らせる。
// 変化がまとまっても 1 回だけ届く。順番待ちの自動消化（autorun.Runner）が、スナップショットの観測と一緒に待つ。
func (s *Scheduler) Wake() <-chan struct{} { return s.wake }

// Kick は Wake の合図を出す（順番待ちの自動消化も、送り終えたあとに使う）。
func (s *Scheduler) Kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Clock は Options.Clock（順番待ちの自動消化・自動クローズの待ちに使う）。
func (s *Scheduler) Clock() clock.Clock { return s.clk }

// Events は Options.Events（自動クローズが pane.idle_report を出す）。
func (s *Scheduler) Events() EventSink { return s.events }
