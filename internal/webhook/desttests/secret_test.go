package desttests

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

// Issue #197: 通知先ごとの署名の鍵（secret）。署名の形は [webhook] secret と同じ
// （X-Swarm-Console-Signature: sha256=<本文の HMAC-SHA256（hex）>）。

const (
	keyA    = "KEY-DEST-A-7f3c9e"
	keyA2   = "KEY-DEST-A-ROTATED-51d2"
	logLine = "webhook を送れませんでした"
)

// verify は受け手の側の検証：鍵と本文から署名を作り直して、ヘッダーと一致するか。
func verify(h hit, key string) bool {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(h.body)
	return hmac.Equal([]byte(h.header.Get("X-Swarm-Console-Signature")), []byte("sha256="+hex.EncodeToString(mac.Sum(nil))))
}

// secret を持つ通知先への通知には、その鍵の署名が付き、受け手が検証できる。[webhook] の鍵・トークンは付かない。
// 鍵を更新すると、再起動なしで次の送信から新しい鍵で署名する（古い鍵では検証できない）。消すと署名なしに戻る。
func TestDestinationSecretSignsBody(t *testing.T) {
	g := newRig(t, true)
	if err := g.store.SetSecret(context.Background(), g.idA, keyA); err != nil {
		t.Fatal(err)
	}
	sink := queuehook.New(g.n, nil)

	sink.Started(event(queueID("a"), g.idA))
	g.flush()
	h := g.a.received()[0]
	if !verify(h, keyA) {
		t.Errorf("受け手が署名を検証できない: %v", h.header)
	}
	if verify(h, defSecret) || h.header.Get("Authorization") != "" {
		t.Errorf("[webhook] の鍵・トークンが通知先に付いている: %v", h.header)
	}

	if err := g.store.SetSecret(context.Background(), g.idA, keyA2); err != nil {
		t.Fatal(err)
	}
	sink.Started(event(queueID("b"), g.idA))
	g.flush()
	if h := g.a.received()[1]; !verify(h, keyA2) || verify(h, keyA) {
		t.Errorf("更新した鍵で署名されていない: %v", h.header)
	}

	if err := g.store.SetSecret(context.Background(), g.idA, ""); err != nil {
		t.Fatal(err)
	}
	sink.Started(event(queueID("c"), g.idA))
	g.flush()
	if h := g.a.received()[2]; h.header.Get("X-Swarm-Console-Signature") != "" {
		t.Errorf("消したのに署名が付いている: %v", h.header)
	}
}

// secret の無い通知先は、[webhook] で secret が未設定のときと同じ：署名なしで、そのまま送る（[webhook] の鍵は使わない）。
func TestDestinationWithoutSecretSendsUnsigned(t *testing.T) {
	g := newRig(t, true)
	if err := g.store.SetSecret(context.Background(), g.idA, keyA); err != nil { // A だけ鍵あり。B は無し
		t.Fatal(err)
	}
	queuehook.New(g.n, nil).Started(event(queueID("d"), g.idB))
	g.flush()
	if def, a, b := g.counts(); def != 0 || a != 0 || b != 1 {
		t.Fatalf("デフォルト=%d A=%d B=%d, want 0 0 1", def, a, b)
	}
	h := g.b.received()[0]
	if h.header.Get("X-Swarm-Console-Signature") != "" || h.header.Get("Authorization") != "" || h.header.Get("X-Swarm-Console-Event-Id") == "" {
		t.Errorf("鍵の無い通知先へのヘッダー = %v", h.header)
	}
}

// 送れたときも送れなかったときも、鍵の値はログ・台帳に出ない（固定の理由の語だけ）。
func TestDestinationSecretNeverInLogsOrLedger(t *testing.T) {
	g := newRig(t, true)
	if err := g.store.SetSecret(context.Background(), g.idA, keyA); err != nil {
		t.Fatal(err)
	}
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
		if strings.Contains(text, keyA) {
			t.Errorf("鍵の値が%sに出ている:\n%s", name, text)
		}
	}
}

// Notifier を fmt・slog に渡しても、設定（URL・鍵・トークン）は出ない。
func TestNotifierPrintsNoConfig(t *testing.T) {
	g := newRig(t, true)
	var logs strings.Builder
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("notifier", "n", g.n)
	out := fmt.Sprintf("%v|%+v|%s|%#v\n%s", g.n, g.n, g.n, g.n, logs.String())
	for _, secret := range []string{defSecret, defToken, strings.TrimPrefix(g.def.srv.URL, "http://"), "/def"} {
		if strings.Contains(out, secret) {
			t.Errorf("%q が出ています:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "webhook.Notifier") {
		t.Errorf("固定の文がありません:\n%s", out)
	}
}
