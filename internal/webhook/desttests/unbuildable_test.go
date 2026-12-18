package desttests

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// リクエストを作れない（URL の誤り）送り先は、再送の待ちに入らず 1 回で諦め、固定の理由（request）と回数をログに残す。台帳の件も残らない。
func TestUnbuildableRequestIsNotRetried(t *testing.T) {
	var logs testutil.LockedBuffer
	var sleeps atomic.Int32
	dir := t.TempDir()
	n, err := webhook.New(webhook.Options{
		Config:    config.Webhook{URL: config.Secret("https://bad host/\x7f"), MaxAttempts: 3, RetryInterval: 30 * time.Second, Timeout: 5 * time.Second},
		ReportDir: filepath.Join(dir, "reports"), StatePath: filepath.Join(dir, "webhook-state.json"), Version: "test",
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
		Sleep:  func(ctx context.Context, _ time.Duration) error { sleeps.Add(1); return ctx.Err() },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	wait := n.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	n.Enqueue("0", "", "ev-1", []byte(`{"session":"0","pane":"%3"}`))
	testutil.Eventually(t, "諦めたログが出る", func() bool { return strings.Contains(logs.String(), `"reason":"request"`) })
	if got := logs.String(); sleeps.Load() != 0 || !strings.Contains(got, `"attempts":1`) {
		t.Errorf("待ち = %d 回（want 0）、回数がログにありません:\n%s", sleeps.Load(), got)
	}
}
