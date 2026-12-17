// Package httpfail は webhook の通信の失敗を、URL・ホスト名を含まない固定の理由にし、再送して意味があるかを決める。
package httpfail

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
)

// 失敗の理由。固定の短い語だけをログに出す。
const (
	Status   = "http_status"
	Timeout  = "timeout"
	Canceled = "canceled"
	TLS      = "tls"
	DNS      = "dns"
	Connect  = "connect"
	Request  = "request" // リクエストを作れなかった（URL の誤りなど）
)

// Retryable は再送して意味がある失敗か。通信の失敗（接続・名前解決・TLS・タイムアウト・応答なしで切れた）と、
// 応答の 408・425・429・5xx は再送する。そのほかの 4xx・3xx（リダイレクトは追わない）と、リクエストを作れない失敗
// （Request。URL の誤りなど）は、設定の誤りなので再送しない。
func Retryable(status int, reason string) bool {
	switch reason {
	case Connect, DNS, Timeout, TLS:
		return true
	case Status:
		switch status {
		case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
			return true
		}
		return status >= 500
	}
	return false
}

// Classify は client.Do のエラーを、URL・ホスト名を含まない固定の理由にする。取り消し・タイムアウト・TLS・名前解決・
// 接続のほか、分類できない通信の失敗（EOF・接続のリセットなど）も Connect にして再送する
// （リクエストを作れない失敗だけが Request で、それは transport.Post が直接返す）。
func Classify(err error) string {
	var certErr *tls.CertificateVerificationError
	var dnsErr *net.DNSError
	var opErr *net.OpError
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return Timeout
	case errors.As(err, &certErr):
		return TLS
	case errors.As(err, &dnsErr):
		return DNS
	case errors.As(err, &netErr) && netErr.Timeout():
		return Timeout
	case errors.As(err, &opErr):
		return Connect
	}
	return Connect
}
