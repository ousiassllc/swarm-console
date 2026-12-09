package webhook

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
)

// 応答なしで接続を切られた（EOF）ときは再送し、次の試行で届く。ちょうど 2 回の POST。
func TestEOFWithoutResponseIsRetriedAndDelivered(t *testing.T) {
	h := newHarness(t)
	var calls atomic.Int32
	h.mu.Lock()
	h.intercept = func(w http.ResponseWriter, _ *http.Request) bool {
		if calls.Add(1) > 1 {
			return false
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
		return true
	}
	h.mu.Unlock()
	h.setStatus(http.StatusNoContent)
	h.start()
	h.idleWithReport()
	if got := len(h.received()); got != 2 {
		t.Fatalf("POST = %d 回, want 2", got)
	}
	logs := h.logs.String()
	if !strings.Contains(logs, "webhook を送りました") || strings.Contains(logs, `"level":"ERROR"`) {
		t.Errorf("届いたはずです:\n%s", logs)
	}
	if !strings.Contains(logs, `"reason":"connect"`) || len(h.n.outbox) != 0 {
		t.Errorf("1 回目の失敗の理由・outbox が違います: outbox=%d\n%s", len(h.n.outbox), logs)
	}
}

// リクエストを作れない（URL の誤り）だけは、再送せずに諦める（reasonRequest）。
func TestUnbuildableRequestIsNotRetried(t *testing.T) {
	h := newHarness(t)
	h.cfg.URL = config.Secret("https://bad host/\x7f")
	h.start()
	h.idleWithReport()
	if len(h.received()) != 0 || len(h.sleeps()) != 0 {
		t.Fatalf("POST = %d 回, 待ち = %d 回, want 0・0", len(h.received()), len(h.sleeps()))
	}
	if logs := h.logs.String(); !strings.Contains(logs, `"reason":"request"`) || !strings.Contains(logs, `"attempts":1`) {
		t.Errorf("理由・回数がログにありません:\n%s", logs)
	}
}

// Notifier を fmt・slog に渡しても、設定（URL・鍵・トークン）は出ない。
func TestNotifierPrintsNoConfig(t *testing.T) {
	h := newHarness(t)
	h.build()
	var logs strings.Builder
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("notifier", "n", h.n)
	out := fmt.Sprintf("%v|%+v|%s|%#v\n%s", h.n, h.n, h.n, h.n, logs.String())
	for _, secret := range []string{secretToken, secretKey, secretPath, strings.TrimPrefix(h.srv.URL, "http://")} {
		if strings.Contains(out, secret) {
			t.Errorf("%q が出ています:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "webhook.Notifier") {
		t.Errorf("固定の文がありません:\n%s", out)
	}
}
