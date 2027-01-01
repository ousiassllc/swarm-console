package closetest

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/closetest/closerig"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// Issue #191: 同じ dispatch の途中の idle で pane.idle_report（自動クローズの通知）が出たあと、omp が working に戻って最終報告を書き直し、
// もう一度 idle になったら、新しい event_id でもう一度 pane.idle_report が届く。Scheduler・Closer・Notifier を実物でつなぎ、受け手は httptest。

const pendingReportBody = "## 要点\n- 状態: 判断待ち\n- やったこと: 途中まで\n- 結果: 途中\n- 悠太さんに聞きたいこと: 方針\n- 次の一手: 返事待ち\n\n本文\n"

// renotifyRig は closeRig の Scheduler・Closer に、実物の webhook.Notifier（Hold は Scheduler.HoldsIdleReport）をつないだもの。
type renotifyRig struct {
	*closerig.CloseRig
	n *webhook.Notifier

	mu    sync.Mutex
	posts []webhook.Payload // 受け手に届いた pane.idle_report（届いた順）
}

func newRenotifyRig(t *testing.T) *renotifyRig {
	t.Helper()
	g := &renotifyRig{CloseRig: closerig.NewCloseRig(t)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var pl webhook.Payload
		if json.Unmarshal(body, &pl) == nil && pl.Event == webhook.EventPaneIdleReport {
			g.mu.Lock()
			g.posts = append(g.posts, pl)
			g.mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	// Closer が出す通知（Scheduler の EventSink）は偽の sink に記録され、受け手には届かない。ここで数えるのは Notifier が作る pane.idle_report。
	n, err := webhook.New(webhook.Options{
		Config:    config.Webhook{URL: config.Secret(srv.URL), MaxAttempts: 1, RetryInterval: time.Second, Timeout: 5 * time.Second},
		ReportDir: g.Dir, StatePath: filepath.Join(t.TempDir(), "webhook-state.json"), Version: "test",
		Logger: slog.New(slog.DiscardHandler),
		Hold: func(snap *pane.Snapshot, p *pane.PaneState, r webhook.HeldRound) bool {
			return g.HoldsIdleReport(snap, p, queue.HeldReport{IdleSince: r.IdleSince, ReportPath: r.ReportPath, Summary: r.Summary})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	wait := n.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	g.n = n
	return g
}

// see は受理から at 後に T1 を state にして、Notifier（webhook）と自動クローズの順で 1 回ずつ見る（serve の snapshotFan と同じ順）。
func (g *renotifyRig) see(t *testing.T, at time.Duration, state agent.State) {
	t.Helper()
	g.SetState(at, state)
	g.n.Observe(g.Reg.Get())
	g.Pass(t)
}

func (g *renotifyRig) delivered(t *testing.T, want int) []webhook.Payload {
	t.Helper()
	testutil.Eventually(t, "pane.idle_report が届く", func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return len(g.posts) >= want
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]webhook.Payload(nil), g.posts...)
}

func (g *renotifyRig) postCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.posts)
}

// 1 件目を自動クローズが「閉じない」（状態: 判断待ち）と決めて出したあと、omp が作業を続けて最終報告を書き直し、また idle になったら、
// 2 件目（新しい event_id・今の要点）が 1 回だけ届く。1 件目は Closer が出し（受け手の件にならない Closer の偽の sink）、2 件目は Notifier が出す。
func TestSecondIdleReportAfterAutoCloseKeptFirst(t *testing.T) {
	g := newRenotifyRig(t)
	g.see(t, 0, agent.StateWorking)
	g.WriteReportBody(t, pendingReportBody, g.Accepted.Add(closerig.ReportAt))
	g.see(t, closerig.FinishedAt, agent.StateIdle)
	g.see(t, closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	first := g.Sink.IdleReports()
	if len(first) != 1 || first[0].Closed || first[0].CloseReason != queue.CloseStatusPending {
		t.Fatalf("1 件目 = %+v", first)
	}
	if g.postCount() != 0 {
		t.Fatalf("自動クローズの対象のペインで Notifier も出した: %d 件", g.postCount())
	}

	later := closerig.FinishedAt + 10*time.Minute
	g.see(t, later, agent.StateWorking)
	g.see(t, later+time.Minute, agent.StateWorking)
	g.WriteReportBody(t, closerig.DoneReport, g.Accepted.Add(later+2*time.Minute)) // 要点の状態が完了に変わる（サイズも変わる）
	g.see(t, later+3*time.Minute, agent.StateIdle)
	g.see(t, later+3*time.Minute+10*time.Second, agent.StateIdle)

	posts := g.delivered(t, 1)
	if len(posts) != 1 || posts[0].Status != reportsummary.StatusDone || posts[0].EventID == "" || posts[0].PaneID != "%1" {
		t.Fatalf("2 件目 = %+v", posts)
	}
	g.see(t, later+4*time.Minute, agent.StateIdle) // 同じ回では重ねて出さない
	if g.postCount() != 1 || len(g.Sink.IdleReports()) != 1 {
		t.Fatalf("重ねて出した: Notifier %d 件・Closer %d 件", g.postCount(), len(g.Sink.IdleReports()))
	}
}

// 1 件目が保留の上限（wait_timeout。ジョブ行が残って決まらない）で出たあと、omp が作業に戻って最終報告を書き直し、また idle になっても、
// 2 件目が 1 回だけ届く（保留していた回の通知は Closer が出したので、次の回を Notifier が出し直す）。
func TestSecondIdleReportAfterWaitTimeoutFirst(t *testing.T) {
	g := newRenotifyRig(t)
	g.Probe.SetJobs(true)
	g.see(t, 0, agent.StateWorking)
	g.WriteReportBody(t, closerig.DoneReport, g.Accepted.Add(closerig.ReportAt))
	g.see(t, closerig.FinishedAt, agent.StateIdle)
	g.see(t, closerig.FinishedAt+queue.IdleConfirm, agent.StateIdle)
	g.see(t, closerig.FinishedAt+queue.DefaultHoldLimit, agent.StateIdle)
	first := g.Sink.IdleReports()
	if len(first) != 1 || first[0].CloseReason != queue.CloseWaitTimeout {
		t.Fatalf("1 件目 = %+v", first)
	}

	later := closerig.FinishedAt + queue.DefaultHoldLimit + 10*time.Minute
	g.see(t, later, agent.StateWorking)
	g.see(t, later+time.Minute, agent.StateWorking)
	g.WriteReportBody(t, closerig.DoneReport+"追記\n", g.Accepted.Add(later+2*time.Minute))
	g.see(t, later+3*time.Minute, agent.StateIdle)
	g.see(t, later+3*time.Minute+10*time.Second, agent.StateIdle)

	if posts := g.delivered(t, 1); len(posts) != 1 {
		t.Fatalf("2 件目 = %+v", posts)
	}
}
