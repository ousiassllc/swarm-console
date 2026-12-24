package sweeptests_test

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/requestkey"
)

func (r *rig) wantRef(t *testing.T, name string, e queue.Entry, id string, accepted bool) {
	t.Helper()
	ref, err := r.Lookup(id, all)
	if err != nil {
		t.Errorf("%s: Lookup: %v", name, err)
		return
	}
	if ref.QueueID != id || ref.Session != "0" || ref.Repo != e.Repo || ref.Skill != e.Skill || ref.Cwd != e.Cwd || !ref.Accepted.IsZero() != accepted {
		t.Errorf("%s: ref = %+v（entry %s %s %s, accepted=%v）", name, ref, e.Repo, e.Skill, e.Cwd, accepted)
	}
}

// Lookup は waiting・starting・failed・受理済み（作業中）・作業を終えたスイープを引ける。Accepted（受理した時刻）は受理済みだけ。
func TestLookupEachState(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateIdle})
	ctx := context.Background()
	starting := sweepOn("o/starting", "issue-sweep", 1)
	acceptedE := sweepOn("o/accepted", "refine-sweep", 2)
	failedE := sweepOn("o/failed", "issue-sweep", 3)
	waitingE := sweepOn("o/waiting", "issue-sweep", 4)
	subStarting := mustSubmit(t, r, starting, true) // T1
	subAccepted := mustSubmit(t, r, acceptedE, true)
	subFailed := mustSubmit(t, r, failedE, true)
	subWaiting := mustSubmit(t, r, waitingE, true)
	if subStarting.Claim == nil || subAccepted.Claim == nil || subFailed.Claim == nil || subWaiting.Claim != nil {
		t.Fatalf("前提: %+v %+v %+v %+v", subStarting.Claim, subAccepted.Claim, subFailed.Claim, subWaiting.Claim)
	}
	if acc, err := r.Run(ctx, *subAccepted.Claim, sendOK, nil); err != nil || !acc {
		t.Fatal(acc, err)
	}
	if acc, err := r.Run(ctx, *subFailed.Claim, notAccepted, nil); err != nil || acc {
		t.Fatal(acc, err)
	}
	r.wantRef(t, "waiting", waitingE, subWaiting.Entry.ID, false)
	r.wantRef(t, "starting", starting, subStarting.Entry.ID, false)
	r.wantRef(t, "failed", failedE, subFailed.Entry.ID, false)
	r.wantRef(t, "accepted", acceptedE, subAccepted.Entry.ID, true) // 受理済み。一覧には出ない
	if len(r.List(all)) != 3 {
		t.Fatalf("一覧 = %+v", r.List(all))
	}
	// 受理したペインが作業 → idle に戻っても（スイープは終えたあとも）引ける。
	r.become(subAccepted.Claim.Ref.Pos, agent.StateWorking)
	r.wantRef(t, "working", acceptedE, subAccepted.Entry.ID, true)
	r.serverStart("srv-1")
	r.idleAs(subAccepted.Claim.Ref.Pos, 100)
	r.Claimable(r.Reg.get()) // 受理済みの記録を外す（閉じる前の対象へ移る）
	r.wantRef(t, "ended", acceptedE, subAccepted.Entry.ID, true)
	r.reopen(t) // 終えた記録は queue.json に残る
	r.wantRef(t, "ended after reopen", acceptedE, subAccepted.Entry.ID, true)
}

// 見えない session・不明な id は not_found（waiting・starting・failed・受理済み・終えたスイープのどれも）。
func TestLookupNotFound(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateIdle, "T4": agent.StateIdle})
	ctx := context.Background()
	accepted, _ := r.working(t, sweepOn("o/accepted", "issue-sweep", 2))        // T1
	starting := mustSubmit(t, r, sweepOn("o/starting", "issue-sweep", 3), true) // T2
	failed := mustSubmit(t, r, sweepOn("o/failed", "issue-sweep", 4), true)     // T3
	if acc, err := r.Run(ctx, *failed.Claim, notAccepted, nil); err != nil || acc {
		t.Fatal(acc, err)
	}
	r.become("T3", agent.StateWorking)
	ended, pos := r.working(t, sweepOn("o/ended", "issue-sweep", 1))
	if pos != "T4" {
		t.Fatalf("ended のペイン = %s", pos)
	}
	waiting := mustSubmit(t, r, sweepOn("o/waiting", "issue-sweep", 5), true)
	r.serverStart("srv-1")
	r.idleAs("T4", 100) // 終えて idle に戻った（閉じる前）
	r.Claimable(r.Reg.get())
	hidden := func(string) bool { return false }
	for name, id := range map[string]string{"ended": ended.Entry.ID, "accepted": accepted.Entry.ID, "starting": starting.Entry.ID, "failed": failed.Entry.ID, "waiting": waiting.Entry.ID} {
		if _, err := r.Lookup(id, hidden); codeOf(err) != apperr.NotFound {
			t.Errorf("%s（見えない session）: err = %v", name, err)
		}
		if _, err := r.Lookup(id, all); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, id := range []string{"q_00000000000000000000000000000000", "", "x"} {
		if _, err := r.Lookup(id, all); codeOf(err) != apperr.NotFound {
			t.Errorf("不明な id %q: err = %v", id, err)
		}
	}
}

