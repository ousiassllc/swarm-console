package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/webhook/queuehook"
)

const queueComment = "COMMENT-全文-ここは webhook に出さない"

// writeQueue は home の queue.json に、repo の issue-sweep（comment つき）の waiting を 1 件置く（前回から残った待ち）。
// 依頼の cwd は、擬似エージェントのペインの作業フォルダ（テストを動かしているフォルダ。tmux はここで起動する）にする。
// idle のペインは、作業フォルダが依頼の cwd と同じときだけ空きになる。
func writeQueue(t *testing.T, home string) string {
	t.Helper()
	id := "q_" + strings.Repeat("1", 32)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if wd, err = filepath.EvalSymlinks(wd); err != nil {
		t.Fatal(err)
	}
	entry := queue.Entry{
		ID: id, QueuedAt: time.Now().Add(-time.Hour).UTC(), State: queue.StateWaiting, Session: "0", Repo: "ousiassllc/swarm-console",
		Skill: "issue-sweep", Issues: []int{172}, Title: "swarm-console issue-sweep #172", Comment: queueComment,
		Agent: "omp", Cwd: wd, Profile: "sweep", Command: "/issue-sweep #172", Task: "task " + queueComment,
	}
	body, err := json.Marshal(map[string]any{"version": 1, "entries": []queue.Entry{entry}, "active": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".local", "share", "swarm-console")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "queue.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	return id
}

func (g *rig) queueFile() string {
	b, err := os.ReadFile(filepath.Join(g.home, ".local", "share", "swarm-console", "queue.json"))
	if err != nil {
		return ""
	}
	return string(b)
}

// webhook を設定していなくても、前回から残った待ちは、起動時に空きペイン（idle の omp）へ流れる（実 tmux・擬似エージェント）。
// 受理されたら一覧から外れ、ペインは working になる。
func TestAppQueueFlowsPersistedWaitingWithoutWebhook(t *testing.T) {
	g := startRigPrepared(t, "", "idle", func(home string) { writeQueue(t, home) }, "0")
	g.until(agent.StateWorking)
	testutil.Eventually(t, "受理されて待ちが外れる", func() bool { return strings.Contains(g.queueFile(), `"entries": []`) })
	g.stop()
	if g.app.webhook != nil || g.ledger() != "" {
		t.Errorf("webhook = %v, 台帳 = %q", g.app.webhook, g.ledger())
	}
	if !strings.Contains(g.logs.String(), `"msg":"queue.started"`) {
		t.Errorf("queue.started がログにありません\n%s", g.logs.String())
	}
}

// webhook を設定していれば、流れ始め（queue.started）が pane.idle_report と同じ送り先へ 1 件届く。
// 本文は決まった項目だけで、comment・トークン・署名の鍵は載らず、ログ・台帳にも出ない。
func TestAppQueueStartedIsPostedThroughWebhook(t *testing.T) {
	rcv := newReceiver(t, http.StatusNoContent)
	var id string
	g := startRigPrepared(t, webhookCfg(rcv.srv.URL+"/"+e2ePath), "idle", func(home string) { id = writeQueue(t, home) }, "0")
	testutil.Eventually(t, "queue.started が届く", func() bool { return len(rcv.payloads()) >= 1 })
	g.until(agent.StateWorking)
	g.settle()
	hits := rcv.payloads()
	if len(hits) != 1 {
		t.Fatalf("webhook = %d 回, want 1\n%s", len(hits), g.logs.String())
	}
	if pl := hits[0]; pl.Event != queuehook.EventStarted || pl.Session != "0" || pl.Pane != "T1" || pl.PaneID != g.pane || pl.EventID == "" {
		t.Errorf("payload = %+v", pl)
	}
	testutil.Eventually(t, "台帳の送信が済む", func() bool { return strings.Contains(g.ledger(), `"outbox":{}`) })
	g.stop()
	for name, text := range map[string]string{"ログ": g.logs.String(), "台帳": g.ledger()} {
		assertNoSecrets(t, name, text)
		if strings.Contains(text, queueComment) && name == "台帳" {
			t.Errorf("台帳に comment があります")
		}
	}
	if !strings.Contains(g.logs.String(), id) {
		t.Errorf("ログに queue_id がありません")
	}
}
