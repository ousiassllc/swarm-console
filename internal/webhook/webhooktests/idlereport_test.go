package webhooktests

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// pane.idle_report（Issue #93。FR-STATE-1〜3）の、公開の API だけで確かめられる動き。

func idleRig(t *testing.T) (*rig, *receiver) {
	t.Helper()
	r := newReceiver(t, "KEY-I-0000", "TOK-I-0000")
	return newRig(t, r.target(3)), r
}

// working→idle とレポート作成で POST が 1 回だけ届く。同じ回では、そのあと何度スナップショットを見ても、重ねて送らない。
// idle のまま最終報告を更新しても、idle が IdleSettle 続いて変わらなくなるまでは重ねて送らない（それより先は rewritten_test.go）。
func TestPostsOnceWhenWorkingToIdleWithReport(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.report("0", "done\n") // 作業中に最終報告が書かれた
	g.see("0", agent.StateWorking)
	g.see("0", agent.StateIdle)

	if got := len(r.received()); got != 1 {
		t.Fatalf("POST = %d 回, want 1", got)
	}
	pl := payloadOf(t, r.received()[0])
	want := webhook.Payload{
		Event: webhook.EventPaneIdleReport, EventID: pl.EventID, Session: "0", Pane: "T2", PaneID: "%3",
		Note:           webhook.Note{From: "そら", Repo: "ousiassllc/swarm-console", Items: []string{"#93"}, Next: "PR を出す", AcceptedVia: "manual"},
		ReportPath:     pl.ReportPath,
		StateChangedAt: g.at.Format(time.RFC3339),
	}
	if pl.EventID == "" || !strings.HasSuffix(pl.ReportPath, "/reports/0_T2.md") || pl.Event != want.Event || pl.Session != want.Session ||
		pl.Pane != want.Pane || pl.PaneID != want.PaneID || pl.Note.From != want.Note.From || pl.StateChangedAt != want.StateChangedAt ||
		len(pl.Note.Items) != 1 || pl.Note.Next != want.Note.Next || pl.Note.Repo != want.Note.Repo || pl.Note.AcceptedVia != want.Note.AcceptedVia {
		t.Errorf("payload\n got=%+v\nwant=%+v", pl, want)
	}

	g.see("0", agent.StateIdle) // 同じ回
	g.report("0", "done again, longer\n")
	g.see("0", agent.StateIdle)
	g.see("0", agent.StateIdle)
	g.see("0", agent.StateIdle) // 更新を見てから 10 秒。IdleSettle（15 秒）には届かない
	if got := len(r.received()); got != 1 {
		t.Fatalf("同じ回で重ねて送っています: %d 回", got)
	}
}

// 次の回（working に戻って、また idle）は別のイベントとして 1 回送る。event_id が違う。
func TestNextRoundPostsAgainWithNewEventID(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.report("0", "one\n")
	g.see("0", agent.StateIdle)
	g.see("0", agent.StateWorking) // 新しい指示
	g.report("0", "two, and longer\n")
	g.see("0", agent.StateIdle)

	hits := r.received()
	if len(hits) != 2 {
		t.Fatalf("POST = %d 回, want 2", len(hits))
	}
	if a, b := payloadOf(t, hits[0]).EventID, payloadOf(t, hits[1]).EventID; a == b {
		t.Errorf("回が違うのに event_id が同じ: %s", a)
	}
}

// idle になったあとにレポートが書かれる順でも、書かれたときに 1 回だけ送る。書かれるまでは送らない。
func TestReportWrittenAfterIdlePostsOnce(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.see("0", agent.StateIdle)
	g.see("0", agent.StateIdle)
	if len(r.received()) != 0 {
		t.Fatal("レポートが無いのに送りました")
	}
	g.report("0", "done\n")
	g.see("0", agent.StateIdle)
	g.report("0", "done, more\n")
	g.see("0", agent.StateIdle)
	if got := len(r.received()); got != 1 {
		t.Fatalf("POST = %d 回, want 1", got)
	}
}

// 前の回のレポートが残っているだけで、今回は書かれなかったら送らない（working を見たときと同じファイルなら「書けた」ではない）。
func TestStaleReportFromEarlierRoundDoesNotTrigger(t *testing.T) {
	g, r := idleRig(t)
	g.report("0", "stale\n") // 前の回の残り
	g.see("0", agent.StateWorking)
	g.see("0", agent.StateIdle)
	g.see("0", agent.StateIdle)
	if len(r.received()) != 0 {
		t.Fatal("今回書かれていないレポートで送りました")
	}
}

