package queuetest

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

func detail(t *testing.T, err error, key string) any {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("apperr ではありません: %v", err)
	}
	return ae.Details[key]
}

func sendOK(context.Context, queue.Claim) (bool, error) { return true, nil }

// 重複は repo+skill+（pr か、順序を無視した issues）。comment・title・base が違っても同じ依頼で、既存の queue_id を返す。
func TestDuplicateKeyIgnoresOrderAndComment(t *testing.T) {
	r := newRig(t, nil)
	a := entry("issue-sweep", 172, 173)
	a.Comment = "最初"
	first := mustSubmit(t, r, a, true)
	b := entry("issue-sweep", 173, 172)
	b.Comment, b.Title, b.Base = "別の comment", "別 title", "develop"
	_, err := r.Submit(context.Background(), b, true)
	if codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != first.Entry.ID {
		t.Fatalf("err = %v", err)
	}
	// repo・skill・issues のどれかが違えば別の依頼。repo の大文字小文字は区別しない。
	for _, e := range []queue.Entry{entry("bug-fix-wt", 172, 173), entry("issue-sweep", 172), entry("issue-sweep", 172, 173, 174)} {
		if _, err := r.Submit(context.Background(), e, true); err != nil {
			t.Errorf("別の依頼が重複になりました: %v", err)
		}
	}
	up := entry("issue-sweep", 172, 173)
	up.Repo = strings.ToUpper(up.Repo)
	if _, err := r.Submit(context.Background(), up, true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("repo の大文字小文字違い: %v", err)
	}
	if got := len(r.List(all)); got != 4 {
		t.Errorf("一覧 = %d 件", got)
	}
}

func TestDuplicateMergeKeyIsPR(t *testing.T) {
	r := newRig(t, nil)
	m := entry("merge-closeout")
	m.PR, m.Head = 175, strings.Repeat("a", 40)
	first := mustSubmit(t, r, m, true)
	same := m
	same.Head = strings.Repeat("b", 40) // head が違っても同じ PR
	if _, err := r.Submit(context.Background(), same, true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("同じ pr: %v", err)
	}
	other := m
	other.PR = 176
	if _, err := r.Submit(context.Background(), other, true); err != nil {
		t.Errorf("別の pr: %v", err)
	}
	_ = first
}

// 作業中（受理のあと）も重複で、既存の queue_id と pane を返す。ペインが idle に戻るか消えたらキーを外す。
func TestDuplicateWhileWorkingThenReleased(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if acc, err := r.Run(context.Background(), *sub.Claim, sendOK, nil); err != nil || !acc {
		t.Fatal(acc, err)
	}
	if l := r.List(all); len(l) != 0 {
		t.Fatalf("受理されたのに一覧に残っています: %+v", l)
	}
	// 受理の時点ではペインが working（スナップショットは受理のあとのもの）。
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateWorking})
	_, err := r.Submit(context.Background(), entry("issue-sweep", 1), true)
	if codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != sub.Entry.ID || detail(t, err, "pane") != "T1" {
		t.Fatalf("err = %v", err)
	}
	// 古いスナップショット（受理より前の時刻）で idle でも、まだ作業中として扱う。
	r.Reg.set(t0, map[string]agent.State{"T1": agent.StateIdle})
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("古いスナップショットでキーが外れました: %v", err)
	}
	// 受理のあとのスナップショットで idle に戻った → キーを外す（同じ依頼を出し直せる）。
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateIdle})
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); err != nil {
		t.Errorf("idle に戻ったのに重複です: %v", err)
	}
}

func TestDuplicateKeyDroppedWhenPaneVanishes(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if _, err := r.Run(context.Background(), *sub.Claim, sendOK, nil); err != nil {
		t.Fatal(err)
	}
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateWorking})
	next := *r.Reg.get()
	next.At = r.Clk.Now().Add(time.Second)
	next.Panes = next.Panes[1:] // T1 が消えた
	r.Reg.snap = &next
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); err != nil {
		t.Errorf("ペインが消えたのに重複です: %v", err)
	}
}

