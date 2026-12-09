package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ousiassllc/swarm-console/internal/config/configtest"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

const notifyHook = "https://bot.example.com/hooks/PATH-SECRET?token=QUERY-SECRET"

func notifyConfig(t *testing.T) (cfg, addr string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir) // 本物のデータに触れない
	addr = freeAddr(t)
	cfg = filepath.Join(dir, "config.toml")
	body := fmt.Sprintf("listen_addr = %q\ntmux_socket = %q\nreport_dir = %q\nallowed_roots = [%q]\nfile_roots = [%q]\n",
		addr, fmt.Sprintf("sc-notify-test-%d", os.Getpid()), configtest.ReportDir(t), dir, dir)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg, addr
}

// 登録・一覧・削除が CLI でできる。URL のパス・クエリ（トークンが入りうる）は標準出力・標準エラーに出ない。
func TestNotifyCLIAddListRemove(t *testing.T) {
	cfg, _ := notifyConfig(t)
	code, stdout, stderr := runCLI(t, "notify", "add", "bot-a", "--url", notifyHook, "--config", cfg)
	id := strings.TrimSpace(stdout)
	if code != 0 || !strings.HasPrefix(id, "nd_") || strings.Count(stdout, "\n") != 1 || strings.Contains(stderr, "SECRET") {
		t.Fatalf("notify add: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, stdout, stderr = runCLI(t, "notify", "list", "--config", cfg); code != 0 || !strings.Contains(stdout, id) || !strings.Contains(stdout, "bot-a") ||
		!strings.Contains(stdout, "https://bot.example.com") || strings.Contains(stdout+stderr, "SECRET") {
		t.Errorf("notify list: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, _, stderr = runCLI(t, "notify", "add", "bot-a", "--url", notifyHook, "--config", cfg); code != 1 || strings.Contains(stderr, "SECRET") {
		t.Errorf("重複: exit %d stderr=%q", code, stderr)
	}
	if code, _, stderr = runCLI(t, "notify", "add", "bad", "--url", "http://example.com/x?token=SECRET", "--config", cfg); code != 1 || strings.Contains(stderr, "SECRET") || strings.Contains(stderr, "example.com") {
		t.Errorf("http の URL: exit %d stderr=%q", code, stderr)
	}
	if code, _, stderr = runCLI(t, "notify", "remove", id, "--config", cfg); code != 0 {
		t.Errorf("notify remove: exit %d stderr=%q", code, stderr)
	}
	if code, stdout, stderr = runCLI(t, "notify", "list", "--config", cfg); code != 0 || stdout != "" || !strings.Contains(stderr, "ありません") {
		t.Errorf("削除後の notify list: exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, _, _ = runCLI(t, "notify", "remove", id, "--config", cfg); code != 1 {
		t.Errorf("無い ID の remove: exit %d", code)
	}
	for _, args := range []string{"notify", "notify add", "notify add x", "notify add --url " + notifyHook, "notify list x", "notify remove", "notify frob"} {
		if code, stdout, _ := runCLI(t, append(strings.Fields(args), "--config", cfg)...); code != 2 || stdout != "" {
			t.Errorf("%s: exit %d stdout=%q, want 2", args, code, stdout)
		}
	}
	if _, out, _ := runCLI(t, "help"); !strings.Contains(out, "notify add") || !strings.Contains(out, "notify remove") {
		t.Errorf("help に notify がありません:\n%s", out)
	}
}

// 動いているサーバーの MCP ツールと CLI は、同じ SQLite のマスターを見る。どちらで登録・削除しても、もう片方で（サーバーを止めずに）見える。
func TestNotifyCLIAndMCPShareTheMaster(t *testing.T) {
	cfg, addr := notifyConfig(t)
	_, opsOut, _ := runCLI(t, "token", "add", "boss", "--scope", "ops", "--config", cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr testutil.LockedBuffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve", "--config", cfg}, &bytes.Buffer{}, &stderr) }()
	waitListening(ctx, t, addr, done)
	c := mcp.NewClient(&mcp.Implementation{Name: "notify-e2e", Version: "1"}, nil)
	cs, err := c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: "http://" + addr + "/ops", HTTPClient: &http.Client{Transport: bearerTransport{strings.TrimSpace(opsOut)}},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	call := func(name string, args map[string]any) (map[string]any, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &m); err != nil {
			t.Fatalf("%s の応答が JSON ではありません: %v", name, err)
		}
		return m, res.IsError
	}
	listed := func() []any {
		m, isErr := call("notify_list", map[string]any{})
		if isErr {
			t.Fatalf("notify_list: %v", m)
		}
		return m["destinations"].([]any)
	}

	// CLI で登録 → 動いているサーバーの notify_list に出る。
	_, out, _ := runCLI(t, "notify", "add", "from-cli", "--url", notifyHook, "--config", cfg)
	cliID := strings.TrimSpace(out)
	if l := listed(); len(l) != 1 || l[0].(map[string]any)["id"] != cliID || l[0].(map[string]any)["name"] != "from-cli" {
		t.Fatalf("CLI で登録したのに notify_list に出ない: %v", l)
	}
	// MCP で登録 → CLI の notify list に出る。dispatch_task の notify_id に使える ID が両方に出る。
	m, isErr := call("notify_add", map[string]any{"name": "from-mcp", "url": notifyHook})
	mcpID, _ := m["id"].(string)
	if isErr || !strings.HasPrefix(mcpID, "nd_") || m["origin"] != "https://bot.example.com" {
		t.Fatalf("notify_add: %v", m)
	}
	if _, out, _ = runCLI(t, "notify", "list", "--config", cfg); !strings.Contains(out, cliID) || !strings.Contains(out, mcpID) || strings.Contains(out, "SECRET") {
		t.Fatalf("notify list = %q", out)
	}
	// MCP で消す → CLI で消す。互いの削除が見える。
	if m, isErr = call("notify_remove", map[string]any{"id": cliID}); isErr || m["removed"] != true {
		t.Fatalf("notify_remove: %v", m)
	}
	if code, _, _ := runCLI(t, "notify", "remove", mcpID, "--config", cfg); code != 0 {
		t.Fatalf("notify remove: exit %d", code)
	}
	if l := listed(); len(l) != 0 {
		t.Errorf("全部消したあとの notify_list = %v", l)
	}
	if m, isErr = call("notify_remove", map[string]any{"id": mcpID}); !isErr || m["error"].(map[string]any)["code"] != "not_found" {
		t.Errorf("CLI で消した ID を MCP で消す = %v", m)
	}
	cancel()
	if code := testutil.Recv(t, done, "serve が止まる"); code != 0 {
		t.Errorf("serve の終了コード = %d\n%s", code, stderr.String())
	}
}
