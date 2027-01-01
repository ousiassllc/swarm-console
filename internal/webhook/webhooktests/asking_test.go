package webhooktests

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/webhook"
	"github.com/ousiassllc/swarm-console/internal/webhook/webhooktests/hookrig"
)

// pane.asking（Issue #111。FR-STATE-9〜11）。公開の API だけで確かめる。

const (
	sdkTitle    = "SDK: Decide SDK distribution acceptance criterion"
	sdkQuestion = "受け入れ条件「SDK を配布できる」の扱い"
)

// asking は session のペイン（%3・T2）が質問で止まっている状態。activity は質問の要約。
func asking(session, activity string) pane.PaneState {
	p := hookrig.PaneIn(session, agent.StateAsking)
	p.Title, p.Activity = sdkTitle, activity
	return p
}

func askingRig(t *testing.T) (*hookrig.Rig, *hookrig.Receiver) {
	t.Helper()
	r := hookrig.NewReceiver(t, "KEY-Q-0000", "TOK-Q-0000")
	return hookrig.NewRig(t, r.Target(3)), r
}

func askingBody(t *testing.T, h hookrig.Hit) webhook.AskingPayload {
	t.Helper()
	var pl webhook.AskingPayload
	if err := json.Unmarshal(h.Body, &pl); err != nil {
		t.Fatal(err)
	}
	return pl
}

// ペインが asking になったら pane.asking が 1 件届く。本文はペインの位置・タイトル・質問の要約・event_id・見た時刻だけ。
// 同じ回では、そのあと何度見ても、質問の要約が変わっても、unknown をはさんでも重ねて送らない。
func TestAskingPostsOncePerAskingRound(t *testing.T) {
	g, r := askingRig(t)
	g.See("0", agent.StateWorking)
	g.Observe("", asking("0", sdkQuestion))
	at := g.At

	hits := r.Received()
	if len(hits) != 1 {
		t.Fatalf("POST = %d 回, want 1", len(hits))
	}
	got := askingBody(t, hits[0])
	if !strings.HasPrefix(got.EventID, "evt_") {
		t.Errorf("event_id = %q", got.EventID)
	}
	want := webhook.AskingPayload{
		Event: webhook.EventPaneAsking, EventID: got.EventID, Session: "0", Pane: "T2", PaneID: "%3",
		Title: sdkTitle, Question: sdkQuestion, StateChangedAt: at.Format(time.RFC3339),
	}
	if got != want {
		t.Errorf("payload\n got=%+v\nwant=%+v", got, want)
	}
	var keys map[string]any
	if err := json.Unmarshal(hits[0].Body, &keys); err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"note", "report_path"} { // 画面・メモ・報告の中身は送らない
		if _, ok := keys[banned]; ok {
			t.Errorf("pane.asking の本文に %s があります: %v", banned, keys)
		}
	}
	if len(keys) != 8 {
		t.Errorf("本文の項目 = %d 個, want 8: %v", len(keys), keys)
	}
	hookrig.AssertSigned(t, r, hits[0])

	g.Observe("", asking("0", sdkQuestion)) // 同じ質問のまま
	g.See("0", agent.StateUnknown)          // 一時的な判定不能をはさんでも同じ回
	g.Observe("", asking("0", "次の質問"))      // 質問が変わっても（質問が複数のフォーム）同じ回
	g.Observe("", asking("0", "次の質問"))
	if got := len(r.Received()); got != 1 {
		t.Fatalf("同じ asking の回で重ねて送っています: %d 回", got)
	}
}

// asking でない状態（working・idle・stalled・shell）を見たら回が終わり、次の asking は別のイベントとして 1 件送る（event_id が違う）。
func TestNextAskingRoundPostsAgain(t *testing.T) {
	for _, between := range []agent.State{agent.StateWorking, agent.StateIdle, agent.StateStalled, agent.StateShell} {
		t.Run(string(between), func(t *testing.T) {
			g, r := askingRig(t)
			g.Observe("", asking("0", "1 つ目"))
			g.See("0", between)
			g.Observe("", asking("0", "2 つ目"))

			hits := r.Received()
			if len(hits) != 2 {
				t.Fatalf("pane.asking = %d 回, want 2", len(hits))
			}
			if a, b := askingBody(t, hits[0]), askingBody(t, hits[1]); a.EventID == b.EventID || a.Question != "1 つ目" || b.Question != "2 つ目" {
				t.Errorf("1 つ目 %+v, 2 つ目 %+v", a, b)
			}
		})
	}
}

// 質問の回は pane.idle_report の回とは別。event_id は重ならず、報告の件はそのまま 1 件届く。
func TestAskingAndIdleReportAreIndependent(t *testing.T) {
	g, r := askingRig(t)
	g.See("0", agent.StateWorking)
	g.Observe("", asking("0", "質問"))
	g.Report("0", "done\n")
	g.See("0", agent.StateIdle)

	if hookrig.Count(t, r, webhook.EventPaneAsking) != 1 || hookrig.Count(t, r, webhook.EventPaneIdleReport) != 1 {
		t.Fatalf("pane.asking = %d, pane.idle_report = %d, want 1・1", hookrig.Count(t, r, webhook.EventPaneAsking), hookrig.Count(t, r, webhook.EventPaneIdleReport))
	}
	if a, b := hookrig.PayloadOf(t, r.Received()[0]).EventID, hookrig.PayloadOf(t, r.Received()[1]).EventID; a == b {
		t.Error("event_id が重なっています")
	}
}