// working のあとに asking・unknown・stalled をはさんでも同じ回で、idle とレポートで pane.idle_report が 1 回だけ届く
// （asking は別のイベント pane.asking。FR-STATE-9）。shell に戻ったら回を捨てる（そのあとの idle では送らない）。
// working を見ていない（回を持たない）ペインは、asking をはさんで idle になり、レポートが書かれても pane.idle_report は送らない。
func TestRoundSurvivesAskingAndUnknown(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.see("0", agent.StateAsking)
	g.see("0", agent.StateUnknown)
	g.report("0", "done\n")
	g.see("0", agent.StateStalled)
	g.see("0", agent.StateIdle)
	if got := count(t, r, webhook.EventPaneIdleReport); got != 1 {
		t.Fatalf("pane.idle_report = %d 回, want 1", got)
	}
	if got := count(t, r, webhook.EventPaneAsking); got != 1 {
		t.Fatalf("pane.asking = %d 回, want 1", got)
	}

	g2, r2 := idleRig(t)
	g2.see("0", agent.StateWorking)
	g2.see("0", agent.StateShell)
	g2.report("0", "done\n")
	g2.see("0", agent.StateIdle)
	if len(r2.received()) != 0 {
		t.Fatal("shell に戻った回で送りました")
	}
	g2.see("0", agent.StateAsking) // working を見ていない回で質問が出て閉じても、報告の件は送らない
	g2.report("0", "done, and longer\n")
	g2.see("0", agent.StateIdle)
	if got := count(t, r2, webhook.EventPaneIdleReport); got != 0 {
		t.Fatal("working を見ていない回で pane.idle_report を送りました")
	}
}

// 署名と Bearer は本文と送り先の値で付く。署名・トークンを設定しなければ、そのヘッダーは付けない。
func TestSignatureAndBearerHeaders(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.report("0", "done\n")
	g.see("0", agent.StateIdle)
	h := r.received()[0]
	assertSigned(t, r, h)
	if h.header.Get("Content-Type") != "application/json" || h.header.Get("X-Swarm-Console-Event-Id") != payloadOf(t, h).EventID {
		t.Errorf("ヘッダー: %v", h.header)
	}

	bare := newReceiver(t, "", "")
	cfg := bare.target(3)
	cfg.Secret, cfg.Token = "", ""
	g2 := newRig(t, config.Webhook{URL: cfg.URL, MaxAttempts: 3, RetryInterval: time.Second, Timeout: 5 * time.Second})
	g2.see("0", agent.StateWorking)
	g2.report("0", "done\n")
	g2.see("0", agent.StateIdle)
	hdr := bare.received()[0].header
	if hdr.Get("X-Swarm-Console-Signature") != "" || hdr.Get("Authorization") != "" {
		t.Errorf("設定していないのに付いています: %v", hdr)
	}
}

// Issue #176: 実ファイルの最終報告から要点を読んで summary に載せる。全文は載せない。
func TestIdleReportCarriesSummaryFromReportFile(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.report("0", "# 完了報告\n\n## 要点\n- やったこと: a\n- 結果: PR #1、head abc、CI pass\n- 悠太さんに聞きたいこと: なし\n- 次の一手: 待つ\n\nSECRET-DETAIL\n")
	g.see("0", agent.StateIdle)
	hits := r.received()
	if len(hits) != 1 {
		t.Fatalf("POST = %d 回, want 1", len(hits))
	}
	pl := payloadOf(t, hits[0])
	if !pl.Summary.OK || pl.Summary.WhatDone != "a" || pl.Summary.Result != "PR #1、head abc、CI pass" || pl.Summary.Ask != "なし" || pl.Summary.Next != "待つ" {
		t.Errorf("summary = %+v", pl.Summary)
	}
	if strings.Contains(string(hits[0].body), "SECRET-DETAIL") {
		t.Errorf("レポート全文が載っています: %s", hits[0].body)
	}
}

// Issue #176: 要点ブロックが無い報告でも通知は送る（summary.ok: false）。
func TestIdleReportSentWithFailedSummaryWhenNoBlock(t *testing.T) {
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.report("0", "done\n")
	g.see("0", agent.StateIdle)
	hits := r.received()
	if len(hits) != 1 {
		t.Fatalf("POST = %d 回, want 1", len(hits))
	}
	if pl := payloadOf(t, hits[0]); pl.Summary.OK || pl.Summary.Error != "missing_block" {
		t.Errorf("summary = %+v", pl.Summary)
	}
}

