package tasktests_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// 空きがあれば、応答にすぐ queue_id・選んだ pane・sent 全文が入る。無ければ queue_id と waiting だけ。
func TestDispatchTaskResponseSentAndWaiting(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T2": agent.StateIdle})
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	id, _ := m["queue_id"].(string)
	if !queue.ValidID(id) || m["pane"] != "T2" || m["ok"] != true || m["accepted"] != true || m["state"] != "working" || m["started"] != false {
		t.Fatalf("応答 = %v", m)
	}
	if sent, _ := m["sent"].(string); !strings.HasPrefix(sent, "/issue-sweep #172 #173 --base main\n\n## やること\n") || !strings.Contains(sent, "## 条件\n") {
		t.Errorf("sent = %q", m["sent"])
	}
	if m["note_saved"] != true {
		t.Errorf("note_saved = %v", m["note_saved"])
	}
	// 受理されたので一覧から外れ、ペインの state（working）が作業中を表す。
	if l := e.List(t); len(l) != 0 {
		t.Errorf("受理のあとも一覧にあります: %v", l)
	}
	w := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[300]`))
	if !queue.ValidID(w["queue_id"].(string)) || w["state"] != "waiting" || w["position"] != float64(1) || w["ok"] != true {
		t.Errorf("waiting の応答 = %v", w)
	}
	for _, k := range []string{"pane", "sent", "accepted"} {
		if _, ok := w[k]; ok {
			t.Errorf("waiting の応答に %s があります: %v", k, w)
		}
	}
}

func TestWaitFalseFailsFastWithoutFreePane(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	_, err := e.Call(t, "dispatch_task", e.Task(taskenv.SweepArgs+`,"wait":false`))
	taskenv.WantErr(t, err, apperr.NoFreePane)
	if len(e.List(t)) != 0 || e.Rec.Total() != 0 {
		t.Errorf("キューに残った・送った: %v", e.List(t))
	}
	// wait の既定は true。comment に wait: false と書いても見ない。
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1],"comment":"wait: false で。wait=false"`))
	if m["state"] != "waiting" {
		t.Errorf("state = %v", m["state"])
	}
	m = e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[2],"wait":true`))
	if m["state"] != "waiting" || len(e.List(t)) != 2 {
		t.Errorf("wait:true の応答 = %v", m)
	}
	// wait: false でも空きがあれば流れる。
	e = taskenv.NewEnv(t, map[string]agent.State{"B4": agent.StateShell})
	if m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+`,"wait":false`)); m["pane"] != "B4" {
		t.Errorf("pane = %v", m["pane"])
	}
}

// T1→T2→T3→T4→B1→B2→B3→B4 の順で、shell と idle を区別せず、いちばん若いものを選ぶ。
func TestPaneSelectionOrderIgnoresShellVsIdle(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{
		"T2": agent.StateIdle, "T4": agent.StateShell, "B1": agent.StateIdle, "B3": agent.StateShell, "B4": agent.StateIdle,
	})
	var got []string
	for i := 1; i <= 5; i++ {
		m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[`+string(rune('0'+i))+`]`))
		p, _ := m["pane"].(string)
		got = append(got, p)
	}
	if want := "T2 T4 B1 B3 B4"; strings.Join(got, " ") != want {
		t.Errorf("選ばれた順 = %v, want %s", got, want)
	}
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[6]`)); m["state"] != "waiting" {
		t.Errorf("6 件目 = %v", m)
	}
}

func TestShellPaneStartsWithModelAndThinkingOnlyWhenGiven(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateShell, "T2": agent.StateIdle})
	e.Rec.Res.Started = true
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[7]`))
	if m["pane"] != "T1" || m["started"] != true || m["model"] != nil || m["thinking"] != nil || m["start_command"] != nil {
		t.Errorf("応答 = %v", m)
	}
	got := e.Rec.Last()
	if got.Cwd != e.Cwd || got.Title != "swarm-console bug-fix-wt #7" || got.Agent != "omp" || !got.Start.IsZero() {
		t.Errorf("Ops への引数 = %+v", got)
	}
	// 指定すると起動に渡り、応答にも出る。
	e = taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateShell})
	e.Rec.Res.Started = true
	e.Rec.Res.StartCommand = "omp --model=anthropic/claude-opus-5-5 --thinking=xhigh"
	m = e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[7],"model":"anthropic/claude-opus-5-5","thinking":"xhigh","title":"t"`))
	if m["model"] != "anthropic/claude-opus-5-5" || m["thinking"] != "xhigh" || m["start_command"] != e.Rec.Res.StartCommand {
		t.Errorf("指定の応答 = %v", m)
	}
	if got := e.Rec.Last(); got.Title != "t" || got.Start != (agent.StartOptions{Model: "anthropic/claude-opus-5-5", Thinking: "xhigh"}) {
		t.Errorf("指定 = %+v", got)
	}
	// 起動済み（idle）のペインに起動時の指定は効かないので、渡さない（start_options_not_applicable にならない）。
	e = taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[7],"model":"m","thinking":"high"`)); m["pane"] != "T1" || m["accepted"] != true {
		t.Errorf("idle の応答 = %v", m)
	}
	if got := e.Rec.Last(); !got.Start.IsZero() {
		t.Errorf("idle に起動時の指定を渡しました: %+v", got.Start)
	}
	for field, c := range map[string]struct {
		extra string
		code  apperr.Code
	}{"model": {`"model":"a b"`, apperr.InvalidModel}, "thinking": {`"thinking":"HIGH"`, apperr.InvalidThinking}} {
		_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[8],`+c.extra))
		if d := taskenv.WantErr(t, err, c.code); d["field"] != field {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	// claude も省略したら何も付けない。
	e = taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateShell})
	e.Must(t, "dispatch_task", strings.Replace(e.Task(`"skill":"bug-fix-wt","issues":[7]`), `"agent":"omp"`, `"agent":"claude"`, 1))
	if got := e.Rec.Last(); !got.Start.IsZero() || got.Agent != "claude" {
		t.Errorf("claude = %+v", got)
	}
}

// 空きの idle はそのエージェントが起動しているペインだけ（別のエージェントの idle へは送れない）。
func TestIdlePaneOfOtherAgentIsNotFree(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	e.Reg.Snap.Panes[0].Agent = "claude"
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	if m["pane"] != "T2" {
		t.Errorf("pane = %v", m["pane"])
	}
}

// メモ（repo・items。FR-NOTE-2）は送信後に保存する。model・thinking を省略して起動したときは、メモに書かない。
func TestNoteSavedAfterSend(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T3": agent.StateShell})
	e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	n, ok := e.Notes.Get("%1")
	if !ok || n.Repo != "ousiassllc/swarm-console" || strings.Join(n.Items, ",") != "#172,#173" {
		t.Fatalf("メモ = %+v", n)
	}
	e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":175,"head":"`+strings.Repeat("a", 40)+`"`))
	n, ok = e.Notes.Get("%3")
	if !ok || strings.Join(n.Items, ",") != "PR #175" || n.Model != "" || n.Thinking != "" {
		t.Fatalf("shell のメモ = %+v", n)
	}
	// 送れなかった（Sent: false）ときはメモを残さない。
	e = taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateShell})
	e.Rec.Res = pane.DispatchResult{OK: false, State: agent.StateShell}
	m := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
	if _, ok := e.Notes.Get("%1"); ok || m["sent"] != nil || m["note_saved"] != nil {
		t.Errorf("送っていないのにメモ・sent があります: %v", m)
	}
}

