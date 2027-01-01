package webhooktests

import (
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/webhook"
	"github.com/ousiassllc/swarm-console/internal/webhook/webhooktests/hookrig"
)

// pane.idle_report（Issue #93。FR-STATE-1〜3）の、公開の API だけで確かめられる動き。

func idleRig(t *testing.T) (*hookrig.Rig, *hookrig.Receiver) {
	t.Helper()
	r := hookrig.NewReceiver(t, "KEY-I-0000", "TOK-I-0000")
	return hookrig.NewRig(t, r.Target(3)), r
}

// working→idle とレポート作成で POST が 1 回だけ届く。同じ回では、そのあと何度スナップショットを見ても、重ねて送らない。
// idle のまま最終報告を更新しても、idle が IdleSettle 続いて変わらなくなるまでは重ねて送らない（それより先は rewritten_test.go）。
func TestPostsOnceWhenWorkingToIdleWithReport(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.Report("0", "done\n") // 作業中に最終報告が書かれた
	g.See("0", agent.StateWorking)
	g.See("0", agent.StateIdle)

	if got := len(r.Received()); got != 1 {
		t.Fatalf("POST = %d 回, want 1", got)
	}
	pl := hookrig.PayloadOf(t, r.Received()[0])
	want := webhook.Payload{
		Event: webhook.EventPaneIdleReport, EventID: pl.EventID, Session: "0", Pane: "T2", PaneID: "%3",
		Note:           webhook.Note{From: "そら", Repo: "ousiassllc/swarm-console", Items: []string{"#93"}, Next: "PR を出す", AcceptedVia: "manual"},
		ReportPath:     pl.ReportPath,
		StateChangedAt: g.At.Format(time.RFC3339),
	}
	if pl.EventID == "" || !strings.HasSuffix(pl.ReportPath, "/reports/0_T2.md") || pl.Event != want.Event || pl.Session != want.Session ||
		pl.Pane != want.Pane || pl.PaneID != want.PaneID || pl.Note.From != want.Note.From || pl.StateChangedAt != want.StateChangedAt ||
		len(pl.Note.Items) != 1 || pl.Note.Next != want.Note.Next || pl.Note.Repo != want.Note.Repo || pl.Note.AcceptedVia != want.Note.AcceptedVia {
		t.Errorf("payload\n got=%+v\nwant=%+v", pl, want)
	}

	g.See("0", agent.StateIdle) // 同じ回
	g.Report("0", "done again, longer\n")
	g.See("0", agent.StateIdle)
	g.See("0", agent.StateIdle)
	g.See("0", agent.StateIdle) // 更新を見てから 10 秒。IdleSettle（15 秒）には届かない
	if got := len(r.Received()); got != 1 {
		t.Fatalf("同じ回で重ねて送っています: %d 回", got)
	}
}

// 次の回（working に戻って、また idle）は別のイベントとして 1 回送る。event_id が違う。
func TestNextRoundPostsAgainWithNewEventID(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.Report("0", "one\n")
	g.See("0", agent.StateIdle)
	g.See("0", agent.StateWorking) // 新しい指示
	g.Report("0", "two, and longer\n")
	g.See("0", agent.StateIdle)

	hits := r.Received()
	if len(hits) != 2 {
		t.Fatalf("POST = %d 回, want 2", len(hits))
	}
	if a, b := hookrig.PayloadOf(t, hits[0]).EventID, hookrig.PayloadOf(t, hits[1]).EventID; a == b {
		t.Errorf("回が違うのに event_id が同じ: %s", a)
	}
}

// idle になったあとにレポートが書かれる順でも、書かれたときに 1 回だけ送る。書かれるまでは送らない。
func TestReportWrittenAfterIdlePostsOnce(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.See("0", agent.StateIdle)
	g.See("0", agent.StateIdle)
	if len(r.Received()) != 0 {
		t.Fatal("レポートが無いのに送りました")
	}
	g.Report("0", "done\n")
	g.See("0", agent.StateIdle)
	g.Report("0", "done, more\n")
	g.See("0", agent.StateIdle)
	if got := len(r.Received()); got != 1 {
		t.Fatalf("POST = %d 回, want 1", got)
	}
}

// 前の回のレポートが残っているだけで、今回は書かれなかったら送らない（working を見たときと同じファイルなら「書けた」ではない）。
func TestStaleReportFromEarlierRoundDoesNotTrigger(t *testing.T) {
	g, r := idleRig(t)
	g.Report("0", "stale\n") // 前の回の残り
	g.See("0", agent.StateWorking)
	g.See("0", agent.StateIdle)
	g.See("0", agent.StateIdle)
	if len(r.Received()) != 0 {
		t.Fatal("今回書かれていないレポートで送りました")
	}
}

