package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook"
)

// plainReceiver は署名・トークンを求めず、届いた本文をそのまま溜める受け手（通知先のマスターの送り先。[webhook] の鍵・トークンは付かない）。
type plainReceiver struct {
	srv  *httptest.Server
	mu   sync.Mutex
	hits []webhook.Payload
	auth []string // 届いた POST の Authorization・署名のヘッダー（付いていてはいけない）
}

func newPlainReceiver(t *testing.T) *plainReceiver {
	t.Helper()
	r := &plainReceiver{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var pl webhook.Payload
		_ = json.Unmarshal(body, &pl)
		r.mu.Lock()
		r.hits = append(r.hits, pl)
		r.auth = append(r.auth, req.Header.Get("Authorization")+req.Header.Get("X-Swarm-Console-Signature"))
		r.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *plainReceiver) payloads() []webhook.Payload {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]webhook.Payload(nil), r.hits...)
}

// notifyRig は通知先 bot-a を登録した、2 セッション（0・1）の実際の App と、/ops に繋いだ MCP クライアント。defaultCfg は [webhook]（"" なら無し）。
type notifyRig struct {
	*rig
	cs     *mcp.ClientSession
	ctx    context.Context
	bot    *plainReceiver
	destID string
	wd     string
}

func startNotifyRig(t *testing.T, defaultCfg string) *notifyRig {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if wd, err = filepath.EvalSymlinks(wd); err != nil {
		t.Fatal(err)
	}
	n := &notifyRig{bot: newPlainReceiver(t), wd: wd}
	var cfgPath string
	n.rig = startRigPrepared(t, fmt.Sprintf("allowed_roots = [%q]\n", wd)+defaultCfg, "idle", func(home string) {
		cfgPath = filepath.Join(home, "config.toml")
		var out, errb strings.Builder
		if err := NotifyAdd(cfgPath, "bot-a", n.bot.srv.URL+"/hook", "", &out, &errb); err != nil { // CLI と同じ登録（サーバーを動かす前）
			t.Fatal(err)
		}
		n.destID = strings.TrimSpace(out.String())
	}, "0", "1")
	var tok, errb strings.Builder
	if err := TokenAdd(cfgPath, "ops1", auth.ScopeOps, nil, "", &tok, &errb); err != nil {
		t.Fatal(err)
	}
	var cancel context.CancelFunc
	n.ctx, cancel = context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	n.cs = n.connectOps(n.ctx, strings.TrimSpace(tok.String()))
	return n
}

// task は session に issue の dispatch_task を流す（受理されるまで）。返すのは queue_id。
func (n *notifyRig) task(session string, issue int, extra map[string]any) string {
	n.t.Helper()
	args := map[string]any{"session": session, "repo": "ousiassllc/swarm-console", "skill": "bug-fix-wt", "issues": []int{issue}, "agent": "omp", "cwd": n.wd}
	for k, v := range extra {
		args[k] = v
	}
	res, err := n.cs.CallTool(n.ctx, &mcp.CallToolParams{Name: "dispatch_task", Arguments: args})
	if err != nil || res.IsError {
		n.t.Fatalf("dispatch_task: %v %+v", err, res)
	}
	var m struct {
		QueueID  string `json:"queue_id"`
		Accepted bool   `json:"accepted"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &m); err != nil || !m.Accepted {
		n.t.Fatalf("dispatch_task の応答 = %+v (%v)", res.Content, err)
	}
	return m.QueueID
}

// 実際の App（実 tmux・実 HTTP・MCP）で、通知先 ID つきの dispatch_task の queue.started は登録した送り先だけに届き、デフォルトの [webhook] には届かない。
// ID なしの dispatch_task は、デフォルトの送り先だけに届く。通知先は CLI と同じ NotifyAdd で、サーバーを動かす前に登録する。
func TestAppDispatchTaskNotifyIDRoutesToRegisteredDestination(t *testing.T) {
	def := newReceiver(t, http.StatusNoContent)
	n := startNotifyRig(t, webhookCfg(def.srv.URL+"/"+e2ePath))
	withID := n.task("0", 195, map[string]any{"notify_id": n.destID})
	plain := n.task("1", 196, nil)

	testutil.Eventually(t, "それぞれの送り先に queue.started が届く", func() bool {
		return len(n.bot.payloads()) >= 1 && len(def.payloads()) >= 1
	})
	n.settle()
	botHits, defHits := n.bot.payloads(), def.payloads()
	if len(botHits) != 1 || botHits[0].Event != "queue.started" || botHits[0].Session != "0" || botHits[0].QueueID != withID {
		t.Errorf("通知先 A に届いたもの = %+v", botHits)
	}
	if len(defHits) != 1 || defHits[0].Event != "queue.started" || defHits[0].Session != "1" || defHits[0].QueueID != plain {
		t.Errorf("デフォルトに届いたもの = %+v", defHits)
	}
	if n.bot.auth[0] != "" {
		t.Errorf("通知先に [webhook] の署名・トークンが付いています: %q", n.bot.auth[0])
	}
	if strings.Contains(n.logs.String(), n.bot.srv.URL) {
		t.Error("ログに通知先の URL が出ています")
	}
}

// [webhook] を書かなくても、通知先 ID つきの依頼の通知は登録した送り先に届く。ID なしの依頼は、デフォルトの送り先が無いのでどこにも届かない。
func TestAppDestinationWorksWithoutDefaultWebhook(t *testing.T) {
	n := startNotifyRig(t, "")
	n.task("1", 196, nil)
	withID := n.task("0", 195, map[string]any{"notify_id": n.destID})
	testutil.Eventually(t, "通知先に queue.started が届く", func() bool { return len(n.bot.payloads()) >= 1 })
	n.settle()
	if hits := n.bot.payloads(); len(hits) != 1 || hits[0].QueueID != withID {
		t.Errorf("通知先に届いたもの = %+v", hits)
	}
}
