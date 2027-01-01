// Package hookrig は internal/webhook/webhooktests の土台（テスト内の受け手と、本物のファイルを使う Notifier）。
package hookrig

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// Issue #95: セッションごとの送り先。受け手はテスト内の httptest サーバーだけ（外の URL には送らない）。
// 公開の API（New・Observe・Start）だけで動かし、最終報告は一時ディレクトリの本物のファイルで作る。

// Hit は受け手に届いた 1 回の POST。
type Hit struct {
	Header http.Header
	Body   []byte
}

// Receiver は 1 つの受け手。secret・token はこの受け手に付くはずの署名の鍵・トークン（URL の経路にも入れる）。
type Receiver struct {
	Srv    *httptest.Server
	secret string
	Token  string
	mu     sync.Mutex
	hits   []Hit
	status int
}

// NewReceiver は受け手を起動する。
func NewReceiver(t *testing.T, secret, token string) *Receiver {
	t.Helper()
	r := &Receiver{secret: secret, Token: token, status: http.StatusOK}
	r.Srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.hits = append(r.hits, Hit{req.Header.Clone(), body})
		code := r.status
		r.mu.Unlock()
		w.WriteHeader(code)
	}))
	t.Cleanup(r.Srv.Close)
	return r
}

// Received は届いた POST。
func (r *Receiver) Received() []Hit {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Hit(nil), r.hits...)
}

// SetStatus は以後の応答のステータス。
func (r *Receiver) SetStatus(code int) {
	r.mu.Lock()
	r.status = code
	r.mu.Unlock()
}

// Target はこの受け手を指す送り先。
func (r *Receiver) Target(maxAttempts int) config.Webhook {
	return config.Webhook{
		URL: config.Secret(r.Srv.URL + "/" + r.secret), Secret: config.Secret(r.secret), Token: config.Secret(r.Token),
		MaxAttempts: maxAttempts, RetryInterval: 30 * time.Second, Timeout: 5 * time.Second,
	}
}

// Secrets はログ・台帳に出てはいけない値。
func (r *Receiver) Secrets() []string {
	return []string{r.secret, r.Token, strings.TrimPrefix(r.Srv.URL, "http://")}
}

// Rig は Notifier と、その台帳・ログ・最終報告の置き場。
type Rig struct {
	T      *testing.T
	N      *webhook.Notifier
	Dir    string
	State  string
	logs   *testutil.LockedBuffer
	At     time.Time
	Cancel context.CancelFunc
	Wait   func()
	Un     *pane.Unaccepted                                              // Notifier に渡す受理の記録（nil なら渡さない）
	Sleep  func(ctx context.Context, d time.Duration) error              // 再送の待ち。nil なら noSleep
	Hold   func(*pane.Snapshot, *pane.PaneState, webhook.HeldRound) bool // Notifier の Hold（自動クローズの対象）。nil なら渡さない
}

var noSleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }

// BareRig は Notifier をまだ作らない rig（台帳を先に置きたいテスト用）。
func BareRig(t *testing.T) *Rig {
	t.Helper()
	g := &Rig{T: t, Dir: t.TempDir(), logs: &testutil.LockedBuffer{}, At: time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)}
	g.State = filepath.Join(g.Dir, "webhook-state.json")
	return g
}

// NewRig は cfg の送り先で Start 済みの Rig。
func NewRig(t *testing.T, cfg config.Webhook) *Rig {
	t.Helper()
	g := BareRig(t)
	g.Build(cfg)
	return g
}

