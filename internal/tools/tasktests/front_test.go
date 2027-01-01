package tasktests_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// fixTask は bug-fix-wt の依頼を出して queue_id を返す（スイープ系の 1 本ずつ制限に当たらない）。extra は front などの追加の引数。
func fixTask(t *testing.T, e *taskenv.Env, issue int, extra string) string {
	t.Helper()
	args := `"skill":"bug-fix-wt","issues":[` + strconv.Itoa(issue) + `]`
	if extra != "" {
		args += "," + extra
	}
	return e.Must(t, "dispatch_task", e.Task(args))["queue_id"].(string)
}

// listIDs は queue_list の queue_id を並び順のまま返す。
func listIDs(t *testing.T, e *taskenv.Env) []string {
	t.Helper()
	var ids []string
	for _, it := range e.List(t) {
		ids = append(ids, it["queue_id"].(string))
	}
	return ids
}

// drain は T1・T2… を 1 つずつ idle にして ClaimNext し、流れた依頼の queue_id を順に返す（n 件）。
func drain(t *testing.T, e *taskenv.Env, n int) []string {
	t.Helper()
	var got []string
	for i := 1; i <= n; i++ {
		e.Reg.SetState("%"+strconv.Itoa(i), agent.StateIdle)
		c, err := e.Queue.ClaimNext(t.Context())
		if err != nil || c == nil {
			t.Fatalf("%d 件目の ClaimNext = %+v, %v", i, c, err)
		}
		got = append(got, c.Entry.ID)
	}
	return got
}

