package desttests

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/webhook"
	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

// Issue #195: 通知先のマスター（SQLite）の ID を指した依頼の通知は、その送り先だけに届き、デフォルトの [webhook] には届かない。
// ID が無ければ（依頼につながらない通知を含む）デフォルトの送り先に届く。

func queueID(c string) string { return "q_" + strings.Repeat(c, 32) }

func event(id, notifyID string) queue.Event {
	return queue.Event{
		QueueID: id, NotifyID: notifyID, Session: "0", Pane: "0:T2", PaneLocal: "T2", PaneID: "%3", Repo: "ousiassllc/swarm-console",
		Skill: "issue-sweep", Issues: []int{195}, Title: "swarm-console issue-sweep #195", At: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
	}
}

func eventOf(t *testing.T, r *receiver, i int) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.received()[i].body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// 通知先 ID ありは、その送り先だけに届き（デフォルトにも別の送り先にも届かない）、ID なしはデフォルトだけに届く。
// 通知先には [webhook] の署名の鍵・トークンを付けない（別の受け手へ渡さない）。URL は台帳・ログに出ない。
func TestNotifyIDRoutesOnlyToThatDestination(t *testing.T) {
	g := newRig(t, true)
	sink := queuehook.New(g.n, nil)

	sink.Started(event(queueID("1"), g.idA))
	g.flush()
	if def, a, b := g.counts(); def != 0 || a != 1 || b != 0 {
		t.Fatalf("ID=A のあと: デフォルト=%d A=%d B=%d, want 0 1 0", def, a, b)
	}
	h := g.a.received()[0]
	if h.header.Get("Authorization") != "" || h.header.Get("X-Swarm-Console-Signature") != "" || h.header.Get("X-Swarm-Console-Event-Id") == "" {
		t.Errorf("通知先へのヘッダー = %v", h.header)
	}
	if m := eventOf(t, g.a, 0); m["event"] != queuehook.EventStarted || m["queue_id"] != queueID("1") {
		t.Errorf("本文 = %v", m)
	}

	sink.Started(event(queueID("2"), "")) // ID なし → デフォルト
	g.flush()
	if def, a, b := g.counts(); def != 1 || a != 1 || b != 0 {
		t.Fatalf("ID なしのあと: デフォルト=%d A=%d B=%d, want 1 1 0", def, a, b)
	}
	if h := g.def.received()[0]; h.header.Get("Authorization") != "Bearer "+defToken || h.header.Get("X-Swarm-Console-Signature") == "" {
		t.Errorf("デフォルトへのヘッダー = %v", h.header)
	}

	f := event(queueID("3"), g.idB)
	f.Reason = queue.ReasonNotAccepted
	sink.Failed(f) // failed も、その依頼の送り先だけ
	g.flush()
	if def, a, b := g.counts(); def != 1 || a != 1 || b != 1 {
		t.Fatalf("ID=B の failed のあと: デフォルト=%d A=%d B=%d, want 1 1 1", def, a, b)
	}
	for _, text := range []string{g.ledger(), g.logs.String()} {
		for _, secret := range []string{g.a.srv.URL, g.b.srv.URL, defSecret, defToken} {
			if strings.Contains(text, secret) {
				t.Errorf("秘密の値 %q が台帳・ログに出ています:\n%s", secret, text)
			}
		}
	}
}

// 自動クローズの判定（pane.idle_report）も、依頼の通知先だけに届く。
func TestAutoCloseIdleReportFollowsNotifyID(t *testing.T) {
	g := newRig(t, true)
	r := queue.Report{
		Event:      event(queueID("4"), g.idA),
		AcceptedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), IdleSince: time.Date(2026, 12, 9, 9, 1, 0, 0, time.UTC), CloseReason: queue.CloseDone, Closed: true,
	}
	queuehook.New(g.n, nil).IdleReport(r)
	g.flush()
	if def, a, b := g.counts(); def != 0 || a != 1 || b != 0 {
		t.Fatalf("デフォルト=%d A=%d B=%d, want 0 1 0", def, a, b)
	}
	if m := eventOf(t, g.a, 0); m["event"] != webhook.EventPaneIdleReport || m["queue_id"] != queueID("4") || m["closed"] != true {
		t.Errorf("本文 = %v", m)
	}
}

