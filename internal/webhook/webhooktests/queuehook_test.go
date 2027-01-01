package webhooktests

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
	"github.com/ousiassllc/swarm-console/internal/webhook/webhooktests/hookrig"
)

// Issue #177（FR-STATE-14・15）: 順番待ちの queue.started・queue.failed は、pane.idle_report と同じ送り先・署名・トークン・台帳で届く。

func queueID(c string) string { return "q_" + strings.Repeat(c, 32) }

func queueEvent(id string) queue.Event {
	return queue.Event{
		QueueID: id, Session: "0", Pane: "0:T2", PaneLocal: "T2", PaneID: "%3", Repo: "ousiassllc/swarm-console",
		Skill: "issue-sweep", Issues: []int{172, 173}, Title: "swarm-console issue-sweep #172 #173",
		At: time.Date(2026, 11, 29, 10, 0, 0, 0, time.FixedZone("JST", 9*3600)),
	}
}

func waitHits(t *testing.T, r *hookrig.Receiver, n int) []hookrig.Hit {
	t.Helper()
	testutil.Eventually(t, "webhook が届く", func() bool { return len(r.Received()) >= n })
	return r.Received()
}

// 本文は決まった項目だけ（queue_id・pane・repo・skill・issues か pr・title・理由コード・時刻）。署名・Authorization は pane.idle_report と同じ。
// comment の全文などは、そもそもイベント（queue.Event）に持たせないので、本文にも台帳にも載らない。
func TestQueueEventsAreSentWithFixedFields(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-QH-0000", "TOK-QH-0000")
	g := hookrig.NewRig(t, r.Target(3))
	sink := queuehook.New(g.N, nil)
	started := queueEvent(queueID("a"))
	sink.Started(started)
	failed := queueEvent(queueID("b"))
	failed.Reason, failed.Issues, failed.PR = queue.ReasonNotAccepted, nil, 175
	sink.Failed(failed)
	hits := waitHits(t, r, 2)
	g.Drain()

	byEvent := map[string]map[string]any{}
	for _, h := range hits {
		var m map[string]any
		if err := json.Unmarshal(h.Body, &m); err != nil {
			t.Fatal(err)
		}
		byEvent[m["event"].(string)] = m
		if h.Header.Get("X-Swarm-Console-Event-Id") != m["event_id"] || h.Header.Get("Authorization") != "Bearer "+r.Token || h.Header.Get("X-Swarm-Console-Signature") == "" {
			t.Errorf("ヘッダー = %v", h.Header)
		}
		for _, secret := range r.Secrets() {
			if strings.Contains(string(h.Body), secret) || strings.Contains(g.Ledger(), secret) || strings.Contains(g.LogText(), secret) {
				t.Errorf("秘密の値 %q が本文・台帳・ログに出ています", secret)
			}
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if got := strings.Join(keys, ","); got != "at,event,event_id,issues,pane,pane_id,pr,queue_id,reason,repo,session,skill,title" {
			t.Errorf("本文の項目 = %s", got)
		}
	}
	s, f := byEvent[queuehook.EventStarted], byEvent[queuehook.EventFailed]
	if s == nil || f == nil {
		t.Fatalf("届いたイベント = %v", byEvent)
	}
	if s["queue_id"] != started.QueueID || s["pane"] != "T2" || s["pane_id"] != "%3" || s["session"] != "0" || s["repo"] != "ousiassllc/swarm-console" ||
		s["skill"] != "issue-sweep" || s["title"] != started.Title || s["reason"] != "" || s["pr"] != float64(0) || s["at"] != "2026-11-29T01:00:00Z" {
		t.Errorf("queue.started = %v", s)
	}
	if issues := s["issues"].([]any); len(issues) != 2 || issues[0] != float64(172) || issues[1] != float64(173) {
		t.Errorf("issues = %v", s["issues"])
	}
	if f["queue_id"] != failed.QueueID || f["reason"] != queue.ReasonNotAccepted || f["pr"] != float64(175) || len(f["issues"].([]any)) != 0 {
		t.Errorf("queue.failed = %v", f)
	}
	if s["event_id"] == f["event_id"] || s["event_id"] != queuehook.EventID(queuehook.EventStarted, started.QueueID) || !strings.HasPrefix(s["event_id"].(string), "evt_") {
		t.Errorf("event_id = %v / %v", s["event_id"], f["event_id"])
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(s["event_id"].(string), "evt_")); err != nil {
		t.Errorf("event_id の形: %v", err)
	}
}

// 送信が失敗して再送の待ちの間に止まっても、再起動のあとの再送は同じ本文・同じ event_id・同じ署名で届く。
// 同じイベントをもう一度出しても、項目は増えない（本文を作り直さない）。
func TestQueueEventRetryAndRestartKeepSameBytes(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-QR-0000", "TOK-QR-0000")
	r.SetStatus(http.StatusServiceUnavailable)
	cfg := r.Target(5)
	g := hookrig.BareRig(t)
	sleeping := make(chan struct{}, 1)
	g.Sleep = func(ctx context.Context, _ time.Duration) error { // 1 回目の失敗のあとの再送の待ち。終了するまで待つ
		select {
		case sleeping <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}
	g.Build(cfg)
	sink := queuehook.New(g.N, nil)
	ev := queueEvent(queueID("c"))
	ev.Reason = queue.ReasonInterrupted
	sink.Failed(ev)
	testutil.Recv(t, sleeping, "再送の待ち")
	sink.Failed(ev) // 同じ件はまだ outbox にあるので、作り直さない
	g.Cancel()
	g.Wait()
	if got := len(r.Received()); got != 1 {
		t.Fatalf("POST = %d 回, want 1", got)
	}
	if n := strings.Count(g.Ledger(), `"event_id":"evt_`); n < 1 || strings.Count(g.Ledger(), `"attempts":1`) != 1 {
		t.Fatalf("台帳に件が 1 つ残るはず:\n%s", g.Ledger())
	}

	r.SetStatus(http.StatusOK)
	g.Sleep = nil
	g.Build(cfg) // 再起動
	hits := waitHits(t, r, 2)
	g.Drain()
	if len(hits) != 2 || !bytes.Equal(hits[0].Body, hits[1].Body) {
		t.Fatalf("本文が変わっています: %d 回\n%s", len(hits), g.Ledger())
	}
	for _, key := range []string{"X-Swarm-Console-Event-Id", "X-Swarm-Console-Signature"} {
		if hits[0].Header.Get(key) == "" || hits[0].Header.Get(key) != hits[1].Header.Get(key) {
			t.Errorf("%s が変わっています", key)
		}
	}
	if !strings.Contains(g.Ledger(), `"outbox":{}`) {
		t.Errorf("送り終えたのに outbox に残っています:\n%s", g.Ledger())
	}
}

// 送り先の無いセッションの依頼のイベントは、何も作らず、何も送らない（pane.idle_report と同じ。台帳にも入れない）。
func TestQueueEventWithoutDestinationIsNotQueued(t *testing.T) {
	a := hookrig.NewReceiver(t, "KEY-QN-0000", "TOK-QN-0000")
	cfg := config.Webhook{MaxAttempts: 3, RetryInterval: time.Minute, Timeout: 5 * time.Second, Sessions: map[string]config.Webhook{"0": a.Target(3), "1": {}}}
	g := hookrig.NewRig(t, cfg)
	sink := queuehook.New(g.N, nil)
	for _, session := range []string{"1", "2"} { // 表はあるが url が空／表も [webhook] の url も無い
		ev := queueEvent(queueID("d"))
		ev.Session = session
		sink.Started(ev)
		sink.Failed(ev)
	}
	if strings.Contains(g.Ledger(), "evt_") || len(a.Received()) != 0 {
		t.Fatalf("送り先の無いセッションの件が作られました:\n%s", g.Ledger())
	}
	sink.Started(queueEvent(queueID("d")))
	if got := len(waitHits(t, a, 1)); got != 1 {
		t.Errorf("送り先のあるセッション: POST = %d", got)
	}
	g.Drain()
}

// queueReport は自動クローズが閉じたあとの通知（queue.Report）。
func queueReport(id string) queue.Report {
	return queue.Report{
		Event:      queueEvent(id),
		AcceptedAt: time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC), IdleSince: time.Date(2026, 11, 29, 9, 50, 0, 0, time.UTC),
		Closed: true, CloseReason: queue.CloseDone,
		Summary:       reportsummary.Summary{OK: true, Status: reportsummary.StatusDone, WhatDone: "実装", Result: "PR #1", Ask: "なし", Next: "なし"},
		ReportPath:    "/tmp/swarm-console/reports/T2.md",
		Note:          &notes.Summary{From: "kana", Repo: "o/r", Items: []string{"#172"}},
		ReportArchive: "/tmp/swarm-console/reports/archive/T2-1780000000.md",
		NoteArchive:   "/tmp/swarm-console/reports/archive/T2-1780000000.note.json",
		NoteArchived:  true,
	}
}

// Issue #180 仕様 4: 自動クローズの判定は pane.idle_report として 1 本だけ届く（queue.closed は無い）。
// 本文は pane.idle_report の形に、閉じたか・理由・状態・queue_id・控えのパスを足したもの。最終報告の本文は載せない（要点の summary だけ）。
func TestAutoCloseIdleReportCarriesDecision(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-QC-0000", "TOK-QC-0000")
	g := hookrig.NewRig(t, r.Target(3))
	sink := queuehook.New(g.N, nil)
	rep := queueReport(queueID("e"))
	sink.IdleReport(rep)
	sink.IdleReport(rep) // 同じ件はまだ outbox にあるか、送り終えて二度と作られない
	hits := waitHits(t, r, 1)
	g.Drain()
	if got := len(r.Received()); got != 1 {
		t.Fatalf("POST = %d, want 1", got)
	}
	var m map[string]any
	if err := json.Unmarshal(hits[0].Body, &m); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "close_reason,closed,event,event_id,note,note_archive,note_archived,pane,pane_id,queue_id,report_archive,report_path,session,state_changed_at,status,summary" {
		t.Errorf("本文の項目 = %s", got)
	}
	if m["event"] != "pane.idle_report" || m["closed"] != true || m["close_reason"] != "done" || m["status"] != "完了" ||
		m["report_archive"] != rep.ReportArchive || m["note_archive"] != rep.NoteArchive || m["note_archived"] != true || m["queue_id"] != rep.QueueID ||
		m["pane"] != "T2" || m["pane_id"] != "%3" || m["state_changed_at"] != "2026-11-29T09:50:00Z" || m["report_path"] != rep.ReportPath {
		t.Errorf("pane.idle_report = %v", m)
	}
	if sum, _ := m["summary"].(map[string]any); sum["status"] != "完了" || sum["result"] != "PR #1" {
		t.Errorf("summary = %v", m["summary"])
	}
	if note, _ := m["note"].(map[string]any); note["repo"] != "o/r" {
		t.Errorf("note = %v", m["note"])
	}
	if hits[0].Header.Get("X-Swarm-Console-Event-Id") != m["event_id"] || hits[0].Header.Get("Authorization") != "Bearer "+r.Token || hits[0].Header.Get("X-Swarm-Console-Signature") == "" {
		t.Errorf("ヘッダー = %v", hits[0].Header)
	}
}

// 閉じなかったときも 1 本（closed: false と理由）。控えのパスは空の文字列（形を固定する）。再起動をまたぐ再送でも、本文は 1 バイトも変わらない。
func TestAutoCloseIdleReportRetryKeepsSameBytes(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-QX-0000", "TOK-QX-0000")
	r.SetStatus(http.StatusServiceUnavailable)
	cfg := r.Target(5)
	g := hookrig.BareRig(t)
	sleeping := make(chan struct{}, 1)
	g.Sleep = func(ctx context.Context, _ time.Duration) error {
		select {
		case sleeping <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}
	g.Build(cfg)
	sink := queuehook.New(g.N, nil)
	rep := queueReport(queueID("f"))
	rep.Closed, rep.CloseReason, rep.ReportArchive, rep.NoteArchive, rep.NoteArchived = false, queue.CloseStatusPending, "", "", false
	rep.Summary.Status = reportsummary.StatusPending
	sink.IdleReport(rep)
	testutil.Recv(t, sleeping, "再送の待ち")
	g.Cancel()
	g.Wait()

	r.SetStatus(http.StatusOK)
	g.Sleep = nil
	g.Build(cfg) // 再起動
	hits := waitHits(t, r, 2)
	g.Drain()
	if !bytes.Equal(hits[0].Body, hits[1].Body) || !bytes.Contains(hits[0].Body, []byte(`"closed":false,"close_reason":"status_pending","report_archive":"","note_archive":"","note_archived":false`)) {
		t.Fatalf("本文が変わっています・形が違います:\n%s\n%s", hits[0].Body, hits[1].Body)
	}
	if hits[0].Header.Get("X-Swarm-Console-Signature") != hits[1].Header.Get("X-Swarm-Console-Signature") {
		t.Error("署名が変わっています")
	}
}