// 再起動しても、同じ質問のまま（台帳に asking の回が残っている間）は送り直さない。質問が終わって次の質問になれば送る。
func TestRestartDoesNotResendSameAskingRound(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-Q-0000", "TOK-Q-0000")
	cfg := r.Target(3)
	g := hookrig.NewRig(t, cfg)
	restart := func() { g.Cancel(); g.Wait(); g.Build(cfg) }

	g.Observe("", asking("0", "質問"))
	restart()
	g.Observe("", asking("0", "質問"))
	g.Observe("", asking("0", "質問"))
	if got := len(r.Received()); got != 1 {
		t.Fatalf("再起動のあとに重ねて送りました: %d 回", got)
	}

	g.See("0", agent.StateWorking)
	restart()
	g.Observe("", asking("0", "次の質問"))
	if got := len(r.Received()); got != 2 {
		t.Fatalf("再起動をまたいだ次の質問が届いていません: %d 回", got)
	}
}

// tmux が再起動したら（ペイン ID が使い回される）asking の回も捨て、次に asking を見たら送る。
// 消えたペインは、続けて 2 回スナップショットに無ければ捨てる（1 回の欠けでは捨てない）。
func TestTmuxRestartAndVanishedPaneEndAskingRound(t *testing.T) {
	g, r := askingRig(t)
	g.Observe("100", asking("0", "質問"))
	g.Observe("200", asking("0", "質問")) // tmux が再起動した
	if got := len(r.Received()); got != 2 {
		t.Fatalf("tmux の再起動のあとの asking が届いていません: %d 回", got)
	}

	other := hookrig.PaneIn("0", agent.StateWorking)
	other.ID, other.Pos, other.Local, other.GlobalPos = "%9", "T1", "T1", "0:T1"
	g.Observe("200", other) // %3 が 1 回無い
	if !strings.Contains(g.Ledger(), `"asked":{"%3"`) {
		t.Fatalf("1 回無かっただけで asking の回を捨てました: %s", g.Ledger())
	}
	g.Observe("200", asking("0", "質問"), other) // 戻ってきた。同じ回
	g.Observe("200", other)
	g.Observe("200", other) // 続けて 2 回無い
	if strings.Contains(g.Ledger(), `"%3"`) {
		t.Fatalf("消えたペインの asking の回が残っています: %s", g.Ledger())
	}
	if got := len(r.Received()); got != 2 {
		t.Fatalf("同じ回を送り直しました: %d 回", got)
	}
}

// セッションごとの送り先（FR-STATE-8）に従う。表のあるセッションはその表の送り先、url が空の表のセッションと、
// 送り先の無いセッションは送らず、台帳にも件を作らない。
func TestAskingFollowsSessionDestination(t *testing.T) {
	def := hookrig.NewReceiver(t, "KEY-D-0000", "TOK-D-0000")
	own := hookrig.NewReceiver(t, "KEY-A-1111", "TOK-A-2222")
	cfg := def.Target(3)
	cfg.Sessions = map[string]config.Webhook{"own": own.Target(3), "quiet": {}}
	g := hookrig.NewRig(t, cfg)

	mk := func(session, id string) pane.PaneState {
		p := asking(session, "質問 "+session)
		p.ID, p.GlobalPos = id, session+":T2"
		return p
	}
	g.Observe("", mk("0", "%3"), mk("own", "%4"), mk("quiet", "%5"))
	g.Observe("", mk("0", "%3"), mk("own", "%4"), mk("quiet", "%5"))

	hd, ho := def.Received(), own.Received()
	if len(hd) != 1 || len(ho) != 1 || askingBody(t, hd[0]).Session != "0" || askingBody(t, ho[0]).Session != "own" {
		t.Fatalf("[webhook] = %d 回・own = %d 回, want 1・1", len(hd), len(ho))
	}
	hookrig.AssertSigned(t, def, hd[0])
	hookrig.AssertSigned(t, own, ho[0])
	if strings.Contains(g.LogText(), `"session":"quiet"`) {
		t.Errorf("送らないセッションの送信のログがあります:\n%s", g.LogText())
	}
	g.AssertNoSecrets(def, own)
}

// 秘密の値（URL・署名の鍵・トークン）は、成功・503・接続不能のどの経路でも、pane.asking の本文・ログ・台帳に出ない（NFR-SEC-18）。
func TestAskingNeverLeaksSecrets(t *testing.T) {
	for name, setup := range map[string]func(r *hookrig.Receiver){
		"成功":   func(*hookrig.Receiver) {},
		"503":  func(r *hookrig.Receiver) { r.SetStatus(http.StatusServiceUnavailable) },
		"接続不能": func(r *hookrig.Receiver) { r.Srv.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			g, r := askingRig(t)
			setup(r)
			g.Observe("", asking("0", "質問"))
			out := g.LogText() + "\n" + g.Ledger()
			for _, h := range r.Received() {
				out += "\n" + string(h.Body)
			}
			for _, s := range r.Secrets() {
				if strings.Contains(out, s) {
					t.Errorf("%q が出ています:\n%s", s, out)
				}
			}
			if !strings.Contains(g.Ledger(), `"asked"`) {
				t.Errorf("台帳に asking の回がありません: %s", g.Ledger())
			}
		})
	}
}

// 台帳に asking の回の記録がない（`asked` が無い）古い台帳でも読め、そのまま使える。
func TestLedgerWithoutAskedStillLoads(t *testing.T) {
	r := hookrig.NewReceiver(t, "KEY-Q-0000", "TOK-Q-0000")
	g := hookrig.BareRig(t)
	if err := os.WriteFile(g.State, []byte(`{"version":2,"panes":{},"outbox":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	g.Build(r.Target(3))
	g.Observe("", asking("0", "質問"))
	if got := len(r.Received()); got != 1 || strings.Contains(g.LogText(), "台帳") {
		t.Fatalf("POST = %d 回\n%s", got, g.LogText())
	}
}
