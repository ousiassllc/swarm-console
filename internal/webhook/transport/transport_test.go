package transport

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/webhook/httpfail"
)

const (
	testKey   = "SIGSECRET-9a7d"
	testToken = "TOKSECRET-5f1c" //nolint:gosec // テスト用のダミー値
)

// hit は受け手が受けた POST 1 回分。
type hit struct {
	header http.Header
	body   []byte
}

// receiver は POST を記録する受け手。intercept が true を返したら、それ以上は応答しない。
type receiver struct {
	srv       *httptest.Server
	mu        sync.Mutex
	hits      []hit
	intercept func(w http.ResponseWriter, r *http.Request) bool
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.hits = append(r.hits, hit{req.Header.Clone(), body})
		intercept := r.intercept
		r.mu.Unlock()
		if intercept != nil && intercept(w, req) {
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

func (r *receiver) cfg() config.Webhook {
	return config.Webhook{URL: config.Secret(r.srv.URL + "/hook"), Secret: testKey, Token: testToken, MaxAttempts: 3, RetryInterval: 30 * time.Second, Timeout: 5 * time.Second}
}

// 応答なしで接続を切られた（EOF）ときは、接続の失敗（Connect）として再送でき、次の 1 回で届く。ちょうど 2 回の POST。
func TestPostEOFWithoutResponseIsRetryableAndNextPostDelivers(t *testing.T) {
	r := newReceiver(t)
	var calls atomic.Int32
	r.mu.Lock()
	r.intercept = func(w http.ResponseWriter, _ *http.Request) bool {
		if calls.Add(1) > 1 {
			return false
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
		return true
	}
	r.mu.Unlock()
	body := []byte(`{"event":"x"}`)
	status, reason := Post(context.Background(), nil, "test", r.cfg(), "ev-1", body)
	if status != 0 || reason != httpfail.Connect || !httpfail.Retryable(status, reason) {
		t.Fatalf("1 回目 = (%d, %q, retryable=%v), want (0, %q, true)", status, reason, httpfail.Retryable(status, reason), httpfail.Connect)
	}
	if status, reason = Post(context.Background(), nil, "test", r.cfg(), "ev-1", body); status != http.StatusNoContent || reason != "" {
		t.Fatalf("2 回目 = (%d, %q), want (204, \"\")", status, reason)
	}
	if got := len(r.received()); got != 2 {
		t.Fatalf("POST = %d 回, want 2", got)
	}
}

// リクエストを作れない（URL の誤り）だけは、通信せず、再送もしない（Request）。
func TestPostUnbuildableRequestIsNotRetried(t *testing.T) {
	cfg := config.Webhook{URL: config.Secret("https://bad host/\x7f"), Timeout: time.Second}
	status, reason := Post(context.Background(), nil, "test", cfg, "ev-1", []byte("{}"))
	if status != 0 || reason != httpfail.Request || httpfail.Retryable(status, reason) {
		t.Fatalf("Post = (%d, %q, retryable=%v), want (0, %q, false)", status, reason, httpfail.Retryable(status, reason), httpfail.Request)
	}
}

// 署名・認証・event_id・User-Agent のヘッダーが付く。署名は本文の HMAC-SHA256。鍵・トークンが無ければ付けない。
func TestPostSetsHeaders(t *testing.T) {
	r := newReceiver(t)
	body := []byte(`{"event":"x"}`)
	if status, reason := Post(context.Background(), nil, "1.2.3", r.cfg(), "ev-9", body); status != http.StatusNoContent || reason != "" {
		t.Fatalf("Post = (%d, %q)", status, reason)
	}
	mac := hmac.New(sha256.New, []byte(testKey))
	mac.Write(body)
	h := r.received()[0].header
	if h.Get(HeaderSignature) != "sha256="+hex.EncodeToString(mac.Sum(nil)) || h.Get(HeaderEventID) != "ev-9" ||
		h.Get("Authorization") != "Bearer "+testToken || h.Get("User-Agent") != "swarm-console/1.2.3" || h.Get("Content-Type") != "application/json" {
		t.Errorf("ヘッダー = %v", h)
	}
	cfg := r.cfg()
	cfg.Secret, cfg.Token = "", ""
	Post(context.Background(), nil, "1.2.3", cfg, "ev-9", body)
	if h := r.received()[1].header; h.Get(HeaderSignature) != "" || h.Get("Authorization") != "" {
		t.Errorf("鍵・トークンが無いのに付いている: %v", h)
	}
}

// 408・5xx は再送でき、404 は再送しない。リダイレクトは追わず（302 のまま返す）、Authorization を別の宛先へ送らない。
func TestPostStatusAndNoRedirect(t *testing.T) {
	r := newReceiver(t)
	other := newReceiver(t)
	for _, c := range []struct {
		code  int
		retry bool
	}{{http.StatusRequestTimeout, true}, {http.StatusInternalServerError, true}, {http.StatusNotFound, false}, {http.StatusFound, false}} {
		r.mu.Lock()
		r.intercept = func(w http.ResponseWriter, _ *http.Request) bool {
			if c.code == http.StatusFound {
				w.Header().Set("Location", other.srv.URL)
			}
			w.WriteHeader(c.code)
			return true
		}
		r.mu.Unlock()
		status, reason := Post(context.Background(), nil, "test", r.cfg(), "ev-1", []byte("{}"))
		if status != c.code || reason != httpfail.Status || httpfail.Retryable(status, reason) != c.retry {
			t.Errorf("%d: Post = (%d, %q, retryable=%v), want retryable=%v", c.code, status, reason, httpfail.Retryable(status, reason), c.retry)
		}
	}
	if got := len(other.received()); got != 0 {
		t.Errorf("リダイレクト先に %d 回送っています", got)
	}
}

// 再送の間隔は RetryInterval から倍々で、上限は config.MaxWebhookRetryInterval。
func TestRetryDelayDoublesUpToLimit(t *testing.T) {
	base := 30 * time.Second
	for attempt, want := range map[int]time.Duration{1: base, 2: 2 * base, 3: 4 * base, 100: config.MaxWebhookRetryInterval} {
		if got := RetryDelay(base, attempt); got != want {
			t.Errorf("RetryDelay(%v, %d) = %v, want %v", base, attempt, got, want)
		}
	}
	if got := RetryDelay(config.MaxWebhookRetryInterval, 5); got != config.MaxWebhookRetryInterval {
		t.Errorf("上限を超えています: %v", got)
	}
}
