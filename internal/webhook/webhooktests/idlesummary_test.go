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
	"github.com/ousiassllc/swarm-console/internal/webhook/webhooktests/hookrig"
)

// Issue #176: 実ファイルの最終報告から要点を読んで summary に載せる。全文は載せない。
func TestIdleReportCarriesSummaryFromReportFile(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.Report("0", "# 完了報告\n\n## 要点\n- やったこと: a\n- 結果: PR #1、head abc、CI pass\n- 悠太さんに聞きたいこと: なし\n- 次の一手: 待つ\n\nSECRET-DETAIL\n")
	g.See("0", agent.StateIdle)
	hits := r.Received()
	if len(hits) != 1 {
		t.Fatalf("POST = %d 回, want 1", len(hits))
	}
	pl := hookrig.PayloadOf(t, hits[0])
	if !pl.Summary.OK || pl.Summary.WhatDone != "a" || pl.Summary.Result != "PR #1、head abc、CI pass" || pl.Summary.Ask != "なし" || pl.Summary.Next != "待つ" {
		t.Errorf("summary = %+v", pl.Summary)
	}
	if strings.Contains(string(hits[0].Body), "SECRET-DETAIL") {
		t.Errorf("レポート全文が載っています: %s", hits[0].Body)
	}
}

// Issue #176: 要点ブロックが無い報告でも通知は送る（summary.ok: false）。
func TestIdleReportSentWithFailedSummaryWhenNoBlock(t *testing.T) {
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.Report("0", "done\n")
	g.See("0", agent.StateIdle)
	hits := r.Received()
	if len(hits) != 1 {
		t.Fatalf("POST = %d 回, want 1", len(hits))
	}
	if pl := hookrig.PayloadOf(t, hits[0]); pl.Summary.OK || pl.Summary.Error != "missing_block" {
		t.Errorf("summary = %+v", pl.Summary)
	}
}

// Issue #176・FR-STATE-2: パースは件を作る時の 1 回だけ。本文は台帳にバイト列で固定され、そのあと最終報告を書き換えても、
// 再送（送信が中断され、再起動して送り直す）でも 1 バイトも変わらない。
func TestSummaryBodyIsFrozenAcrossRestart(t *testing.T) {
	const report = "## 要点\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: 待つ\n"
	r := hookrig.NewReceiver(t, "KEY-F-0000", "TOK-F-0000")
	r.SetStatus(http.StatusServiceUnavailable)
	g := hookrig.BareRig(t)
	g.Sleep = func(ctx context.Context, _ time.Duration) error { g.Cancel(); return ctx.Err() } // 1 回目の失敗のあと、再送の待ちで終了する
	g.Build(r.Target(3))
	g.Snap(agent.StateWorking, "0")
	g.Report("0", report)
	g.Snap(agent.StateIdle, "0") // see と違い、送信が終わるのを待たない（再送の待ちで中断するため）
	g.Wait()                     // 中断。件は台帳に残る
	if got := len(r.Received()); got != 1 {
		t.Fatalf("中断までの POST = %d 回, want 1", got)
	}

	g.Report("0", strings.ReplaceAll(report, "待つ", "REWRITTEN")) // 件を作ったあとの書き換え
	r.SetStatus(http.StatusOK)
	g.Sleep = nil
	g.Build(r.Target(3))
	g.Settle()
	hits := r.Received()
	if len(hits) != 2 || !bytes.Equal(hits[0].Body, hits[1].Body) {
		t.Fatalf("再起動の前後で本文が変わっています（%d 回）", len(hits))
	}
	if pl := hookrig.PayloadOf(t, hits[1]); !pl.Summary.OK || pl.Summary.Next != "待つ" || strings.Contains(string(hits[1].Body), "REWRITTEN") {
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
		g.See("0", agent.StateWorking)
		g.Report("0", tc.body)
		g.See("0", agent.StateIdle)
		hits := r.Received()
		if len(hits) != 1 {
			t.Fatalf("%s: POST = %d 回, want 1", name, len(hits))
		}
		if !strings.Contains(string(hits[0].Body), `"summary":{"ok":false,"error":"`+tc.want+`"}`) {
			t.Errorf("%s: 本文 = %s", name, hits[0].Body)
		}
	}
}

// Issue #176: 読めない最終報告（権限なし）でも通知は送る（error は unreadable）。root は権限を無視するので除く。
func TestIdleReportSentWhenReportUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root はファイルの権限を無視する")
	}
	g, r := idleRig(t)
	g.See("0", agent.StateWorking)
	g.Report("0", "x")
	if err := os.Chmod(filepath.Join(g.Dir, "reports", "0_T2.md"), 0); err != nil {
		t.Fatal(err)
	}
	g.See("0", agent.StateIdle)
	hits := r.Received()
	if len(hits) != 1 || !strings.Contains(string(hits[0].Body), `"summary":{"ok":false,"error":"unreadable"}`) {
		t.Fatalf("hits = %d", len(hits))
	}
}
