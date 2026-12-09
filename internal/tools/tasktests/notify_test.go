package tasktests_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Issue #195: 通知先のマスター（notify_add・notify_list・notify_remove）と、dispatch_task の notify_id。

const hookURL = "https://bot.example.com/hooks/PATH-SECRET-77?token=QUERY-SECRET-88"

func notifyAdd(t *testing.T, e *env, name string) string {
	t.Helper()
	m := e.must(t, "notify_add", `{"name":"`+name+`","url":"`+hookURL+`"}`)
	id, _ := m["id"].(string)
	if m["ok"] != true || !destination.ValidID(id) || m["name"] != name || m["origin"] != "https://bot.example.com" {
		t.Fatalf("notify_add の応答 = %v", m)
	}
	return id
}

// 登録・一覧・削除が MCP のツールでできる。URL のパス・クエリ（トークンが入りうる）は、どの応答にも出ない。
func TestNotifyToolsAddListRemove(t *testing.T) {
	e := newEnv(t, allWorking)
	a, b := notifyAdd(t, e, "bot-a"), notifyAdd(t, e, "bot-b")
	text, err := e.call(t, "notify_list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, a) || !strings.Contains(text, "bot-b") || strings.Contains(text, "SECRET") || strings.Contains(text, "/hooks") {
		t.Errorf("notify_list = %s", text)
	}
	if strings.Index(text, a) > strings.Index(text, b) {
		t.Errorf("登録順でない: %s", text)
	}

	_, err = e.call(t, "notify_add", `{"name":"bot-a","url":"`+hookURL+`"}`) // 名前の重複
	if d := wantErr(t, err, apperr.InvalidArgs); d["field"] != "name" {
		t.Errorf("details = %v", d)
	}
	for _, bad := range []string{`"http://example.com/x"`, `"https://u:p@example.com/x"`, `"ftp://example.com"`, `""`} {
		_, err = e.call(t, "notify_add", `{"name":"x","url":`+bad+`}`)
		if ae := apperr.As(err); ae.Code != apperr.InvalidArgs || strings.Contains(toolErrText(err), "example.com") {
			t.Errorf("url=%s: %v", bad, err)
		}
	}
	_, err = e.call(t, "notify_add", `{"name":" x ","url":"`+hookURL+`"}`)
	wantErr(t, err, apperr.InvalidArgs)

	if m := e.must(t, "notify_remove", `{"id":"`+a+`"}`); m["ok"] != true || m["removed"] != true {
		t.Errorf("notify_remove = %v", m)
	}
	_, err = e.call(t, "notify_remove", `{"id":"`+a+`"}`)
	wantErr(t, err, apperr.NotFound)
	_, err = e.call(t, "notify_remove", `{"id":"x"}`)
	wantErr(t, err, apperr.InvalidArgs)
	if text, _ = e.call(t, "notify_list", `{}`); strings.Contains(text, a) || !strings.Contains(text, b) {
		t.Errorf("削除のあとの notify_list = %s", text)
	}
}

func toolErrText(err error) string { return apperr.As(err).Message() + " " + err.Error() }

// マスターに無い notify_id・形の違う notify_id は、何も送らず・キューにも入れずに断る。空・省略はデフォルトの送り先（通知先なし）。
func TestDispatchTaskRejectsUnknownNotifyID(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	_, err := e.call(t, "dispatch_task", e.task(sweepArgs+`,"notify_id":"nd_0000000000000000"`))
	if d := wantErr(t, err, apperr.NotFound); d["field"] != "notify_id" {
		t.Errorf("details = %v", d)
	}
	_, err = e.call(t, "dispatch_task", e.task(sweepArgs+`,"notify_id":"bot-a"`))
	if d := wantErr(t, err, apperr.InvalidArgs); d["field"] != "notify_id" {
		t.Errorf("details = %v", d)
	}
	if e.ops.total() != 0 || len(e.list(t)) != 0 {
		t.Errorf("断ったのに送った・キューに入れた: %d, %v", e.ops.total(), e.list(t))
	}
	for i, v := range []string{`""`, `null`} {
		if m := e.must(t, "dispatch_task", e.task(`"skill":"issue-sweep","issues":[`+strconv.Itoa(i+1)+`],"notify_id":`+v)); m["accepted"] != true {
			t.Errorf("notify_id=%s: %v", v, m)
		}
		e.reg.free("%1")
	}
}