// working のあとに asking・unknown・stalled をはさんでも同じ回で、idle とレポートで pane.idle_report が 1 回だけ届く
// （asking は別のイベント pane.asking。FR-STATE-9）。shell に戻ったら回を捨てる（そのあとの idle では送らない）。
// working を見ていない（回を持たない）ペインは、asking をはさんで idle になり、レポートが書かれても pane.idle_report は送らない。
func TestRoundSurvivesAskingAndUnknown(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.See("0", agent.StateAsking)
	g.See("0", agent.StateUnknown)
	g.Report("0", "done\n")
	g.See("0", agent.StateStalled)
	g.See("0", agent.StateIdle)
	if got := hookrig.Count(t, r, webhook.EventPaneIdleReport); got != 1 {
		t.Fatalf("pane.idle_report = %d 回, want 1", got)
	}
	if got := hookrig.Count(t, r, webhook.EventPaneAsking); got != 1 {
		t.Fatalf("pane.asking = %d 回, want 1", got)
	}

	g2, r2 := idleRig(t)
	g2.See("0", agent.StateWorking)
	g2.See("0", agent.StateShell)
	g2.Report("0", "done\n")
	g2.See("0", agent.StateIdle)
	if len(r2.Received()) != 0 {
		t.Fatal("shell に戻った回で送りました")
	}
	g2.See("0", agent.StateAsking) // working を見ていない回で質問が出て閉じても、報告の件は送らない
	g2.Report("0", "done, and longer\n")
	g2.See("0", agent.StateIdle)
	if got := hookrig.Count(t, r2, webhook.EventPaneIdleReport); got != 0 {
		t.Fatal("working を見ていない回で pane.idle_report を送りました")
	}
}

// 署名と Bearer は本文と送り先の値で付く。署名・トークンを設定しなければ、そのヘッダーは付けない。
func TestSignatureAndBearerHeaders(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.Report("0", "done\n")
	g.See("0", agent.StateIdle)
	h := r.Received()[0]
	hookrig.AssertSigned(t, r, h)
	if h.Header.Get("Content-Type") != "application/json" || h.Header.Get("X-Swarm-Console-Event-Id") != hookrig.PayloadOf(t, h).EventID {
		t.Errorf("ヘッダー: %v", h.Header)
	}

	bare := hookrig.NewReceiver(t, "", "")
	cfg := bare.Target(3)
	cfg.Secret, cfg.Token = "", ""
	g2 := hookrig.NewRig(t, config.Webhook{URL: cfg.URL, MaxAttempts: 3, RetryInterval: time.Second, Timeout: 5 * time.Second})
	g2.See("0", agent.StateWorking)
	g2.Report("0", "done\n")
	g2.See("0", agent.StateIdle)
	hdr := bare.Received()[0].Header
	if hdr.Get("X-Swarm-Console-Signature") != "" || hdr.Get("Authorization") != "" {
		t.Errorf("設定していないのに付いています: %v", hdr)
	}
}

// Issue #180 仕様 4: 自動クローズの対象のペイン（Hold が true）は、ここでは pane.idle_report を作らない（閉じるかどうかを決めた自動クローズが 1 本だけ出す）。
// 置くときは、件にするはずだった中身（最終報告のパスと、その時点の要点・idle を見始めた時刻）を Hold に 1 回だけ渡す（決める前に外れたら、それで出す）。
// 対象でないペインは今までどおり 1 本で、closed: false・close_reason: "not_target"・状態行の値を載せる。
func TestIdleReportHeldForAutoCloseTargets(t *testing.T) {
	for _, held := range []bool{true, false} {
		r := hookrig.NewReceiver(t, "KEY-H-0000", "TOK-H-0000")
		g := hookrig.BareRig(t)
		var rounds []webhook.HeldRound
		g.Hold = func(_ *pane.Snapshot, _ *pane.PaneState, hr webhook.HeldRound) bool {
			rounds = append(rounds, hr)
			return held
		}
		g.Build(r.Target(3))
		g.See("0", agent.StateWorking)
		g.Report("0", "## 要点\n- 状態: 判断待ち\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: c\n- 次の一手: d\n")
		g.See("0", agent.StateIdle)
		g.See("0", agent.StateIdle)
		g.Drain()
		hits := r.Received()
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
		pl := hookrig.PayloadOf(t, hits[0])
		if pl.Closed || pl.CloseReason != webhook.CloseNotTarget || pl.Status != "判断待ち" || pl.Summary.Status != "判断待ち" || pl.QueueID != "" || pl.ReportArchive != "" {
			t.Fatalf("payload = %+v", pl)
		}
	}
}
