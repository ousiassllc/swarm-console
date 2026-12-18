// Package transport は webhook の POST 1 回分（署名・認証ヘッダー・失敗の分類）と、再送の間隔を持つ。
// 失敗の理由は固定の短い語（httpfail）だけで返し、URL・ホスト名・鍵・トークンはエラー文にもログにも出さない。
package transport

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"time"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/webhook/httpfail"
)

// 署名・認証のヘッダー名。値はログに出さない。
const (
	HeaderSignature = "X-Swarm-Console-Signature" // sha256=<本文の HMAC-SHA256（hex）>
	HeaderEventID   = "X-Swarm-Console-Event-Id"
	maxDrainBytes   = 64 << 10
)

// newClient は設定した URL だけに送るクライアント。リダイレクトは追わない（Authorization を別の宛先へ送らないため）。
func newClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// RetryDelay は attempt 回目の失敗のあとの待ち。RetryInterval から倍々で、上限は config.MaxWebhookRetryInterval。
// 再起動後に続けるときも、送った回数から同じ値になる。
func RetryDelay(base time.Duration, attempt int) time.Duration {
	d := base
	for i := 1; i < attempt && d < config.MaxWebhookRetryInterval; i++ {
		d *= 2
	}
	return min(d, config.MaxWebhookRetryInterval)
}

// Post は 1 回送る。成功なら reason は ""。失敗の理由は固定の語（httpfail）で返し、err の文面は使わない。
// client が nil なら、cfg.Timeout のクライアントで送る（リダイレクトは追わない）。version は User-Agent に入れる。
func Post(ctx context.Context, client *http.Client, version string, cfg config.Webhook, id string, body []byte) (status int, reason string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL.Reveal(), bytes.NewReader(body))
	if err != nil {
		return 0, httpfail.Request
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "swarm-console/"+version)
	req.Header.Set(HeaderEventID, id)
	if cfg.Secret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.Secret.Reveal()))
		mac.Write(body)
		req.Header.Set(HeaderSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	if cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Token.Reveal())
	}
	if client == nil {
		client = newClient(cfg.Timeout) // Transport は共通（http.DefaultTransport）なので、接続は使い回される
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, httpfail.Classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, httpfail.Status
}
