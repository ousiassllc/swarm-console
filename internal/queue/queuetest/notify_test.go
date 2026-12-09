package queuetest

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Issue #195: 依頼の通知先 ID は、queue.started・queue.failed の通知にそのまま付き（通知先なしは空のまま）、queue.json に保存されて再起動でも残る。
func TestNotifyIDReachesStartedAndFailedEvents(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	withDest, plain := entry("issue-sweep", 1), entry("issue-sweep", 2)
	withDest.NotifyID = "nd_0123456789abcdef"
	a, b := mustSubmit(t, r, withDest, true), mustSubmit(t, r, plain, true)
	if _, err := r.Run(context.Background(), *a.Claim, newSender(r, true).send, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(context.Background(), *b.Claim, newSender(r, true).send, nil); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range r.Sink.started {
		got[e.QueueID] = e.NotifyID
	}
	if len(got) != 2 || got[a.Entry.ID] != "nd_0123456789abcdef" || got[b.Entry.ID] != "" {
		t.Errorf("queue.started の通知先 = %v", got)
	}

	// 受理されない依頼（再送も受理されず failed）の queue.failed にも付く。
	f := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	failing := entry("issue-sweep", 3)
	failing.NotifyID = "nd_fedcba9876543210"
	fa := mustSubmit(t, f, failing, true)
	if _, err := f.Run(context.Background(), *fa.Claim, newSender(f, false, false).send, (&closer{rig: f}).close); err != nil {
		t.Fatal(err)
	}
	if len(f.Sink.failed) != 1 || f.Sink.failed[0].NotifyID != "nd_fedcba9876543210" {
		t.Errorf("queue.failed = %+v", f.Sink.failed)
	}
}

func TestNotifyIDIsPersistedInQueueFile(t *testing.T) {
	r := newRig(t, nil) // 全ペインが working → 順番待ち
	e := entry("issue-sweep", 9)
	e.NotifyID = "nd_0123456789abcdef"
	sub := mustSubmit(t, r, e, true)
	l := r.restartFrom(t)
	if got, err := l.Get(sub.Entry.ID, all); err != nil || got.NotifyID != e.NotifyID {
		t.Errorf("再起動後の依頼 = %+v (%v)", got, err)
	}
}
