package taskexttests_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/tasknote"
	"github.com/ousiassllc/swarm-console/internal/testutil"
	"github.com/ousiassllc/swarm-console/internal/tools"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

const callerNote = `"note":{"from":"nefos-base","started_by":"yuta","items":["nb-1"],"next":"レビューを依頼する"}`

// memo はペインのメモを note_get で読む。
func (e *env) memo(t *testing.T, pos string) map[string]any {
	t.Helper()
	n, ok := e.Must(t, "note_get", `{"pane":"`+pos+`"}`)["note"].(map[string]any)
	if !ok {
		t.Fatalf("%s にメモがありません", pos)
	}
	return n
}

// accepted は queue_list の accepted 配列（無ければ nil）。
func (e *env) accepted(t *testing.T) []any {
	t.Helper()
	a, _ := e.Must(t, "queue_list", `{}`)["accepted"].([]any)
	return a
}

func wantCallerMemo(t *testing.T, n map[string]any) {
	t.Helper()
	want := map[string]any{"from": "nefos-base", "started_by": "yuta", "items": []any{"nb-1"}, "next": "レビューを依頼する", "repo": "ousiassllc/swarm-console"}
	for k, v := range want {
		if !reflect.DeepEqual(n[k], v) {
			t.Errorf("%s = %v, want %v", k, n[k], v)
		}
	}
}

// Issue #253: 空きペインへ流すと、note はペインのメモに載り、作業中の間は queue_get と queue_list の accepted に出る。
func TestTaskNoteOnFreePane(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+","+callerNote))
	if m["pane"] != "T1" || m["accepted"] != true {
		t.Fatalf("dispatch_task = %v", m)
	}
	n := e.memo(t, "T1")
	wantCallerMemo(t, n)
	if n["accepted_via"] != notes.AcceptedViaTask {
		t.Errorf("accepted_via = %v", n["accepted_via"])
	}
	text, err := e.Call(t, "report", `{"pane":"T1"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"nefos-base", "yuta", "nb-1", "レビューを依頼する"} {
		if !strings.Contains(text, v) {
			t.Errorf("report に %s がありません: %s", v, text)
		}
	}
	id := m["queue_id"].(string)
	g := e.Get(t, id)
	if g["state"] != "working" || g["pane"] != "T1" || g["session"] != "0" || g["title"] == "" || g["queued_at"] == "" {
		t.Errorf("受理後の queue_get = %v", g)
	}
	if _, ok := g["task"]; ok {
		t.Errorf("受理後の記録に無い task があります: %v", g)
	}
	wantCallerMemo(t, g["note"].(map[string]any))
	a := e.accepted(t)
	if len(a) != 1 || a[0].(map[string]any)["queue_id"] != id || len(e.List(t)) != 0 {
		t.Fatalf("accepted = %v, queue = %v", a, e.List(t))
	}

	// 作業が終わって記録を外したら、出ない。
	e.Reg.SetState("%1", agent.StateShell)
	e.Reg.Edit(func(s *pane.Snapshot) { s.At = s.At.Add(time.Second) }) // 受理より後の観測でないと、記録は外れない
	if _, err := e.Queue.ClaimNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a := e.accepted(t); a != nil {
		t.Errorf("作業が終わったあとの accepted = %v", a)
	}
	_, err = e.Call(t, "queue_get", `{"queue_id":"`+id+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
}

// reload は queue.json を読み直した Scheduler と Tools に差し替える（サーバーの再起動）。
func (e *env) reload(t *testing.T) {
	t.Helper()
	q, err := queue.New(queue.Options{Path: e.QueuePath, Clock: e.Clock, Panes: e.Reg, Recovered: tasknote.Recover(ctxStore{e.Notes}, slog.New(slog.DiscardHandler))})
	if err != nil {
		t.Fatal(err)
	}
	e.Queue, e.Deps.Queue = q, q
	if e.Tools, err = tools.New(e.Deps); err != nil {
		t.Fatal(err)
	}
}

// Issue #253: 順番待ちの間も、queue.json を読み直したあとも note が残り、流れたペインのメモに載る。受理後は accepted に出る。
func TestTaskNoteSurvivesQueueAndReload(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+","+callerNote))["queue_id"].(string)
	for range 2 {
		wantCallerMemo(t, e.Get(t, id)["note"].(map[string]any))
		list := e.List(t)
		if len(list) != 1 || list[0]["state"] != "waiting" {
			t.Fatalf("一覧 = %v", list)
		}
		wantCallerMemo(t, list[0]["note"].(map[string]any))
		e.reload(t)
	}

	run := autorun.New(e.Queue, e.Reg, e.Tools.TaskSender(), queue.ClosePane(e.Rec), nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	e.Reg.SetState("%2", agent.StateIdle)
	run.Observe(e.Reg.Get())
	testutil.Eventually(t, "受理される", func() bool { return len(e.accepted(t)) == 1 })
	wantCallerMemo(t, e.memo(t, "T2"))
	e.reload(t)
	g := e.Get(t, id)
	if g["state"] != "working" || g["pane"] != "T2" {
		t.Errorf("再起動後の queue_get = %v", g)
	}
	wantCallerMemo(t, g["note"].(map[string]any))
}

