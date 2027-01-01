package tasktests_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// comment のどこに書いても、単語としての --base / --base= は invalid_args（field=comment）。何も送らず、キューにも入れない。
// --baseline のような別の語は当たらない。command 側の --base（base 引数）は今までどおり付く。
func TestCommentRejectsBaseFlagAnywhere(t *testing.T) {
	for _, comment := range []string{
		"--base evil", "--base=evil", "先頭ではない --base main", "1 行目\n--base=x\n3 行目", "(--base)", "--single-pr --base main", "文末は --base",
	} {
		e := taskenv.NewEnv(t, taskenv.AllFree())
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1],"comment":`+strconv.Quote(comment)))
		if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "comment" {
			t.Errorf("comment %q: details = %v", comment, d)
		}
		if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
			t.Errorf("comment %q: 送った・キューに入れた", comment)
		}
	}
	// base 引数が無くても、merge-closeout の comment でも同じ。
	e := taskenv.NewEnv(t, taskenv.AllFree())
	_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":5,"head":"0123456789abcdef0123456789abcdef01234567","comment":"--base=main"`))
	if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "comment" {
		t.Errorf("merge-closeout: details = %v", d)
	}
	for comment, wantCmd := range map[string]string{
		"--baseline を見る": "/issue-sweep #1 --baseline --base main",
		"--base-dir=x":   "/issue-sweep #1 --base main",
		"--basement":     "/issue-sweep #1 --basement --base main",
		"rebase--base":   "/issue-sweep #1 --base main",
		"x--base-y を使う":  "/issue-sweep #1 --base main",
	} {
		e = taskenv.NewEnv(t, taskenv.AllFree())
		m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1],"base":"main","comment":`+strconv.Quote(comment)))
		if got := strings.SplitN(m["sent"].(string), "\n", 2)[0]; got != wantCmd {
			t.Errorf("comment %q: command = %q, want %q", comment, got, wantCmd)
		}
	}
}

// idle のペインは、いまの作業フォルダが引数の cwd と同じときだけ使う。違えば選ばず次の空きへ、空きが無ければ待つ（cd は送らない）。
func TestIdlePaneNeedsSameCwdAsArgument(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle, "T3": agent.StateShell})
	e.Reg.SetPaneCwd("%1", "/somewhere/else")
	e.Reg.SetPaneCwd("%3", "/somewhere/else") // shell は cwd を問わない（起動時に cd する）
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[1]`)); m["pane"] != "T2" || e.Rec.Count("%1") != 0 {
		t.Errorf("cwd の違う idle の T1 を飛ばして T2 のはず: %v", m)
	}
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[2]`)); m["pane"] != "T3" {
		t.Errorf("次の空きは shell の T3 のはず: %v", m)
	}
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[3]`))
	if m["state"] != "waiting" || m["pane"] != nil || e.Rec.Count("%1") != 0 {
		t.Errorf("空きは cwd の違う idle だけなので待つはず: %v", m)
	}
	// 作業フォルダがそろえば、待ちが流れる。
	e.Reg.SetPaneCwd("%1", e.Cwd)
	c, err := e.Queue.ClaimNext(t.Context())
	if err != nil || c == nil || c.Ref.Pos != "T1" || c.Entry.ID != m["queue_id"] {
		t.Fatalf("ClaimNext = %+v %v", c, err)
	}
	for _, call := range e.Rec.Args {
		if strings.Contains(call.Text, "cd ") && call.Cwd == "/somewhere/else" {
			t.Errorf("別のフォルダを cwd にして送った: %+v", call)
		}
	}
}

// failed は消せる（ok: true）。消すとそのキーはすぐ重複判定から外れ、消さない failed は一覧と重複判定に残る。
func TestQueueCancelFailed(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	e.Rec.Res = pane.DispatchResult{Sent: true}
	id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))["queue_id"].(string)
	other := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[9]`))["queue_id"].(string)
	if got := e.List(t); len(got) != 2 || got[0]["state"] != "failed" {
		t.Fatalf("一覧 = %v", got)
	}
	_, err := e.Call(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	taskenv.WantErr(t, err, apperr.DuplicateRequest)
	c := e.Must(t, "queue_cancel", `{"queue_id":"`+id+`"}`)
	if c["ok"] != true || c["canceled"] != true || c["queue_id"] != id {
		t.Errorf("failed の取り消し = %v", c)
	}
	if got := e.List(t); len(got) != 1 || got[0]["queue_id"] != other {
		t.Errorf("一覧 = %v", got)
	}
	_, err = e.Call(t, "queue_cancel", `{"queue_id":"`+id+`"}`)
	taskenv.WantErr(t, err, apperr.NotFound)
	_, err = e.Call(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[9]`)) // 消していない failed は重複のまま
	taskenv.WantErr(t, err, apperr.DuplicateRequest)
	e.Rec.Mu.Lock()
	e.Rec.Res = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	e.Rec.Mu.Unlock()
	if m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs)); m["accepted"] != true { // 消した鍵はすぐ出し直せる
		t.Errorf("出し直し = %v", m)
	}
}

// 受理されてペインが作業中（working・asking・stalled）の依頼は、消さずに ok: false・state: working・pane。omp には何も送らない。
func TestQueueCancelRefusesWhileAgentIsBusy(t *testing.T) {
	for _, st := range []agent.State{agent.StateWorking, agent.StateAsking, agent.StateStalled} {
		t.Run(string(st), func(t *testing.T) {
			e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
			id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))["queue_id"].(string)
			e.Reg.SetState("%1", st)
			c := e.Must(t, "queue_cancel", `{"queue_id":"`+id+`"}`)
			if c["ok"] != false || c["canceled"] != false || c["state"] != "working" || c["pane"] != "T1" {
				t.Errorf("取り消し = %v", c)
			}
			if e.Rec.Total() != 1 {
				t.Errorf("Ops の呼び出し = %d（取り消しは何も送らない）", e.Rec.Total())
			}
		})
	}
}
