package tasktests_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// 一覧には comment 全文を出さず、queue_get だけが出す。一覧の項目は仕様どおり。
func TestListOmitsCommentAndGetHasIt(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	comment := "--single-pr。本番コードは変えない\n2 行目の条件"
	a := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[172,173],"base":"main","comment":`+jsonString(comment)))
	sha := strings.Repeat("e", 40)
	b := e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":175,"head":"`+sha+`","comment":"c"`))
	list := e.List(t)
	if len(list) != 2 {
		t.Fatalf("一覧 = %v", list)
	}
	for i, it := range list {
		if _, ok := it["comment"]; ok {
			t.Errorf("一覧に comment があります: %v", it)
		}
		for _, k := range []string{"queue_id", "position", "queued_at", "repo", "skill", "title", "state"} {
			if it[k] == nil {
				t.Errorf("一覧の %d 件目に %s がありません: %v", i, k, it)
			}
		}
		if it["position"] != float64(i+1) || it["state"] != "waiting" || it["repo"] != "ousiassllc/swarm-console" {
			t.Errorf("一覧の %d 件目 = %v", i, it)
		}
		if _, err := time.Parse(time.RFC3339, it["queued_at"].(string)); err != nil {
			t.Errorf("queued_at = %v", it["queued_at"])
		}
	}
	if list[0]["queue_id"] != a["queue_id"] || list[0]["skill"] != "issue-sweep" || list[0]["issues"].([]any)[1] != float64(173) || list[0]["pr"] != nil || list[0]["head"] != nil {
		t.Errorf("sweep の項目 = %v", list[0])
	}
	if list[1]["queue_id"] != b["queue_id"] || list[1]["pr"] != float64(175) || list[1]["head"] != sha || list[1]["issues"] != nil {
		t.Errorf("merge の項目 = %v", list[1])
	}
	g := e.Get(t, a["queue_id"].(string))
	if g["comment"] != comment || g["state"] != "waiting" || g["base"] != "main" || g["cwd"] != e.Cwd || g["agent"] != "omp" || g["task"] == "" || g["model"] != nil || g["thinking"] != nil {
		t.Errorf("queue_get = %v", g)
	}
	// 見つからない・形が違う。
	_, err := e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "queue_get", `{"queue_id":"q_`+strings.Repeat("0", 32)+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
	_, err = e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "queue_get", `{"queue_id":"nope"}`)
	taskenv.WantErr(t, err, apperr.InvalidArgs)
	_, err = e.CallAs(t, taskenv.OpsClient, toolkit.EndpointReport, "queue_get", `{}`)
	taskenv.WantErr(t, err, apperr.InvalidArgs)
}

func jsonString(s string) string {
	return `"` + strings.NewReplacer("\n", `\n`, `"`, `\"`).Replace(s) + `"`
}

// queue_list・queue_get は /report と /ops の両方、queue_cancel と dispatch_task は /ops だけ。
func TestQueueToolScopes(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	for _, n := range []string{"queue_list", "queue_get"} {
		for _, ep := range []string{toolkit.EndpointReport, toolkit.EndpointOps} {
			if _, ok := e.Tools.Lookup(ep, n); !ok {
				t.Errorf("%s に %s がありません", ep, n)
			}
		}
	}
	for _, n := range []string{"queue_cancel", "dispatch_task"} {
		if _, ok := e.Tools.Lookup(toolkit.EndpointReport, n); ok {
			t.Errorf("/report に %s があります", n)
		}
		if _, ok := e.Tools.Lookup(toolkit.EndpointOps, n); !ok {
			t.Errorf("/ops に %s がありません", n)
		}
	}
}

