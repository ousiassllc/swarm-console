// Package desttests は通知先のマスター（SQLite）を使う webhook の送り先の振り分け（Issue #195）のテスト。公開の API（New・Observe・Start・Enqueue）だけで動かす。
// 受け手はテスト内の httptest サーバーだけ（外の URL には送らない）。
package desttests

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// 受け手の秘密の値。[webhook]（デフォルト）の署名の鍵・トークンが、通知先の受け手に付いてはいけない。
const (
	defSecret = "KEY-DEF-0000"
	defToken  = "TOK-DEF-0000"
)

type hit struct {
	header http.Header
	body   []byte
}

type receiver struct {
	srv  *httptest.Server
	mu   sync.Mutex
	hits []hit
	fail atomic.Bool // true なら 500 を返す（送れなかったときのログを見る）
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.hits = append(r.hits, hit{req.Header.Clone(), body})
		r.mu.Unlock()
		if r.fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *receiver) received() []hit {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]hit(nil), r.hits...)
}

// rig は通知先 A・B を登録したマスターと、デフォルトの受け手と、Notifier。
type rig struct {
	t        *testing.T
	n        *webhook.Notifier
	store    *destination.Store
	def      *receiver
	a, b     *receiver
	idA, idB string
	dir      string
	logs     *testutil.LockedBuffer
	at       time.Time
	note     *notes.Summary // ペインに付けるメモ
}

// newRig は Notifier を作って Start する。withDefault が false なら [webhook] は無い（再送の既定だけ）。
func newRig(t *testing.T, withDefault bool) *rig {
	t.Helper()
	g := &rig{t: t, dir: t.TempDir(), logs: &testutil.LockedBuffer{}, def: newReceiver(t), a: newReceiver(t), b: newReceiver(t), at: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)}
	store, err := destination.Open(filepath.Join(g.dir, "swarm-console.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	g.store = store
	add := func(name string, r *receiver) string {
		d, err := store.Add(context.Background(), name, r.srv.URL+"/hook", "", "")
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	g.idA, g.idB = add("bot-a", g.a), add("bot-b", g.b)
	cfg := config.Webhook{MaxAttempts: 2, RetryInterval: 30 * time.Second, Timeout: 5 * time.Second}
	if withDefault {
		cfg.URL, cfg.Secret, cfg.Token = config.Secret(g.def.srv.URL+"/def"), defSecret, defToken
	}
	n, err := webhook.New(webhook.Options{
		Config: cfg, Destinations: store, ReportDir: filepath.Join(g.dir, "reports"), StatePath: filepath.Join(g.dir, "webhook-state.json"), Version: "test",
		Logger: slog.New(slog.NewJSONHandler(g.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Sleep:  func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	})
	if err != nil {
		t.Fatal(err)
	}
	g.n = n
	ctx, cancel := context.WithCancel(context.Background())
	wait := n.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	return g
}

func (g *rig) ledger() string {
	b, err := os.ReadFile(filepath.Join(g.dir, "webhook-state.json"))
	if err != nil {
		return ""
	}
	return string(b)
}

// flush は outbox が空になる（送り終えた・諦めた）まで待つ。
func (g *rig) flush() {
	g.t.Helper()
	testutil.Eventually(g.t, "送信が終わる", func() bool { return bytes.Contains([]byte(g.ledger()), []byte(`"outbox":{}`)) })
}

func (g *rig) counts() (def, a, b int) {
	return len(g.def.received()), len(g.a.received()), len(g.b.received())
}

// snap は 5 秒進めて、セッション 0 のペイン（%3・T2）が state のスナップショットを渡す。
func (g *rig) snap(state agent.State) {
	g.t.Helper()
	g.at = g.at.Add(5 * time.Second)
	p := pane.PaneState{ID: "%3", Session: "0", Pos: "T2", Local: "T2", GlobalPos: "0:T2", State: state, Title: "title", Activity: "Asking a question", Note: g.note}
	g.n.Observe(&pane.Snapshot{At: g.at, Panes: []pane.PaneState{p}, ServerStart: "100"})
}

// writeReport はセッション 0・T2 の最終報告を（中身を変えて）書く。
func (g *rig) writeReport() {
	g.t.Helper()
	dir := filepath.Join(g.dir, "reports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0_T2.md"), []byte("done "+g.at.String()+"\n"), 0o600); err != nil {
		g.t.Fatal(err)
	}
}
