package webhooktests

import (
	"encoding/json"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

// N1: 決める前に対象から外れた（superseded）通知は、その作業の完了通知として置いたときの要点のまま出し、
// queue_id と close_reason で前の作業のものと分かる。held_summary は付けない（Issue #261）。
func TestAutoCloseSupersededIdleReportKeepsHeldSummary(t *testing.T) {
	r := newReceiver(t, "KEY-QS-0000", "TOK-QS-0000")
	g := newRig(t, r.target(3))
	sink := queuehook.New(g.n, nil)
	rep := queueReport(queueID("5"))
	rep.Closed, rep.CloseReason, rep.ReportArchive, rep.NoteArchive = false, queue.CloseSuperseded, "", ""
	sink.IdleReport(rep)
	hits := waitHits(t, r, 1)
	g.drain()
	var m map[string]any
	if err := json.Unmarshal(hits[0].body, &m); err != nil {
		t.Fatal(err)
	}
	sum, _ := m["summary"].(map[string]any)
	if m["close_reason"] != "superseded" || m["closed"] != false || m["queue_id"] != queueID("5") || m["status"] != "完了" || sum["status"] != "完了" || sum["result"] != "PR #1" || sum["what_done"] != "実装" {
		t.Errorf("前の作業の完了通知になっていない: %v", m)
	}
	if _, ok := m["held_summary"]; ok {
		t.Errorf("held_summary = %v", m["held_summary"])
	}
}

// N2: wait_timeout の通知を出したあと、自動クローズが決めた通知は、受け手が捨てないよう別の event_id で届く（どちらも 1 回ずつ。再度入れても増えない）。
func TestAutoCloseReportAfterWaitTimeoutHasOwnEventID(t *testing.T) {
	r := newReceiver(t, "KEY-QW-0000", "TOK-QW-0000")
	g := newRig(t, r.target(3))
	sink := queuehook.New(g.n, nil)
	timeout := queueReport(queueID("6"))
	timeout.Closed, timeout.CloseReason, timeout.ReportArchive, timeout.NoteArchive = false, queue.CloseWaitTimeout, "", ""
	closed := queueReport(queueID("6"))
	closed.AfterTimeout = true
	// 同じ event_id の件は、まだ outbox にあるあいだだけ作り直さない（送り終えたあとの再投入は受け手が event_id で捨てる）。
	// 送り終えるまでの早さで POST の数が変わるので、それぞれ 1 回ずつ入れて数を確かめる。
	sink.IdleReport(timeout)
	sink.IdleReport(closed)
	hits := waitHits(t, r, 2)
	g.drain()
	if got := len(r.received()); got != 2 {
		t.Fatalf("POST = %d, want 2", got)
	}
	ids := map[string]string{}
	for _, h := range hits {
		var m map[string]any
		if err := json.Unmarshal(h.body, &m); err != nil {
			t.Fatal(err)
		}
		ids[m["close_reason"].(string)] = m["event_id"].(string)
	}
	if ids["wait_timeout"] == "" || ids["done"] == "" || ids["wait_timeout"] == ids["done"] {
		t.Errorf("event_id = %v", ids)
	}
	// wait_timeout の event_id は、続きが無いときの通知と同じ値のまま（出し直して二重に出さない）。
	if plain := queueReport(queueID("6")); queuehookEventID(t, plain) != ids["wait_timeout"] {
		t.Errorf("wait_timeout の event_id が変わった: %v", ids)
	}
}

func queuehookEventID(t *testing.T, r queue.Report) string {
	t.Helper()
	rr := newReceiver(t, "KEY-QE-0000", "TOK-QE-0000")
	g := newRig(t, rr.target(3))
	queuehook.New(g.n, nil).IdleReport(r)
	hits := waitHits(t, rr, 1)
	g.drain()
	var m map[string]any
	if err := json.Unmarshal(hits[0].body, &m); err != nil {
		t.Fatal(err)
	}
	return m["event_id"].(string)
}
