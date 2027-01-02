package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/auth"
)

// Issue #227: 実際の配線（serve と同じ App）で、omp のペインの pane_tool_calls・pane_tool_output は unsupported_agent にならない。
// 擬似の omp はセッションの記録を開かないので、一覧は空（log_id なし）、pane_tool_output は id が無く not_found。
func TestAppPaneToolCallsWiredForOmp(t *testing.T) {
	g := startRig(t, "")
	var out, errb strings.Builder
	if err := TokenAdd(filepath.Join(g.home, "config.toml"), "ops1", auth.ScopeOps, nil, "", &out, &errb); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cs := g.connectOps(ctx, strings.TrimSpace(out.String()))
	g.until(agent.StateWorking)

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "pane_tool_calls", Arguments: map[string]any{"pane": "T1"}})
	if err != nil || res.IsError {
		t.Fatalf("pane_tool_calls: %v %+v", err, res)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, `"calls":[]`) {
		t.Errorf("pane_tool_calls = %s", text)
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "pane_tool_output", Arguments: map[string]any{"pane": "T1", "id": "nope"}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"not_found"`) {
		t.Errorf("pane_tool_output = %v %+v", err, res)
	}
}
