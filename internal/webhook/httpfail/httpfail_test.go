package httpfail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"syscall"
	"testing"
	"time"
)

func client(timeout time.Duration) *http.Client { return &http.Client{Timeout: timeout} }

// 再送して意味がある失敗だけ true。リクエストを作れない（Request）・設定の誤り（404・302）は再送しない。
func TestRetryable(t *testing.T) {
	for _, c := range []struct {
		status int
		reason string
		want   bool
	}{
		{http.StatusRequestTimeout, Status, true},
		{http.StatusTooEarly, Status, true},
		{http.StatusTooManyRequests, Status, true},
		{http.StatusInternalServerError, Status, true},
		{http.StatusServiceUnavailable, Status, true},
		{http.StatusNotFound, Status, false},
		{http.StatusUnauthorized, Status, false},
		{http.StatusFound, Status, false},
		{0, Connect, true},
		{0, DNS, true},
		{0, Timeout, true},
		{0, TLS, true},
		{0, Request, false},
		{0, Canceled, false},
		{0, "unknown", false},
	} {
		if got := Retryable(c.status, c.reason); got != c.want {
			t.Errorf("Retryable(%d, %q) = %v, want %v", c.status, c.reason, got, c.want)
		}
	}
}

// get は client で url に GET して、通信のエラーを返す（応答は見ない）。
func get(t *testing.T, client *http.Client, url string) error {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	return err
}

// classify は、実際の通信の失敗を URL・ホスト名を含まない固定の理由にする。
func TestClassify(t *testing.T) {
	t.Run("TLS（信頼できない証明書）", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer srv.Close()
		if got := Classify(get(t, client(5*time.Second), srv.URL)); got != TLS { // 既定の信頼先に、テスト用の証明書は無い
			t.Errorf("classify = %q, want %q", got, TLS)
		}
	})
	t.Run("タイムアウト", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })) // クライアントが切るまで返さない
		defer srv.Close()
		if got := Classify(get(t, client(100*time.Millisecond), srv.URL)); got != Timeout {
			t.Errorf("classify = %q, want %q", got, Timeout)
		}
	})
	t.Run("接続できない", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := srv.URL
		srv.Close()
		if got := Classify(get(t, client(5*time.Second), url)); got != Connect {
			t.Errorf("classify = %q, want %q", got, Connect)
		}
	})
	t.Run("名前解決", func(t *testing.T) {
		// 実際の名前解決は環境によって結果が違うので、エラーを組み立てて確かめる。
		err := &url.Error{Op: "Post", URL: "https://swarm-console-test.invalid/", Err: &net.DNSError{Err: "no such host", Name: "swarm-console-test.invalid", IsNotFound: true}}
		if got := Classify(err); got != DNS {
			t.Errorf("classify = %q, want %q", got, DNS)
		}
	})
	t.Run("取り消し", func(t *testing.T) {
		if got := Classify(fmt.Errorf("x: %w", context.Canceled)); got != Canceled {
			t.Errorf("canceled: %q", got)
		}
		if got := Classify(context.DeadlineExceeded); got != Timeout {
			t.Errorf("deadline: %q", got)
		}
	})
}

// 応答なしで切れた（EOF）・接続のリセット・分類できない通信の失敗は、一時的な失敗として扱う（Connect。再送する）。
func TestClassifyTransportFailuresAreRetryable(t *testing.T) {
	for name, err := range map[string]error{
		"EOF":                   &url.Error{Op: "Post", URL: "https://x/", Err: io.EOF},
		"ErrUnexpectedEOF":      io.ErrUnexpectedEOF,
		"ECONNRESET(OpError)":   &url.Error{Op: "Post", URL: "https://x/", Err: &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}},
		"ECONNRESET(url.Error)": &url.Error{Op: "Post", URL: "https://x/", Err: syscall.ECONNRESET},
		"分類できない":                errors.New("unsupported protocol scheme"),
	} {
		got := Classify(err)
		if got != Connect || !Retryable(0, got) {
			t.Errorf("%s: classify = %q（retryable=%v）, want %q で再送する", name, got, Retryable(0, got), Connect)
		}
	}
}
