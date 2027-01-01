package desttests

import (
	"context"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

// Issue #262: 通知先ごとのトークン（token）。ヘッダーの形は [webhook] token と同じ（Authorization: Bearer <token>）。

const (
	tokA  = "TOK-DEST-A-7f3c9e"
	tokA2 = "TOK-DEST-A-ROTATED-51d2"
)

func (g *rig) setToken(id, token string) {
	g.t.Helper()
	if _, err := g.store.Update(context.Background(), id, nil, &token); err != nil {
		g.t.Fatal(err)
	}
}

// token を持つ通知先への通知には Authorization が付き、持たない通知先には付かない（[webhook] のトークンも付かない）。
// 変更・消去は再起動なしで次の送信から効く。
func TestDestinationTokenSetsAuthorizationHeader(t *testing.T) {
	g := newRig(t, true)
	g.setToken(g.idA, tokA)
	sink := queuehook.New(g.n, nil)

	sink.Started(event(queueID("a"), g.idA))
	sink.Started(event(queueID("b"), g.idB))
	g.flush()
	if got := g.a.received()[0].header.Get("Authorization"); got != "Bearer "+tokA {
		t.Errorf("Authorization = %q", got)
	}
	if h := g.b.received()[0].header; len(h.Values("Authorization")) != 0 || h.Get("X-Swarm-Console-Signature") != "" {
		t.Errorf("token の無い通知先のヘッダー = %v", h)
	}

	g.setToken(g.idA, tokA2)
	sink.Started(event(queueID("c"), g.idA))
	g.flush()
	if got := g.a.received()[1].header.Get("Authorization"); got != "Bearer "+tokA2 {
		t.Errorf("変更後の Authorization = %q", got)
	}

	g.setToken(g.idA, "")
	sink.Started(event(queueID("d"), g.idA))
	g.flush()
	if h := g.a.received()[2].header; len(h.Values("Authorization")) != 0 {
		t.Errorf("消したのに Authorization が付いている: %v", h)
	}
}

// 送れたときも送れなかったときも、token の値はログ・台帳に出ない。
func TestDestinationTokenNeverInLogsOrLedger(t *testing.T) {
	g := newRig(t, true)
	g.setToken(g.idA, tokA)
	sink := queuehook.New(g.n, nil)
	sink.Started(event(queueID("e"), g.idA)) // 送れる
	g.flush()

	g.a.fail.Store(true)
	sink.Started(event(queueID("f"), g.idA)) // 500 が続いて諦める
	g.flush()
	logs := g.logs.String()
	if !strings.Contains(logs, logLine) {
		t.Fatalf("送れなかったログが無い:\n%s", logs)
	}
	for name, text := range map[string]string{"ログ": logs, "台帳": g.ledger()} {
		if strings.Contains(text, tokA) {
			t.Errorf("token の値が%sに出ている:\n%s", name, text)
		}
	}
}