// accepted: false でペインを閉じられなければ、再送せず failed（close_failed）。送信のエラーはそのコードで failed。
// どちらも予約を解除し、エラー（または state: failed）を返す。
func TestNotAcceptedAndSendErrorBecomeFailed(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	e.Rec.Res = pane.DispatchResult{OK: false, State: agent.StateIdle, Sent: true}
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))
	if m["state"] != "failed" || m["accepted"] != false || m["ok"] != false {
		t.Errorf("accepted:false の応答 = %v", m)
	}
	if g := e.Get(t, m["queue_id"].(string)); g["reason"] != queue.ReasonCloseFailed {
		t.Errorf("閉じられなかった依頼 = %v", g)
	}
	e.Rec.Mu.Lock()
	e.Rec.Err = apperr.New(apperr.TmuxError)
	e.Rec.Mu.Unlock()
	_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[2]`))
	d := taskenv.WantErr(t, err, apperr.TmuxError)
	id, _ := d["queue_id"].(string)
	got := e.Get(t, id)
	if got["state"] != "failed" || got["reason"] != string(apperr.TmuxError) || got["failed_at"] == nil {
		t.Errorf("failed の依頼 = %v", got)
	}
	states := []string{}
	for _, it := range e.List(t) {
		states = append(states, it["state"].(string))
	}
	if strings.Join(states, ",") != "failed,failed" {
		t.Errorf("一覧の state = %v", states)
	}
	// 予約は解除されている（同じ T1・T2 が空きに戻り、別の依頼が流れる）。failed の依頼は 7 日、重複になる。
	e.Rec.Mu.Lock()
	e.Rec.Err, e.Rec.Res = nil, pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	e.Rec.Mu.Unlock()
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[3]`)); m["pane"] != "T1" {
		t.Errorf("failed のあとの空き = %v", m)
	}
	_, err = e.Call(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[1]`))
	if d := taskenv.WantErr(t, err, apperr.DuplicateRequest); d["state"] != "failed" || !queue.ValidID(d["queue_id"].(string)) {
		t.Errorf("failed の重複 = %v", d)
	}
}

func TestDuplicateReturnsExistingQueueIDAndPane(t *testing.T) {
	e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	working := e.Must(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[172,173]`))
	waiting := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[5]`))
	if waiting["state"] != "waiting" {
		t.Fatal(waiting)
	}
	// 作業中: queue_id と pane。issues の順序・comment・title・base が違っても同じ依頼。
	_, err := e.Call(t, "dispatch_task", e.Task(`"skill":"issue-sweep","issues":[173,172],"comment":"別","title":"x","base":"develop"`))
	if d := taskenv.WantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != working["queue_id"] || d["pane"] != "T1" {
		t.Errorf("作業中の重複 = %v", d)
	}
	// 待ち中: queue_id。取り消してから出し直せる。
	_, err = e.Call(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[5],"comment":"違う"`))
	if d := taskenv.WantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != waiting["queue_id"] || d["state"] != "waiting" {
		t.Errorf("待ち中の重複 = %v", d)
	}
	if c := e.Must(t, "queue_cancel", `{"queue_id":"`+waiting["queue_id"].(string)+`"}`); c["canceled"] != true {
		t.Fatal(c)
	}
	if m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[5]`)); m["state"] != "waiting" || m["queue_id"] == waiting["queue_id"] {
		t.Errorf("出し直し = %v", m)
	}
	// 重複は何も送らない（送信は最初の 1 回だけ）。
	if e.Rec.Total() != 1 {
		t.Errorf("送信 = %d 回", e.Rec.Total())
	}
	// merge-closeout の重複は pr で見る。
	sha := strings.Repeat("c", 40)
	m := e.Must(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":175,"head":"`+sha+`"`))
	_, err = e.Call(t, "dispatch_task", e.Task(`"skill":"merge-closeout","pr":175,"head":"`+strings.Repeat("d", 40)+`","close":"#1"`))
	if d := taskenv.WantErr(t, err, apperr.DuplicateRequest); d["queue_id"] != m["queue_id"] {
		t.Errorf("merge の重複 = %v", d)
	}
}