// Run: 受理 → 一覧から外す。受理されない・送れない → failed にして予約を解除する（エラーはそのまま返す）。
func TestRunOutcomes(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	notAccepted := mustSubmit(t, r, entry("issue-sweep", 1), true)
	acc, err := r.Run(context.Background(), *notAccepted.Claim, func(context.Context, queue.Claim) (bool, error) { return false, nil }, nil)
	if acc || err != nil {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	boom := apperr.New(apperr.TmuxError)
	broken := mustSubmit(t, r, entry("issue-sweep", 2), true)
	acc, err = r.Run(context.Background(), *broken.Claim, func(context.Context, queue.Claim) (bool, error) { return false, boom }, nil)
	if acc || !errors.Is(err, boom) {
		t.Fatalf("accepted=%v err=%v", acc, err)
	}
	l := r.List(all)
	if len(l) != 2 || l[0].State != queue.StateFailed || l[0].Reason != queue.ReasonNotAccepted || l[1].State != queue.StateFailed || l[1].Reason != string(apperr.TmuxError) {
		t.Fatalf("一覧 = %+v", l)
	}
	if l[0].Position != 0 || l[0].FailedAt == nil {
		t.Errorf("failed の順番・時刻 = %d %v", l[0].Position, l[0].FailedAt)
	}
	if _, failed := r.Sink.counts(); failed != 2 {
		t.Errorf("queue.failed = %d", failed)
	}
	// 予約は解除されている（同じペインに次の依頼が流れる）。
	if sub := mustSubmit(t, r, entry("issue-sweep", 3), true); sub.Claim == nil || sub.Claim.Ref.Pos != "T1" {
		t.Errorf("failed のあとの空き = %+v", sub.Claim)
	}
	// failed も重複（既存の queue_id を返す）。
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != notAccepted.Entry.ID {
		t.Errorf("failed の重複: %v", err)
	}
}

// failed は 7 日、一覧と重複チェックに残り、過ぎたら消える（時計を進める）。
func TestFailedRetentionSevenDays(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
	if _, err := r.Run(context.Background(), *sub.Claim, func(context.Context, queue.Claim) (bool, error) { return false, nil }, nil); err != nil {
		t.Fatal(err)
	}
	r.Clk.Advance(queue.FailedRetention - time.Second)
	if l := r.List(all); len(l) != 1 {
		t.Fatalf("7 日の手前で消えました: %+v", l)
	}
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("7 日以内の failed が重複になりません: %v", err)
	}
	r.Clk.Advance(time.Second)
	before, err := os.ReadFile(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	if l := r.List(all); len(l) != 0 {
		t.Fatalf("7 日を過ぎても残っています: %+v", l)
	}
	// 一覧は読むだけ（/report からも呼ばれる）なので、queue.json は書き換えない。
	if after, err := os.ReadFile(r.Path); err != nil || string(after) != string(before) {
		t.Errorf("List が queue.json を書き換えました（%v）", err)
	}
	if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); err != nil {
		t.Errorf("期限切れの failed が重複になりました: %v", err)
	}
	// 消えたことはファイルにも反映される（再読込しても出てこない）。
	r.reopen(t)
	if l := r.List(all); len(l) != 1 || l[0].State == queue.StateFailed {
		t.Errorf("再読込後の一覧 = %+v", l)
	}
}