// Issue #176・FR-STATE-2: パースは件を作る時の 1 回だけ。本文は台帳にバイト列で固定され、そのあと最終報告を書き換えても、
// 再送（送信が中断され、再起動して送り直す）でも 1 バイトも変わらない。
func TestSummaryBodyIsFrozenAcrossRestart(t *testing.T) {
	const report = "## 要点\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: 待つ\n"
	r := newReceiver(t, "KEY-F-0000", "TOK-F-0000")
	r.setStatus(http.StatusServiceUnavailable)
	g := bareRig(t)
	g.sleep = func(ctx context.Context, _ time.Duration) error { g.cancel(); return ctx.Err() } // 1 回目の失敗のあと、再送の待ちで終了する
	g.build(r.target(3))
	g.snap(agent.StateWorking, "0")
	g.report("0", report)
	g.snap(agent.StateIdle, "0") // see と違い、送信が終わるのを待たない（再送の待ちで中断するため）
	g.wait()                     // 中断。件は台帳に残る
	if got := len(r.received()); got != 1 {
		t.Fatalf("中断までの POST = %d 回, want 1", got)
	}

	g.report("0", strings.ReplaceAll(report, "待つ", "REWRITTEN")) // 件を作ったあとの書き換え
	r.setStatus(http.StatusOK)
	g.sleep = nil
	g.build(r.target(3))
	g.settle()
	hits := r.received()
	if len(hits) != 2 || !bytes.Equal(hits[0].body, hits[1].body) {
		t.Fatalf("再起動の前後で本文が変わっています（%d 回）", len(hits))
	}
	if pl := payloadOf(t, hits[1]); !pl.Summary.OK || pl.Summary.Next != "待つ" || strings.Contains(string(hits[1].body), "REWRITTEN") {
		t.Errorf("summary = %+v", pl.Summary)
	}
}

// Issue #176: 窓（20,000 字）の外のブロック・壊れたキーでも、通知は送る（summary.ok: false。値は無い）。
func TestIdleReportSentWithFailedSummary(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"壊れたキー":    {"## 要点\n- やったこと: a\n- 結果は b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n", "malformed_key"},
		"窓の外のブロック": {strings.Repeat("あ", 20000) + "\n## 要点\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n", "missing_block"},
	} {
		g, r := idleRig(t)
		g.see("0", agent.StateWorking)
		g.report("0", tc.body)
		g.see("0", agent.StateIdle)
		hits := r.received()
		if len(hits) != 1 {
			t.Fatalf("%s: POST = %d 回, want 1", name, len(hits))
		}
		if !strings.Contains(string(hits[0].body), `"summary":{"ok":false,"error":"`+tc.want+`"}`) {
			t.Errorf("%s: 本文 = %s", name, hits[0].body)
		}
	}
}

// Issue #176: 読めない最終報告（権限なし）でも通知は送る（error は unreadable）。root は権限を無視するので除く。
func TestIdleReportSentWhenReportUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root はファイルの権限を無視する")
	}
	g, r := idleRig(t)
	g.see("0", agent.StateWorking)
	g.report("0", "x")
	if err := os.Chmod(filepath.Join(g.dir, "reports", "0_T2.md"), 0); err != nil {
		t.Fatal(err)
	}
	g.see("0", agent.StateIdle)
	hits := r.received()
	if len(hits) != 1 || !strings.Contains(string(hits[0].body), `"summary":{"ok":false,"error":"unreadable"}`) {
		t.Fatalf("hits = %d", len(hits))
	}
}

// Issue #180 仕様 4: 自動クローズの対象のペイン（Hold が true）は、ここでは pane.idle_report を作らない（閉じるかどうかを決めた自動クローズが 1 本だけ出す）。
// 置くときは、件にするはずだった中身（最終報告のパスと、その時点の要点・idle を見始めた時刻）を Hold に 1 回だけ渡す（決める前に外れたら、それで出す）。
// 対象でないペインは今までどおり 1 本で、closed: false・close_reason: "not_target"・状態行の値を載せる。
func TestIdleReportHeldForAutoCloseTargets(t *testing.T) {
	for _, held := range []bool{true, false} {
		r := newReceiver(t, "KEY-H-0000", "TOK-H-0000")
		g := bareRig(t)
		var rounds []webhook.HeldRound
		g.hold = func(_ *pane.Snapshot, _ *pane.PaneState, hr webhook.HeldRound) bool {
			rounds = append(rounds, hr)
			return held
		}
		g.build(r.target(3))
		g.see("0", agent.StateWorking)
		g.report("0", "## 要点\n- 状態: 判断待ち\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: c\n- 次の一手: d\n")
		g.see("0", agent.StateIdle)
		g.see("0", agent.StateIdle)
		g.drain()
		hits := r.received()
		if held {
			if len(hits) != 0 {
				t.Fatalf("対象のペインの件を Notifier が作った: %d", len(hits))
			}
			if len(rounds) != 1 || rounds[0].Summary.Status != "判断待ち" || rounds[0].Summary.WhatDone != "a" ||
				!strings.HasSuffix(rounds[0].ReportPath, "/0_T2.md") || rounds[0].IdleSince.IsZero() {
				t.Fatalf("Hold に渡した中身 = %+v", rounds)
			}
			continue
		}
		if len(hits) != 1 {
			t.Fatalf("対象でないペイン: POST = %d, want 1", len(hits))
		}
		pl := payloadOf(t, hits[0])
		if pl.Closed || pl.CloseReason != webhook.CloseNotTarget || pl.Status != "判断待ち" || pl.Summary.Status != "判断待ち" || pl.QueueID != "" || pl.ReportArchive != "" {
			t.Fatalf("payload = %+v", pl)
		}
	}
}