// free は id のペインを、受理のあとで作業が終わって idle に戻ったものにする（受理より後の時刻のスナップショットで見せる）。
func (r *reg) free(id string) {
	r.setState(id, agent.StateIdle)
	r.mu.Lock()
	defer r.mu.Unlock()
	next := *r.snap
	next.At = next.At.Add(time.Minute)
	r.snap = &next
}

func notifyTo(t *testing.T, e *env, id string) string {
	t.Helper()
	n, ok := e.Notes.Get(id)
	if !ok {
		return ""
	}
	return n.NotifyTo
}

// 通知先は、指示文を送ったペインのメモに入る。同じペインを使い回すとき、次の指示（通知先なしの依頼・別の通知先・手で流した dispatch）で
// 入れ替わり、前の依頼の通知先が残らない。受理されなかった指示でも、送ったなら入れ替わる。
func TestNotifyIDDoesNotLeakToNextDispatchOnSamePane(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	a, b := notifyAdd(t, e, "bot-a"), notifyAdd(t, e, "bot-b")
	reuse := func() { e.reg.free("%1") } // 作業が終わって、同じペインがまた空く

	step := func(name, tool, args, want string) {
		t.Helper()
		if m := e.must(t, tool, args); m["pane"] != nil && m["pane"] != "T1" {
			t.Fatalf("%s: pane = %v", name, m["pane"])
		}
		if got := notifyTo(t, e, "%1"); got != want {
			t.Errorf("%s: メモの notify_to = %q, want %q", name, got, want)
		}
		reuse()
	}
	step("A の依頼", "dispatch_task", e.task(`"skill":"issue-sweep","issues":[11],"notify_id":"`+a+`"`), a)
	step("通知先なしの依頼", "dispatch_task", e.task(`"skill":"issue-sweep","issues":[12]`), "")
	step("B の依頼", "dispatch_task", e.task(`"skill":"issue-sweep","issues":[13],"notify_id":"`+b+`"`), b)
	step("手で流した dispatch", "dispatch", `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`, "")

	// A の依頼のあと、受理を確かめられなかった（accepted: false）手の dispatch でも、送ったなら前の通知先は消える。
	step("A の依頼（再び）", "dispatch_task", e.task(`"skill":"issue-sweep","issues":[14],"notify_id":"`+a+`"`), a)
	e.ops.mu.Lock()
	e.ops.res = pane.DispatchResult{Sent: true, State: agent.StateIdle}
	e.ops.mu.Unlock()
	e.must(t, "dispatch", `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`)
	if got := notifyTo(t, e, "%1"); got != "" {
		t.Errorf("受理されなかった手の dispatch のあと: notify_to = %q", got)
	}
}

// 順番待ちに入った依頼も通知先を持ち（queue.json に保存）、queue_get には出さない（ID だけ。URL は持たない）。
func TestWaitingTaskKeepsNotifyID(t *testing.T) {
	e := newEnv(t, allWorking)
	a := notifyAdd(t, e, "bot-a")
	m := e.must(t, "dispatch_task", e.task(sweepArgs+`,"notify_id":"`+a+`"`))
	id, _ := m["queue_id"].(string)
	got, err := e.Queue.Get(id, func(string) bool { return true })
	if err != nil || got.NotifyID != a || m["state"] != "waiting" {
		t.Fatalf("依頼 = %+v (%v), 応答 = %v", got, err, m)
	}
	if body := e.get(t, id); strings.Contains(fmt.Sprint(body), "bot.example.com") {
		t.Errorf("queue_get に URL が出ています: %v", body)
	}
}