func TestCancelEachState(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateIdle})
	ctx := context.Background()
	starting := mustSubmit(t, r, entry("issue-sweep", 1), true)
	working := mustSubmit(t, r, entry("issue-sweep", 2), true)
	failed := mustSubmit(t, r, entry("issue-sweep", 3), true)
	waiting := mustSubmit(t, r, entry("issue-sweep", 4), true)
	if waiting.Claim != nil {
		t.Fatal("4 件目は空き無しで待つはず")
	}
	if _, err := r.Run(ctx, *working.Claim, sendOK, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(ctx, *failed.Claim, func(context.Context, queue.Claim) (bool, error) { return false, nil }, nil); err != nil {
		t.Fatal(err)
	}

	res, err := r.Cancel(ctx, waiting.Entry.ID, all)
	if err != nil || !res.Canceled {
		t.Fatalf("waiting = %+v %v", res, err)
	}
	for _, c := range []struct {
		id, state, pane string
	}{
		{starting.Entry.ID, "starting", "T1"}, {working.Entry.ID, "working", "T2"},
	} {
		res, err := r.Cancel(ctx, c.id, all)
		if err != nil || res.Canceled || res.State != c.state || res.Pane != c.pane {
			t.Errorf("%s の取り消し = %+v %v", c.state, res, err)
		}
	}
	if l := r.List(all); len(l) != 2 { // starting と failed だけが残る
		t.Errorf("取り消しのあとの一覧 = %+v", l)
	}
	// failed も消せる。消したキーはすぐ重複判定から外れる。
	if _, err := r.Submit(ctx, entry("issue-sweep", 3), true); codeOf(err) != apperr.DuplicateRequest {
		t.Fatalf("消す前の failed は重複のはず: %v", err)
	}
	if res, err := r.Cancel(ctx, failed.Entry.ID, all); err != nil || !res.Canceled {
		t.Fatalf("failed の取り消し = %+v %v", res, err)
	}
	if l := r.List(all); len(l) != 1 || l[0].ID != starting.Entry.ID {
		t.Errorf("failed を消したあとの一覧 = %+v", l)
	}
	if _, err := r.Cancel(ctx, failed.Entry.ID, all); codeOf(err) != apperr.NotFound {
		t.Errorf("消した failed: %v", err)
	}
	if _, err := r.Submit(ctx, entry("issue-sweep", 3), true); err != nil {
		t.Errorf("failed を消したのに出し直せない: %v", err)
	}
	if _, err := r.Cancel(ctx, "q_"+strings.Repeat("0", 32), all); codeOf(err) != apperr.NotFound {
		t.Errorf("存在しない queue_id: %v", err)
	}
	if _, err := r.Cancel(ctx, waiting.Entry.ID, all); codeOf(err) != apperr.NotFound {
		t.Errorf("取り消し済み: %v", err)
	}
	// 取り消したあとは同じ依頼を出し直せる。session が見えない相手には not_found。
	if _, err := r.Submit(ctx, entry("issue-sweep", 4), true); err != nil {
		t.Errorf("出し直し: %v", err)
	}
	if l := r.List(all); len(l) != 3 { // starting・出し直した 3 と 4
		t.Errorf("出し直しのあとの一覧 = %+v", l)
	}
	hidden := func(string) bool { return false }
	if _, err := r.Cancel(ctx, starting.Entry.ID, hidden); codeOf(err) != apperr.NotFound {
		t.Errorf("見えない session: %v", err)
	}
}

// 動いている omp には何も送らない: Cancel は Scheduler の中で tmux に触れない（Panes はスナップショットを読むだけ）。
func TestGuardRejectsReservedAndWorkingPanes(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	ctx := context.Background()
	starting := mustSubmit(t, r, entry("issue-sweep", 1), true)
	ref := pane.Ref{ID: starting.Claim.Ref.ID, Pos: "T1"}
	if _, err := r.Guard(ctx, ref); codeOf(err) != apperr.InvalidState || detail(t, err, "state") != "starting" {
		t.Fatalf("starting のペイン: %v", err)
	}
	// 受理済み（作業中として記録）のペインも断る。
	if _, err := r.Run(ctx, *starting.Claim, sendOK, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Guard(ctx, ref); codeOf(err) != apperr.InvalidState || detail(t, err, "state") != "working" {
		t.Fatalf("作業中のペイン: %v", err)
	}
	// 別のペインは予約でき、予約中は dispatch_task が選ばない。解除すれば選べる。
	t2 := pane.Ref{ID: "%2", Pos: "T2"}
	release, err := r.Guard(ctx, t2)
	if err != nil {
		t.Fatal(err)
	}
	if sub := mustSubmit(t, r, entry("issue-sweep", 2), true); sub.Claim != nil {
		t.Errorf("dispatch が予約中のペインへ dispatch_task が流れました: %s", sub.Claim.Ref.Pos)
	}
	if _, err := r.Guard(ctx, t2); codeOf(err) != apperr.InvalidState {
		t.Errorf("二重の予約: %v", err)
	}
	release()
	release() // 何度呼んでもよい
	claim, err := r.ClaimNext(ctx)
	if err != nil || claim == nil || claim.Ref.Pos != "T2" || claim.Entry.Issues[0] != 2 {
		t.Fatalf("解除のあとの ClaimNext = %+v %v", claim, err)
	}
}