// front: true の依頼は、順番待ちの先頭に入る。front が 2 件なら入れた順。
func TestFrontGoesToHeadOfQueue(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	a, b := fixTask(t, e, 1, ""), fixTask(t, e, 2, "")
	f := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[3],"front":true`))
	if f["state"] != "waiting" || f["position"] != float64(1) {
		t.Fatalf("front の応答 = %v", f)
	}
	front := f["queue_id"].(string)
	if want := []string{front, a, b}; !slices.Equal(listIDs(t, e), want) {
		t.Fatalf("一覧 = %v, want %v", listIDs(t, e), want)
	}
	for i, it := range e.List(t) {
		if it["position"] != float64(i+1) {
			t.Errorf("%d 件目の position = %v", i, it["position"])
		}
	}
	if got, want := drain(t, e, 3), []string{front, a, b}; !slices.Equal(got, want) {
		t.Errorf("流れた順 = %v, want %v", got, want)
	}
}

func TestTwoFrontsKeepSubmissionOrder(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	a, b := fixTask(t, e, 1, ""), fixTask(t, e, 2, "")
	f1, f2 := fixTask(t, e, 3, `"front":true`), fixTask(t, e, 4, `"front":true`)
	if m := e.Get(t, f2); m["position"] != float64(2) {
		t.Errorf("2 件目の front の position = %v", m["position"])
	}
	if want := []string{f1, f2, a, b}; !slices.Equal(listIDs(t, e), want) {
		t.Fatalf("一覧 = %v, want %v", listIDs(t, e), want)
	}
	if got, want := drain(t, e, 4), []string{f1, f2, a, b}; !slices.Equal(got, want) {
		t.Errorf("流れた順 = %v, want %v", got, want)
	}
	// front:false・省略は作った順（末尾）。
	e = taskenv.NewEnv(t, taskenv.AllWorking)
	a = fixTask(t, e, 1, `"front":false`)
	b = fixTask(t, e, 2, "")
	if want := []string{a, b}; !slices.Equal(listIDs(t, e), want) {
		t.Errorf("一覧 = %v, want %v", listIDs(t, e), want)
	}
}

// front は starting（送信中）の依頼を追い越さない。
func TestFrontDoesNotOvertakeStarting(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.Gate, e.Rec.Entered = make(chan struct{}), make(chan string, 2)
	done := make(chan struct{})
	go func() {
		defer close(done)
		fixTask(t, e, 1, "")
	}()
	<-e.Rec.Entered
	waiting := fixTask(t, e, 2, "")
	front := fixTask(t, e, 3, `"front":true`)
	list := e.List(t)
	if len(list) != 3 || list[0]["state"] != "starting" || list[1]["queue_id"] != front || list[2]["queue_id"] != waiting {
		t.Errorf("一覧 = %v", list)
	}
	if list[0]["position"] != float64(1) || e.Get(t, front)["position"] != float64(2) {
		t.Errorf("position = %v・%v", list[0]["position"], e.Get(t, front)["position"])
	}
	close(e.Rec.Gate)
	<-done
}

func moveFront(t *testing.T, e *taskenv.Env, id string) map[string]any {
	t.Helper()
	return e.Must(t, "queue_move_front", `{"queue_id":"`+id+`"}`)
}

// 正常: 応答は ok・queue_id・position。移したあとの queue_list は position 順。先頭へ入れた依頼よりも前に置く。
func TestQueueMoveFront(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	a, b, c := fixTask(t, e, 1, ""), fixTask(t, e, 2, ""), fixTask(t, e, 3, "")
	m := moveFront(t, e, c)
	if m["ok"] != true || m["queue_id"] != c || m["position"] != float64(1) || len(m) != 3 {
		t.Fatalf("応答 = %v", m)
	}
	if want := []string{c, a, b}; !slices.Equal(listIDs(t, e), want) {
		t.Fatalf("一覧 = %v, want %v", listIDs(t, e), want)
	}
	// 先頭にいるものを先頭へ移しても位置は変わらない。
	if m = moveFront(t, e, c); m["position"] != float64(1) {
		t.Errorf("もう一度 = %v", m)
	}
	// 別の依頼を先頭へ移すと、さきに移した依頼よりも前に来る（front は「入れた順」ではなく、手で回した方が先）。
	if m = moveFront(t, e, b); m["position"] != float64(1) {
		t.Errorf("b = %v", m)
	}
	want := []string{b, c, a}
	if !slices.Equal(listIDs(t, e), want) {
		t.Fatalf("一覧 = %v, want %v", listIDs(t, e), want)
	}
	for i, it := range e.List(t) {
		if it["position"] != float64(i+1) {
			t.Errorf("%d 件目の position = %v", i, it["position"])
		}
	}
	if got := drain(t, e, 3); !slices.Equal(got, want) {
		t.Errorf("流れた順 = %v, want %v", got, want)
	}
}

// starting・failed・受理済みは invalid_state（state つき）。形不正は invalid_args、不明は not_found。
func TestQueueMoveFrontStates(t *testing.T) {
	// starting
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.Gate, e.Rec.Entered = make(chan struct{}), make(chan string, 2)
	done := make(chan string, 1)
	go func() { done <- fixTask(t, e, 1, "") }()
	<-e.Rec.Entered
	startID := e.List(t)[0]["queue_id"].(string)
	_, err := e.Call(t, "queue_move_front", `{"queue_id":"`+startID+`"}`)
	if d := taskenv.WantErr(t, err, apperr.InvalidState); d["state"] != "starting" || d["pane"] != "T1" {
		t.Errorf("starting: details = %v", d)
	}
	close(e.Rec.Gate)
	<-done
	// 受理済み（作業中）
	_, err = e.Call(t, "queue_move_front", `{"queue_id":"`+startID+`"}`)
	if d := taskenv.WantErr(t, err, apperr.InvalidState); d["state"] != "working" || d["pane"] != "T1" {
		t.Errorf("受理済み: details = %v", d)
	}
	// failed
	e = taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	e.Rec.Res = pane.DispatchResult{Sent: true}
	failedID := fixTask(t, e, 1, "")
	if g := e.Get(t, failedID); g["state"] != "failed" {
		t.Fatalf("failed のはず: %v", g)
	}
	_, err = e.Call(t, "queue_move_front", `{"queue_id":"`+failedID+`"}`)
	if d := taskenv.WantErr(t, err, apperr.InvalidState); d["state"] != "failed" {
		t.Errorf("failed: details = %v", d)
	}
	// 形不正・不明
	for _, args := range []string{`{}`, `{"queue_id":"nope"}`, `{"queue_id":"q_ABC"}`, `{"queue_id":""}`} {
		_, err := e.Call(t, "queue_move_front", args)
		taskenv.WantErr(t, err, apperr.InvalidArgs)
	}
	_, err = e.Call(t, "queue_move_front", `{"queue_id":"q_`+"00000000000000000000000000000000"+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
	// 許可外の session からは見えない。
	e = taskenv.NewEnv(t, taskenv.AllWorking)
	id := fixTask(t, e, 1, "")
	stranger := auth.Client{Name: "x", Scope: auth.ScopeOps, AllowedSessions: []string{"1"}}
	_, err = e.CallAs(t, stranger, toolkit.EndpointOps, "queue_move_front", `{"queue_id":"`+id+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
}

// queue_move_front は /ops だけ（/report には出ない）。
func TestQueueMoveFrontScope(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	if _, ok := e.Tools.Lookup(toolkit.EndpointReport, "queue_move_front"); ok {
		t.Error("/report に queue_move_front があります")
	}
	if _, ok := e.Tools.Lookup(toolkit.EndpointOps, "queue_move_front"); !ok {
		t.Error("/ops に queue_move_front がありません")
	}
}