// Issue #253: repo はサーバーの値、items は呼び出し側、起動時の model・thinking は引数が note より優先する。渡さない引数は note の値が残る。
func TestTaskNoteOverrideRules(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateShell})
	id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+`,"model":"anthropic/arg-model","note":{"repo":"other/repo","items":["x"],"model":"anthropic/note-model","thinking":"low"}`))["queue_id"].(string)
	if g := e.Get(t, id)["note"].(map[string]any); g["model"] != "anthropic/arg-model" || g["thinking"] != "low" {
		t.Errorf("受理後の queue_get の note = %v", g)
	}
	n := e.memo(t, "T1")
	if n["repo"] != "ousiassllc/swarm-console" || !reflect.DeepEqual(n["items"], []any{"x"}) || n["model"] != "anthropic/arg-model" || n["thinking"] != "low" {
		t.Errorf("memo = %v", n)
	}

	// items の null は、サーバーが作る items を入れずに消す。
	e = newEnv(t, taskenv.AllWorking)
	id = e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+`,"note":{"items":null}`))["queue_id"].(string)
	note := e.Get(t, id)["note"].(map[string]any)
	if v, ok := note["items"]; !ok || v != nil {
		t.Errorf("note = %v", note)
	}
}

// Issue #253: 受け付けない note は、note_set と同じエラーで、積まず送らない。
func TestTaskNoteRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		note string
		code apperr.Code
	}{
		"unknown key":  {`{"nope":"x"}`, apperr.InvalidArgs},
		"wrong type":   {`{"next":1}`, apperr.InvalidArgs},
		"repo type":    {`{"repo":1}`, apperr.InvalidArgs},
		"accepted_via": {`{"accepted_via":"manual"}`, apperr.InvalidArgs},
		"notify_to":    {`{"notify_to":"x"}`, apperr.InvalidArgs},
		"not object":   {`"x"`, apperr.InvalidArgs},
		"too long":     {`{"from":"` + strings.Repeat("a", 2001) + `"}`, apperr.InvalidArgs},
		"secret":       {`{"next":"` + "ghp_" + strings.Repeat("a1B2", 9) + `"}`, apperr.SecretDetected},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
			_, err := e.Call(t, "dispatch_task", e.Task(taskenv.SweepArgs+`,"note":`+tc.note))
			taskenv.WantErr(t, err, tc.code)
			if e.Rec.Total() != 0 || len(e.List(t)) != 0 || e.accepted(t) != nil {
				t.Errorf("送信 %d 回, 一覧 = %v", e.Rec.Total(), e.List(t))
			}
		})
	}
}

// Issue #253: note を渡さない依頼（省略・null・{}）の出力は変わらない。
func TestTaskWithoutNoteKeepsOutputs(t *testing.T) {
	for _, extra := range []string{"", `,"note":null`, `,"note":{}`} {
		e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
		id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+extra))["queue_id"].(string)
		_, err := e.Call(t, "queue_get", `{"queue_id":"`+id+`"}`)
		taskenv.WantErr(t, err, apperr.NotFound)
		if text, err := e.Call(t, "queue_list", `{}`); err != nil || text != `{"queue":[]}` {
			t.Errorf("%q: queue_list = %q %v", extra, text, err)
		}
		waiting := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[9]`+extra))["queue_id"].(string)
		list := e.List(t)
		if len(list) != 1 {
			t.Fatalf("一覧 = %v", list)
		}
		keys := []string{}
		for k := range e.Get(t, waiting) {
			keys = append(keys, k)
		}
		if _, ok := list[0]["note"]; ok || slices.Contains(keys, "note") {
			t.Errorf("%q: note が出ています: %v %v", extra, list[0], keys)
		}
	}
}

// Issue #253: accepted: false で閉じて再送しても、再送も受理されず failed になっても、note は残る。
func TestTaskNoteKeptOnResendAndFailure(t *testing.T) {
	notAccepted := pane.DispatchResult{OK: false, State: agent.StateIdle, Sent: true}
	accepted := pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	e.Rec.Seq = []pane.DispatchResult{notAccepted, accepted}
	e.Rec.OnClose = func() { // 1 回目の送信で保存したメモを消す。残るのは再送で保存したものだけ
		if _, err := e.Notes.Set(context.Background(), "%1", map[string]json.RawMessage{"from": []byte("null"), "started_by": []byte("null"), "items": []byte("null"), "next": []byte("null"), "repo": []byte("null")}); err != nil {
			t.Error(err)
		}
	}
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+","+callerNote))
	if m["state"] != "working" || e.Rec.Total() != 2 {
		t.Fatalf("再送 = %v, 送信 %d 回", m, e.Rec.Total())
	}
	id := m["queue_id"].(string)
	wantCallerMemo(t, e.memo(t, "T1"))
	wantCallerMemo(t, e.Get(t, id)["note"].(map[string]any))

	e = newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	e.Rec.Seq = []pane.DispatchResult{notAccepted, notAccepted}
	id = e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+","+callerNote))["queue_id"].(string)
	g := e.Get(t, id)
	if g["state"] != "failed" {
		t.Fatalf("queue_get = %v", g)
	}
	wantCallerMemo(t, g["note"].(map[string]any))
}

// 許可されていないセッションには、受理済みの依頼も出ない。
func TestAcceptedNoteIsScopedBySession(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+","+callerNote))["queue_id"].(string)
	stranger := taskenv.OpsClient
	stranger.AllowedSessions = []string{"1"}
	text, err := e.CallAs(t, stranger, toolkit.EndpointOps, "queue_list", `{}`)
	if err != nil || text != `{"queue":[]}` {
		t.Errorf("queue_list = %q %v", text, err)
	}
	_, err = e.CallAs(t, stranger, toolkit.EndpointOps, "queue_get", `{"queue_id":"`+id+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
}