// ペインに残った通知先（メモの notify_to。dispatch_task が notify_id つきで送ったあと）は、依頼につながる pane.idle_report だけが使い、
// 依頼につながらない pane.asking はデフォルトに届く。メモに通知先が無い（次の指示で入れ替わった・手で流した）ペインの idle_report はデフォルトに届く。
func TestPaneIdleReportUsesNotifyToAndAskingUsesDefault(t *testing.T) {
	g := newRig(t, true)
	g.note = &notes.Summary{From: "そら", Repo: "r", AcceptedVia: notes.AcceptedViaTask, NotifyTo: g.idA}

	g.snap(agent.StateWorking)
	g.snap(agent.StateAsking) // 作業中に質問で止まった → デフォルト
	g.flush()
	if def, a, _ := g.counts(); def != 1 || a != 0 {
		t.Fatalf("pane.asking: デフォルト=%d A=%d, want 1 0", def, a)
	}
	if m := eventOf(t, g.def, 0); m["event"] != webhook.EventPaneAsking {
		t.Errorf("デフォルトに届いたのが pane.asking でない: %v", m)
	}

	g.snap(agent.StateWorking)
	g.writeReport()
	g.snap(agent.StateIdle) // 最終報告が書かれた → 通知先 A だけ
	g.flush()
	if def, a, b := g.counts(); def != 1 || a != 1 || b != 0 {
		t.Fatalf("pane.idle_report: デフォルト=%d A=%d B=%d, want 1 1 0", def, a, b)
	}
	if m := eventOf(t, g.a, 0); m["event"] != webhook.EventPaneIdleReport {
		t.Errorf("A に届いたのが pane.idle_report でない: %v", m)
	}

	// 次の指示（通知先なし。手で流した dispatch か、notify_id なしの dispatch_task）でメモの通知先が消えたペインは、デフォルトに届く。
	g.note = &notes.Summary{From: "そら", Repo: "r", AcceptedVia: notes.AcceptedViaManual}
	g.snap(agent.StateWorking)
	g.at = g.at.Add(time.Second)
	g.writeReport()
	g.snap(agent.StateIdle)
	g.flush()
	if def, a, b := g.counts(); def != 2 || a != 1 || b != 0 {
		t.Fatalf("通知先が消えたあと: デフォルト=%d A=%d B=%d, want 2 1 0", def, a, b)
	}
}

// 通知先がマスターから消えていたら、送らずに諦める（デフォルトの送り先へは回さない）。理由はログに固定の語で出て、URL は出ない。
func TestRemovedDestinationIsNotRedirectedToDefault(t *testing.T) {
	g := newRig(t, true)
	if err := g.store.Remove(context.Background(), g.idA); err != nil {
		t.Fatal(err)
	}
	queuehook.New(g.n, nil).Started(event(queueID("5"), g.idA))
	g.flush()
	if def, a, b := g.counts(); def != 0 || a != 0 || b != 0 {
		t.Fatalf("デフォルト=%d A=%d B=%d, want 0 0 0", def, a, b)
	}
	if logs := g.logs.String(); !strings.Contains(logs, destination.ReasonNotFound) || strings.Contains(logs, g.a.srv.URL) {
		t.Errorf("ログ:\n%s", logs)
	}
}

// [webhook] が無くても、通知先 ID つきの依頼は送り先に届く。ID なしの通知は（デフォルトの送り先が無いので）どこにも送らない。
func TestDestinationWorksWithoutDefaultWebhook(t *testing.T) {
	g := newRig(t, false)
	sink := queuehook.New(g.n, nil)
	sink.Started(event(queueID("6"), ""))
	sink.Started(event(queueID("7"), g.idB))
	g.flush()
	if def, a, b := g.counts(); def != 0 || a != 0 || b != 1 {
		t.Fatalf("デフォルト=%d A=%d B=%d, want 0 0 1", def, a, b)
	}
}