// 許可されていないセッションの依頼は、一覧に出ず、取得・取り消しは not_found。
func TestQueueIsScopedBySession(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	id := m["queue_id"].(string)
	stranger := auth.Client{Name: "x", Scope: auth.ScopeOps, AllowedSessions: []string{"1"}}
	text, err := e.CallAs(t, stranger, toolkit.EndpointOps, "queue_list", `{}`)
	if err != nil || text != `{"queue":[]}` {
		t.Errorf("queue_list = %q %v", text, err)
	}
	_, err = e.CallAs(t, stranger, toolkit.EndpointOps, "queue_get", `{"queue_id":"`+id+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
	_, err = e.CallAs(t, stranger, toolkit.EndpointOps, "queue_cancel", `{"queue_id":"`+id+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
	_, err = e.CallAs(t, stranger, toolkit.EndpointOps, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[9]`))
	if apperr.As(err).Code != apperr.SessionRequired && apperr.As(err).Code != apperr.SessionForbidden {
		t.Errorf("許可外の session で dispatch_task: %v", err)
	}
	if got := e.Get(t, id); got["session"] != "0" {
		t.Errorf("session = %v", got["session"])
	}
}

// 取り消しは waiting だけ。starting（予約中）・作業中は ok:false と pane で、動いている omp には何も送らない。
func TestQueueCancelPerState(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	e.Rec.Gate, e.Rec.Entered = make(chan struct{}), make(chan string, 4)
	var wg sync.WaitGroup
	var startingID string
	var mu sync.Mutex
	wg.Add(1)
	go func() { // starting のまま止めておく（送信の途中）
		defer wg.Done()
		m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))
		mu.Lock()
		startingID, _ = m["queue_id"].(string)
		mu.Unlock()
	}()
	if got := <-e.Rec.Entered; got != "%1" {
		t.Fatalf("入ったペイン = %s", got)
	}
	list := e.List(t)
	if len(list) != 1 || list[0]["state"] != "starting" {
		t.Fatalf("送信中の一覧 = %v", list)
	}
	startID := list[0]["queue_id"].(string)
	c := e.Must(t, "queue_cancel", `{"queue_id":"`+startID+`"}`)
	if c["ok"] != false || c["canceled"] != false || c["pane"] != "T1" || c["state"] != "starting" {
		t.Errorf("starting の取り消し = %v", c)
	}
	if g := e.Get(t, startID); g["pane"] != "T1" {
		t.Errorf("starting の pane = %v", g["pane"])
	}
	// 待ち中の依頼（T2 はまだ空いているが、先に待ちがあるわけではないので流れる）→ 流れずに待たせるため、T2 を埋める。
	e.Reg.SetState("%2", agent.StateWorking)
	w := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[2]`))
	if w["state"] != "waiting" {
		t.Fatalf("w = %v", w)
	}
	c = e.Must(t, "queue_cancel", `{"queue_id":"`+w["queue_id"].(string)+`"}`)
	if c["ok"] != true || c["canceled"] != true || c["queue_id"] != w["queue_id"] {
		t.Errorf("waiting の取り消し = %v", c)
	}
	close(e.Rec.Gate)
	wg.Wait()
	// 受理のあと: 一覧から外れ、取り消しは ok:false・working・pane。
	mu.Lock()
	id := startingID
	mu.Unlock()
	c = e.Must(t, "queue_cancel", `{"queue_id":"`+id+`"}`)
	if c["ok"] != false || c["state"] != "working" || c["pane"] != "T1" {
		t.Errorf("作業中の取り消し = %v", c)
	}
	if e.Rec.Total() != 1 { // 取り消しは Ops に何も送らない（Esc など）
		t.Errorf("Ops の呼び出し = %d", e.Rec.Total())
	}
	// 取り消し済み・存在しない。
	_, err := e.Call(t, "queue_cancel", `{"queue_id":"`+w["queue_id"].(string)+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
	_, err = e.Call(t, "queue_cancel", `{"queue_id":"bad"}`)
	taskenv.WantErr(t, err, apperr.InvalidArgs)
}

// 既存の dispatch（pane 指定）は、予約中（starting）・dispatch_task が受理して作業中のペインを invalid_state で断る。
func TestDispatchRejectsReservedAndBusyPanes(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	gate := make(chan struct{})
	e.Rec.Gate, e.Rec.Entered = gate, make(chan string, 4)
	done := make(chan map[string]any, 1)
	go func() { done <- e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`)) }()
	<-e.Rec.Entered // T1 が starting
	dispatch := `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`
	_, err := e.Call(t, "dispatch", dispatch)
	if d := taskenv.WantErr(t, err, apperr.InvalidState); d["state"] != "starting" || d["pane"] != "T1" {
		t.Errorf("starting のペイン: %v", d)
	}
	// 予約していない T2 には、dispatch は通常どおり送れる（送信中も別のペインは進む）。
	e.Rec.Mu.Lock()
	e.Rec.Gate = nil
	e.Rec.Mu.Unlock()
	if m := e.Must(t, "dispatch", `{"pane":"T2","agent":"omp","profile":"sweep","task":"x"}`); m["accepted"] != true {
		t.Errorf("T2 の dispatch = %v", m)
	}
	close(gate)
	<-done
	_, err = e.Call(t, "dispatch", dispatch) // 受理のあとは working
	taskenv.WantErr(t, err, apperr.InvalidState)
	if e.Rec.Count("%1") != 1 {
		t.Errorf("T1 への送信 = %d 回", e.Rec.Count("%1"))
	}
}

// Issue #180 追加の決定 A・C: 自動クローズの対象は dispatch_task の受理だけ（autoclose 省略は true、false で外す）。手で流した dispatch の
// ペインは idle に戻っても対象にしない（前は対象になり、手の作業のペインが閉じられた）。メモの accepted_via に、受理した経路が出る。
func TestAutoCloseArgument(t *testing.T) {
	for _, tc := range []struct {
		name, tool, args string
		target           bool
		via              string
	}{
		{"dispatch", "dispatch", `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`, false, "manual"},
		{"dispatch_task 省略", "dispatch_task", "", true, "task"},
		{"dispatch_task false", "dispatch_task", `"autoclose":false`, false, "task"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
			args := tc.args
			if tc.tool == "dispatch_task" {
				extra := `"skill":"issue-sweep","issues":[1]`
				if args != "" {
					extra += "," + args
				}
				args = e.Task(extra)
			}
			if m := e.Must(t, tc.tool, args); m["accepted"] != true {
				t.Fatalf("%s = %v", tc.tool, m)
			}
			if n, ok := e.Notes.Get("%1"); !ok || n.AcceptedVia != tc.via {
				t.Fatalf("メモの accepted_via = %+v, want %q", n, tc.via)
			}
			// 作業を終えて idle に戻った（エージェントの pid と tmux サーバーの起動時刻が分かる）。
			e.Clock.Advance(time.Minute)
			e.Reg.Mu.Lock()
			next := *e.Reg.Snap
			next.At, next.ServerStart = e.Clock.Now(), "srv"
			next.Panes = append([]pane.PaneState(nil), e.Reg.Snap.Panes...)
			next.Panes[0].State, next.Panes[0].AgentPID = agent.StateIdle, 4242
			e.Reg.Snap = &next
			e.Reg.Mu.Unlock()
			got := e.Queue.Targets(e.Reg.Get())
			if (len(got) == 1) != tc.target {
				t.Fatalf("自動クローズの対象 = %+v, want 対象 %v", got, tc.target)
			}
		})
	}
}
