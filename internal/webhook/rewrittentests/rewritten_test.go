// Package rewrittentests は、送ったあと idle のまま最終報告が書き直されたときの pane.idle_report の再送（FR-STATE-2。Issue #191）のテスト。
// 受け手は httptest、最終報告は一時ディレクトリの本物のファイル。公開の API（New・Observe・Start）だけで動かす。
package rewrittentests

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

type rig struct {
	t     *testing.T
	n     *webhook.Notifier
	dir   string
	logs  *testutil.LockedBuffer
	at    time.Time
	mu    sync.Mutex
	posts []webhook.Payload
}

// newRig は 1 つのペイン（セッション 0・T2・%3）を working→idle にして最終報告を書き、1 件目を送った rig を返す。
func newRig(t *testing.T) *rig {
	t.Helper()
	g := &rig{t: t, dir: t.TempDir(), logs: &testutil.LockedBuffer{}, at: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var pl webhook.Payload
		_ = json.Unmarshal(body, &pl)
		g.mu.Lock()
		g.posts = append(g.posts, pl)
		g.mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	n, err := webhook.New(webhook.Options{
		Config:    config.Webhook{URL: config.Secret(srv.URL), MaxAttempts: 1, RetryInterval: time.Second, Timeout: 5 * time.Second},
		ReportDir: filepath.Join(g.dir, "reports"), StatePath: filepath.Join(g.dir, "state.json"), Version: "test",
		Logger: slog.New(slog.NewJSONHandler(g.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	wait := n.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	g.n = n
	g.see(agent.StateWorking)
	g.write("one\n")
	g.see(agent.StateIdle)
	if got := g.sent(); got != 1 {
		t.Fatalf("1 件目 = %d 回", got)
	}
	return g
}

func (g *rig) write(body string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Join(g.dir, "reports"), 0o700); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.dir, "reports", "0_T2.md"), []byte(body), 0o600); err != nil {
		g.t.Fatal(err)
	}
}

// see は 5 秒進めて state のスナップショットを渡し、始まった送信が終わる（台帳の outbox が空になる）まで待つ。
func (g *rig) see(state agent.State) {
	g.t.Helper()
	g.at = g.at.Add(5 * time.Second)
	g.n.Observe(&pane.Snapshot{At: g.at, ServerStart: "100", Panes: []pane.PaneState{{
		ID: "%3", Session: "0", Pos: "T2", Local: "T2", GlobalPos: "0:T2", State: state,
	}}})
	testutil.Eventually(g.t, "送信が終わる", func() bool {
		b, err := os.ReadFile(filepath.Join(g.dir, "state.json"))
		return err == nil && strings.Contains(string(b), `"outbox":{}`)
	})
}

func (g *rig) idle(n int) {
	g.t.Helper()
	for range n {
		g.see(agent.StateIdle)
	}
}

func (g *rig) sent() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.posts)
}

// working を見ないまま idle のまま書き直され、15 秒（5 秒おきの 4 回目）変わらなければ、新しい event_id で 1 回だけ送る。
func TestRewrittenWhileIdlePostsOnceAfterSettle(t *testing.T) {
	g := newRig(t)
	g.write("one, rewritten and longer\n")
	g.idle(3) // 更新を見た時点・5 秒後・10 秒後
	if got := g.sent(); got != 1 {
		t.Fatalf("15 秒の前に送りました: POST = %d 回", got)
	}
	g.idle(1)
	if got := g.sent(); got != 2 || g.posts[0].EventID == g.posts[1].EventID || g.posts[1].PaneID != "%3" {
		t.Fatalf("POST = %d 回, 2 件目 = %+v\n%s", got, g.posts, g.logs.String())
	}
	g.idle(6)
	if got := g.sent(); got != 2 {
		t.Fatalf("同じ書き直しで重ねて送りました: POST = %d 回", got)
	}
	g.write("one, rewritten again and even longer\n") // 基準は 2 件目を作ったときの最終報告
	g.idle(4)
	if got := g.sent(); got != 3 {
		t.Fatalf("2 回目の書き直し: POST = %d 回, want 3", got)
	}
	for _, want := range []string{`"kind":"rewrite"`, "書き込みが止まるのを待ちます", `"report_size"`, `"report_mtime"`, "回を始めました"} {
		if !strings.Contains(g.logs.String(), want) {
			t.Errorf("journal に %q がありません:\n%s", want, g.logs.String())
		}
	}
	if strings.Contains(g.logs.String(), g.dir) {
		t.Errorf("ログに最終報告のパスが出ています:\n%s", g.logs.String())
	}
}

// 書き直されていなければ、idle が何分続いても送らない。
func TestIdleWithoutRewriteNeverPostsSecond(t *testing.T) {
	g := newRig(t)
	g.idle(30)
	if got := g.sent(); got != 1 {
		t.Fatalf("書き直していないのに送りました: POST = %d 回", got)
	}
}

// 更新の直後でまだ書き込み中（見るたびに最終報告が変わる）間は送らない。書き込みが止まって 15 秒たったら 1 回だけ送る。
func TestRewriteStillBeingWrittenIsNotPosted(t *testing.T) {
	g := newRig(t)
	body := "one"
	for range 6 {
		body += ", more"
		g.write(body + "\n")
		g.see(agent.StateIdle)
	}
	g.idle(2) // 書き込みが止まってから 10 秒
	if got := g.sent(); got != 1 {
		t.Fatalf("書き込み中・止まって 15 秒の前に送りました: POST = %d 回", got)
	}
	g.idle(1)
	if got := g.sent(); got != 2 {
		t.Fatalf("書き込みが止まって 15 秒たっても送りません: POST = %d 回\n%s", got, g.logs.String())
	}
}

// idle が途切れたら数え直す。working に戻ったら、書き直しではなく次の回（working→idle）として扱う。
func TestRewriteWaitRestartsWhenIdleBreaks(t *testing.T) {
	g := newRig(t)
	g.write("one, rewritten and longer\n")
	g.idle(3)
	g.see(agent.StateUnknown)
	g.idle(3) // 数え直し：更新を見た時点・5 秒後・10 秒後
	if got := g.sent(); got != 1 {
		t.Fatalf("idle が途切れたのに数え直さず送りました: POST = %d 回", got)
	}
	g.idle(1)
	if got := g.sent(); got != 2 {
		t.Fatalf("POST = %d 回, want 2", got)
	}

	h := newRig(t)
	h.write("one, rewritten and longer\n")
	h.idle(3)
	h.see(agent.StateWorking) // 作業に戻った。待ちは捨て、次の回の idle で 1 件だけ送る
	h.idle(6)
	if got := h.sent(); got != 2 {
		t.Fatalf("working を見たあとの回: POST = %d 回, want 2\n%s", got, h.logs.String())
	}
}