// failed のスイープは FailedRetention（7 日）のあいだだけ引ける。
func TestLookupFailedSweepExpires(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub := mustSubmit(t, r, sweepOn("o/failed", "issue-sweep", 1), true)
	if acc, err := r.Run(context.Background(), *sub.Claim, notAccepted, nil); err != nil || acc {
		t.Fatal(acc, err)
	}
	r.Clk.Advance(queue.FailedRetention - time.Second)
	if _, err := r.Lookup(sub.Entry.ID, all); err != nil {
		t.Fatalf("7 日の手前で引けません: %v", err)
	}
	r.Clk.Advance(time.Second)
	if _, err := r.Lookup(sub.Entry.ID, all); codeOf(err) != apperr.NotFound {
		t.Errorf("7 日を過ぎても引けます: %v", err)
	}
}

// requestkey.Of: repo の大文字小文字・prs と issues の順序は無視。prs の集合が違えば別、issues が同じで skill が違えば別。
func TestKey(t *testing.T) {
	k := func(repo, skill string, issues []int, pr int, prs []int) string {
		return requestkey.Of(repo, skill, issues, pr, prs, "")
	}
	if k("O/R", "pr-batch", nil, 0, []int{3, 1, 2}) != k("o/r", "pr-batch", nil, 0, []int{1, 2, 3}) {
		t.Error("repo の大文字小文字・prs の順序で鍵が変わります")
	}
	if k("o/r", "pr-batch", nil, 0, []int{1, 2}) == k("o/r", "pr-batch", nil, 0, []int{1, 2, 3}) ||
		k("o/r", "pr-batch", nil, 0, []int{1, 2}) == k("o/r", "pr-batch", nil, 0, []int{1, 3}) {
		t.Error("prs の集合が違うのに同じ鍵")
	}
	if k("o/r", "issue-sweep", []int{2, 1}, 0, nil) != k("O/R", "issue-sweep", []int{1, 2}, 0, nil) {
		t.Error("issues の順序・repo の大文字小文字で鍵が変わります")
	}
	if k("o/r", "issue-sweep", []int{1, 2}, 0, nil) == k("o/r", "bug-fix-wt", []int{1, 2}, 0, nil) {
		t.Error("issues が同じで skill が違うのに同じ鍵")
	}
	if k("o/r", "issue-sweep", []int{1, 2}, 0, nil) == k("o/r2", "issue-sweep", []int{1, 2}, 0, nil) {
		t.Error("repo が違うのに同じ鍵")
	}
	if k("o/r", "pr-batch", nil, 0, []int{1}) == k("o/r", "pr-batch", []int{1}, 0, nil) {
		t.Error("prs と issues が同じ鍵")
	}
	if k("o/r", "merge-sweep", nil, 0, []int{1, 2}) != k("O/R", "merge-sweep", nil, 0, []int{2, 1}) || k("o/r", "merge-sweep", nil, 0, []int{1, 2}) == k("o/r", "pr-batch", nil, 0, []int{1, 2}) ||
		k("o/r", "merge-sweep", nil, 0, []int{1, 2}) == k("o/r", "merge-sweep", nil, 0, []int{1, 2, 3}) {
		t.Error("merge-sweep の鍵は repo＋skill＋prs（順序なし）で、pr-batch と別")
	}
	e := queue.Entry{Repo: "O/R", Skill: "pr-batch", PRs: []int{2, 1}}
	if e.Key() != k("o/r", "pr-batch", nil, 0, []int{1, 2}) {
		t.Error("Entry.Key が Key と違います")
	}
}

func prBatch(prs ...int) queue.Entry {
	e := entry("pr-batch")
	e.Profile, e.PRs = "merge", prs
	return e
}

// PRs つきの pr-batch の重複は duplicate_request で、既存の queue_id を返す（順序・repo の大文字小文字は無視。集合が違えば別）。
func TestSubmitDuplicatePRBatch(t *testing.T) {
	r := newRig(t, nil)
	first := mustSubmit(t, r, prBatch(1, 2, 3), true)
	for name, e := range map[string]queue.Entry{"順序違い": prBatch(3, 1, 2), "repo の大文字": func() queue.Entry {
		e := prBatch(2, 1, 3)
		e.Repo = "O/R"
		return e
	}()} {
		if _, err := r.Submit(context.Background(), e, true); codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != first.Entry.ID {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for name, e := range map[string]queue.Entry{"部分集合": prBatch(1, 2), "上位集合": prBatch(1, 2, 3, 4), "別の PR": prBatch(4, 5)} {
		if _, err := r.Submit(context.Background(), e, true); err != nil {
			t.Errorf("%s が重複になりました: %v", name, err)
		}
	}
}

// 受理して作業中の pr-batch も重複（受理済みの queue_id を返す）。
func TestSubmitDuplicatePRBatchWhileWorking(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	sub, _ := r.working(t, prBatch(7, 8))
	_, err := r.Submit(context.Background(), prBatch(8, 7), true)
	if codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != sub.Entry.ID || detail(t, err, "pane") != "T1" {
		t.Errorf("err = %v", err)
	}
}
