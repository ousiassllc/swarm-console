package taskexttests_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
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
)

const callerNote = `"note":{"from":"nefos-base","started_by":"yuta","items":["nb-1"],"next":"レビューを依頼する"}`

const sweepArgs = `"skill":"issue-sweep","issues":[172,173],"base":"main"`

// memo はペインのメモを note_get で読む。
func (e *env) memo(t *testing.T, pos string) map[string]any {
	t.Helper()
	n, ok := e.must(t, "note_get", `{"pane":"`+pos+`"}`)["note"].(map[string]any)
	if !ok {
		t.Fatalf("%s にメモがありません", pos)
	}
	return n
}

// accepted は queue_list の accepted 配列（無ければ nil）。
func (e *env) accepted(t *testing.T) []any {
	t.Helper()
	a, _ := e.must(t, "queue_list", `{}`)["accepted"].([]any)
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
	m := e.must(t, "dispatch_task", e.task(sweepArgs+","+callerNote))
	if m["pane"] != "T1" || m["accepted"] != true {
		t.Fatalf("dispatch_task = %v", m)
	}
	n := e.memo(t, "T1")
	wantCallerMemo(t, n)
	if n["accepted_via"] != notes.AcceptedViaTask {
		t.Errorf("accepted_via = %v", n["accepted_via"])
	}
	text, err := e.call(t, "report", `{"pane":"T1"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"nefos-base", "yuta", "nb-1", "レビューを依頼する"} {
		if !strings.Contains(text, v) {
			t.Errorf("report に %s がありません: %s", v, text)
		}
	}
	id := m["queue_id"].(string)
	g := e.get(t, id)
	if g["state"] != "working" || g["pane"] != "T1" || g["session"] != "0" || g["title"] == "" || g["queued_at"] == "" {
		t.Errorf("受理後の queue_get = %v", g)
	}
	if _, ok := g["task"]; ok {
		t.Errorf("受理後の記録に無い task があります: %v", g)
	}
	wantCallerMemo(t, g["note"].(map[string]any))
	a := e.accepted(t)
	if len(a) != 1 || a[0].(map[string]any)["queue_id"] != id || len(e.list(t)) != 0 {
		t.Fatalf("accepted = %v, queue = %v", a, e.list(t))
	}

	// 作業が終わって記録を外したら、出ない。
	e.reg.setState("%1", agent.StateShell)
	e.reg.edit(func(s *pane.Snapshot) { s.At = s.At.Add(time.Second) }) // 受理より後の観測でないと、記録は外れない
	if _, err := e.Queue.ClaimNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a := e.accepted(t); a != nil {
		t.Errorf("作業が終わったあとの accepted = %v", a)
	}
	_, err = e.call(t, "queue_get", `{"queue_id":"`+id+`"}`)
	wantErr(t, err, apperr.NotFound)
}

// reload は queue.json を読み直した Scheduler と Tools に差し替える（サーバーの再起動）。
func (e *env) reload(t *testing.T) {
	t.Helper()
	q, err := queue.New(queue.Options{Path: e.QueuePath, Clock: e.Clock, Panes: e.reg, Recovered: tasknote.Recover(e.Notes, slog.New(slog.DiscardHandler))})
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
	e := newEnv(t, allWorking)
	id := e.must(t, "dispatch_task", e.task(sweepArgs+","+callerNote))["queue_id"].(string)
	for range 2 {
		wantCallerMemo(t, e.get(t, id)["note"].(map[string]any))
		list := e.list(t)
		if len(list) != 1 || list[0]["state"] != "waiting" {
			t.Fatalf("一覧 = %v", list)
		}
		wantCallerMemo(t, list[0]["note"].(map[string]any))
		e.reload(t)
	}

	run := autorun.New(e.Queue, e.reg, e.Tools.TaskSender(), queue.ClosePane(e.ops), nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	t.Cleanup(func() { cancel(); wait() })
	e.reg.setState("%2", agent.StateIdle)
	run.Observe(e.reg.get())
	testutil.Eventually(t, "受理される", func() bool { return len(e.accepted(t)) == 1 })
	wantCallerMemo(t, e.memo(t, "T2"))
	e.reload(t)
	g := e.get(t, id)
	if g["state"] != "working" || g["pane"] != "T2" {
		t.Errorf("再起動後の queue_get = %v", g)
	}
	wantCallerMemo(t, g["note"].(map[string]any))
}

// Issue #253: 送っている最中にサーバーが止まり、再起動で受理済みと分かった依頼は、note をペインのメモに書く。
func TestTaskNoteWrittenByReconcile(t *testing.T) {
	e := newEnv(t, allWorking)
	id := e.must(t, "dispatch_task", e.task(sweepArgs+","+callerNote))["queue_id"].(string)
	e.reg.setState("%2", agent.StateIdle)
	claim, err := e.Queue.ClaimNext(context.Background())
	if err != nil || claim == nil {
		t.Fatalf("予約できません: %v", err)
	}
	var sending []byte // 送っている最中の queue.json
	_, err = e.Queue.Run(context.Background(), *claim, func(context.Context, queue.Claim) (bool, error) {
		var rerr error
		sending, rerr = os.ReadFile(e.QueuePath)
		return false, rerr
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.QueuePath, sending, 0o600); err != nil {
		t.Fatal(err)
	}
	e.reload(t)
	e.reg.setState("%2", agent.StateWorking)
	if err := e.Queue.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := e.memo(t, "T2")
	wantCallerMemo(t, n)
	if n["accepted_via"] != notes.AcceptedViaTask {
		t.Errorf("accepted_via = %v", n["accepted_via"])
	}
	wantCallerMemo(t, e.get(t, id)["note"].(map[string]any))
}

// Issue #253: repo はサーバーの値、items は呼び出し側、起動時の model・thinking は引数が note より優先する。渡さない引数は note の値が残る。
func TestTaskNoteOverrideRules(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateShell})
	id := e.must(t, "dispatch_task", e.task(sweepArgs+`,"model":"anthropic/arg-model","note":{"repo":"other/repo","items":["x"],"model":"anthropic/note-model","thinking":"low"}`))["queue_id"].(string)
	if g := e.get(t, id)["note"].(map[string]any); g["model"] != "anthropic/arg-model" || g["thinking"] != "low" {
		t.Errorf("受理後の queue_get の note = %v", g)
	}
	n := e.memo(t, "T1")
	if n["repo"] != "ousiassllc/swarm-console" || !reflect.DeepEqual(n["items"], []any{"x"}) || n["model"] != "anthropic/arg-model" || n["thinking"] != "low" {
		t.Errorf("memo = %v", n)
	}

	// items の null は、サーバーが作る items を入れずに消す。
	e = newEnv(t, allWorking)
	id = e.must(t, "dispatch_task", e.task(sweepArgs+`,"note":{"items":null}`))["queue_id"].(string)
	note := e.get(t, id)["note"].(map[string]any)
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
			_, err := e.call(t, "dispatch_task", e.task(sweepArgs+`,"note":`+tc.note))
			wantErr(t, err, tc.code)
			if e.ops.total() != 0 || len(e.list(t)) != 0 || e.accepted(t) != nil {
				t.Errorf("送信 %d 回, 一覧 = %v", e.ops.total(), e.list(t))
			}
		})
	}
}

// Issue #253: note を渡さない依頼（省略・null・{}）の出力は変わらない。
func TestTaskWithoutNoteKeepsOutputs(t *testing.T) {
	for _, extra := range []string{"", `,"note":null`, `,"note":{}`} {
		e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
		id := e.must(t, "dispatch_task", e.task(sweepArgs+extra))["queue_id"].(string)
		_, err := e.call(t, "queue_get", `{"queue_id":"`+id+`"}`)
		wantErr(t, err, apperr.NotFound)
		if text, err := e.call(t, "queue_list", `{}`); err != nil || text != `{"queue":[]}` {
			t.Errorf("%q: queue_list = %q %v", extra, text, err)
		}
		waiting := e.must(t, "dispatch_task", e.task(`"skill":"issue-sweep","issues":[9]`+extra))["queue_id"].(string)
		list := e.list(t)
		if len(list) != 1 {
			t.Fatalf("一覧 = %v", list)
		}
		keys := []string{}
		for k := range e.get(t, waiting) {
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
	e.ops.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	e.ops.seq = []pane.DispatchResult{notAccepted, accepted}
	e.ops.onClose = func() { // 1 回目の送信で保存したメモを消す。残るのは再送で保存したものだけ
		if _, err := e.Notes.Set(context.Background(), "%1", map[string]json.RawMessage{"from": []byte("null"), "started_by": []byte("null"), "items": []byte("null"), "next": []byte("null"), "repo": []byte("null")}); err != nil {
			t.Error(err)
		}
	}
	m := e.must(t, "dispatch_task", e.task(sweepArgs+","+callerNote))
	if m["state"] != "working" || e.ops.total() != 2 {
		t.Fatalf("再送 = %v, 送信 %d 回", m, e.ops.total())
	}
	id := m["queue_id"].(string)
	wantCallerMemo(t, e.memo(t, "T1"))
	wantCallerMemo(t, e.get(t, id)["note"].(map[string]any))

	e = newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.ops.CloseRes = pane.CloseResult{OK: true, State: agent.StateShell}
	e.ops.seq = []pane.DispatchResult{notAccepted, notAccepted}
	id = e.must(t, "dispatch_task", e.task(sweepArgs+","+callerNote))["queue_id"].(string)
	g := e.get(t, id)
	if g["state"] != "failed" {
		t.Fatalf("queue_get = %v", g)
	}
	wantCallerMemo(t, g["note"].(map[string]any))
}

// 許可されていないセッションには、受理済みの依頼も出ない。
func TestAcceptedNoteIsScopedBySession(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	id := e.must(t, "dispatch_task", e.task(sweepArgs+","+callerNote))["queue_id"].(string)
	stranger := opsClient
	stranger.AllowedSessions = []string{"1"}
	text, err := e.callAs(t, stranger, toolkit.EndpointOps, "queue_list", `{}`)
	if err != nil || text != `{"queue":[]}` {
		t.Errorf("queue_list = %q %v", text, err)
	}
	_, err = e.callAs(t, stranger, toolkit.EndpointOps, "queue_get", `{"queue_id":"`+id+`"}`)
	wantErr(t, err, apperr.NotFound)
}