// Build は台帳から Notifier を作って Start する（再起動の再現にも使う）。
func (g *Rig) Build(cfg config.Webhook) {
	g.T.Helper()
	sleep := noSleep
	if g.Sleep != nil {
		sleep = g.Sleep
	}
	n, err := webhook.New(webhook.Options{
		Config: cfg, ReportDir: filepath.Join(g.Dir, "reports"), StatePath: g.State, Version: "test",
		Logger: slog.New(slog.NewJSONHandler(g.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Sleep:  sleep, Unaccepted: g.Un, Hold: g.Hold,
	})
	if err != nil {
		g.T.Fatal(err)
	}
	g.N = n
	ctx, cancel := context.WithCancel(context.Background())
	g.Cancel, g.Wait = cancel, n.Start(ctx)
	g.T.Cleanup(func() { cancel(); g.Wait() })
}

// LogText は Notifier のログ。
func (g *Rig) LogText() string { return g.logs.String() }

// Ledger は台帳の中身（無ければ空）。
func (g *Rig) Ledger() string {
	b, err := os.ReadFile(g.State)
	if err != nil {
		return ""
	}
	return string(b)
}

func (g *Rig) panes(state agent.State, sessions ...string) []pane.PaneState {
	var ps []pane.PaneState
	for i, s := range sessions {
		ps = append(ps, pane.PaneState{
			ID: "%" + string(rune('3'+i)), Session: s, Pos: "T2", Local: "T2", GlobalPos: s + ":T2", State: state,
			Note: &notes.Summary{From: "そら", Repo: "r", Items: []string{"a"}, Next: "n"},
		})
	}
	return ps
}

// Snap は 5 秒進めて、sessions のペインを state にしたスナップショットを渡す（送信は待たない）。
func (g *Rig) Snap(state agent.State, sessions ...string) {
	g.T.Helper()
	g.At = g.At.Add(5 * time.Second)
	g.N.Observe(&pane.Snapshot{At: g.At, Panes: g.panes(state, sessions...), ServerStart: "100"})
}

// IdleRound はセッションのペインを working にし、最終報告を書いて idle にする。送信が終わるまで待つ。
func (g *Rig) IdleRound(sessions ...string) {
	g.T.Helper()
	g.Snap(agent.StateWorking, sessions...)
	if err := os.MkdirAll(filepath.Join(g.Dir, "reports"), 0o700); err != nil {
		g.T.Fatal(err)
	}
	for _, s := range sessions {
		if err := os.WriteFile(filepath.Join(g.Dir, "reports", s+"_T2.md"), []byte("done\n"), 0o600); err != nil {
			g.T.Fatal(err)
		}
	}
	g.Snap(agent.StateIdle, sessions...)
	for range 5 { // idle のまま続けても、重ねて送られない
		g.Snap(agent.StateIdle, sessions...)
	}
	g.Drain()
}

// Drain は進行中の送信が終わるまで待つ（終了処理を呼び、同じ台帳で作り直す）。
func (g *Rig) Drain() {
	g.T.Helper()
	var last string
	defer func() {
		if g.T.Failed() {
			g.T.Logf("送信が終わりません:\n%s", last)
		}
	}()
	testutil.Eventually(g.T, "進行中の送信が終わる（台帳の outbox が空になる）", func() bool {
		last = g.Ledger()
		return strings.Contains(last, `"outbox":{}`)
	})
	g.Cancel()
	g.Wait()
}

// PayloadOf は POST の本文。
func PayloadOf(t *testing.T, h Hit) webhook.Payload {
	t.Helper()
	var pl webhook.Payload
	if err := json.Unmarshal(h.Body, &pl); err != nil {
		t.Fatal(err)
	}
	return pl
}

// AssertSigned は h が r の鍵で署名され、r のトークンが付いていることを確かめる。
func AssertSigned(t *testing.T, r *Receiver, h Hit) {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(r.secret))
	mac.Write(h.Body)
	if got, want := h.Header.Get("X-Swarm-Console-Signature"), "sha256="+hex.EncodeToString(mac.Sum(nil)); got != want {
		t.Error("署名がそのセッションの鍵と合いません")
	}
	if got := h.Header.Get("Authorization"); got != "Bearer "+r.Token {
		t.Error("Authorization がそのセッションのトークンと違います")
	}
}

// AssertNoSecrets は秘密の値（URL・鍵・トークン）が、ログにも台帳にも出ていないことを確かめる。
func (g *Rig) AssertNoSecrets(rs ...*Receiver) {
	g.T.Helper()
	out := g.LogText() + "\n" + g.Ledger()
	for _, r := range rs {
		for _, s := range r.Secrets() {
			if strings.Contains(out, s) {
				g.T.Errorf("%q が出ています:\n%s", s, out)
			}
		}
	}
}