func TestCwdIsValidatedBeforeQueueing(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllFree())
	other := t.TempDir()
	for name, cwd := range map[string]string{"許可外": other, "存在しない": e.Root + "/nope"} {
		b, _ := json.Marshal(cwd)
		_, err := e.Call(t, "dispatch_task", `{"repo":"o/r","agent":"omp","skill":"issue-sweep","issues":[1],"cwd":`+string(b)+`}`)
		taskenv.WantErr(t, err, apperr.ForbiddenPath)
		_ = name
	}
	_, err := e.Call(t, "dispatch_task", `{"repo":"o/r","agent":"omp","skill":"issue-sweep","issues":[1]}`)
	if d := taskenv.WantErr(t, err, apperr.InvalidArgs); d["field"] != "cwd" {
		t.Errorf("details = %v", d)
	}
	if e.Rec.Total() != 0 || len(e.List(t)) != 0 {
		t.Errorf("送った・キューに入れた: %d / %v", e.Rec.Total(), e.List(t))
	}
}

// 引数・指示文の検証に落ちた依頼は、空きが無くてもキューに乗せない（送れない依頼を待たせない）。
func TestInvalidRequestsAreNeverQueued(t *testing.T) {
	e := taskenv.NewEnv(t, taskenv.AllWorking)
	for name, extra := range map[string]string{
		"repo なし":       `"repo":""`,
		"repo の形":       `"repo":"not a repo"`,
		"base の形":       `"skill":"issue-sweep","issues":[1],"base":"-x y"`,
		"comment の制御文字": `"skill":"issue-sweep","issues":[1],"comment":"a\u001bb"`,
		"全文が 8000 字超":   `"skill":"issue-sweep","issues":[1],"comment":"` + strings.Repeat("あ", 4000) + `\n` + strings.Repeat("あ", 4000) + `"`,
		"agent":         `"skill":"issue-sweep","issues":[1],"agent":"vim"`,
		"未知のキー":         `"skill":"issue-sweep","issues":[1],"profile":"merge"`,
	} {
		args := e.Task(extra)
		if name == "repo なし" {
			args = e.Task(`"skill":"issue-sweep","issues":[1]`)
			args = strings.Replace(args, `"repo":"ousiassllc/swarm-console"`, extra, 1)
		}
		if _, err := e.Call(t, "dispatch_task", args); err == nil {
			t.Errorf("%s: 成功しました（%s）", name, args)
		}
	}
	if len(e.List(t)) != 0 {
		t.Errorf("キューに入っています: %v", e.List(t))
	}
}
