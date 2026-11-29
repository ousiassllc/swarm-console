package queuetest

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// 消さない failed は、これまでどおり 7 日残って重複になる。消した failed の変更は queue.json にも残る（再起動しても戻らない）。
func TestCancelFailedOnlyFreesThatKey(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	ctx := context.Background()
	notAccepted := func(context.Context, queue.Claim) (bool, error) { return false, nil }
	var ids []string
	for _, n := range []int{1, 2} {
		sub := mustSubmit(t, r, entry("issue-sweep", n), true)
		if _, err := r.Run(ctx, *sub.Claim, notAccepted, nil); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, sub.Entry.ID)
	}
	if res, err := r.Cancel(ctx, ids[0], all); err != nil || !res.Canceled {
		t.Fatalf("Cancel = %+v %v", res, err)
	}
	r.reopen(t)
	if l := r.List(all); len(l) != 1 || l[0].ID != ids[1] || l[0].State != queue.StateFailed {
		t.Fatalf("再読込後の一覧 = %+v", l)
	}
	if _, err := r.Submit(ctx, entry("issue-sweep", 2), true); codeOf(err) != apperr.DuplicateRequest || detail(t, err, "queue_id") != ids[1] {
		t.Errorf("消していない failed は重複のまま: %v", err)
	}
	if _, err := r.Submit(ctx, entry("issue-sweep", 1), true); err != nil {
		t.Errorf("消した failed の鍵が残っています: %v", err)
	}
}

// 受理されてペインが作業中（working・asking・stalled）の依頼は消さず、state: working と pane を返す。何も送らない（Panes は読むだけ）。
func TestCancelRefusesWhileAgentIsBusy(t *testing.T) {
	for _, st := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(st), func(t *testing.T) {
			r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
			sub := mustSubmit(t, r, entry("issue-sweep", 1), true)
			if acc, err := r.Run(context.Background(), *sub.Claim, sendOK, nil); err != nil || !acc {
				t.Fatal(acc, err)
			}
			r.Clk.Advance(time.Second)
			r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": st})
			res, err := r.Cancel(context.Background(), sub.Entry.ID, all)
			if err != nil || res.Canceled || res.State != "working" || res.Pane != "T1" {
				t.Errorf("Cancel = %+v %v", res, err)
			}
			if _, err := r.Submit(context.Background(), entry("issue-sweep", 1), true); codeOf(err) != apperr.DuplicateRequest {
				t.Errorf("作業中の鍵が外れました: %v", err)
			}
		})
	}
}
