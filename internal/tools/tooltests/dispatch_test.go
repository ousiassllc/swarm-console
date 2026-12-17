package tooltests_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

const dispatchOK = `"agent":"omp","task":"#982 を直す","profile":"fix","command":"/issue-sweep #982"`

func wantSent(f *toolstest.Fixture, pos string) string {
	return "/issue-sweep #982\n\n## やること\n#982 を直す\n\n## 条件\n- 報告は " +
		filepath.Join(f.Cfg.ReportDir, pos+".md") + " に書く\n- 小さく直す\n"
}

func TestDispatchIdle(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	m := mustCall(t, f, "dispatch", `{"pane":"T1",`+dispatchOK+`,"cwd":"/ignored/for/idle","note":{"from":"agent-b","items":["#982"]}}`)
	if m["sent"] != wantSent(f, "T1") || m["ok"] != true || m["started"] != false || m["accepted"] != true || m["note_saved"] != true {
		t.Errorf("dispatch = %v", m)
	}
	if f.Ops.LastDispatch.Text != wantSent(f, "T1") || f.Ops.LastDispatch.Agent != "omp" || f.Ops.LastDispatch.Cwd != "" {
		t.Errorf("Ops への引数 = %+v", f.Ops.LastDispatch)
	}
	if n, ok := f.Notes.Get("%1"); !ok || n.From != "agent-b" {
		t.Errorf("メモが保存されていません: %+v", n)
	}
}

func TestDispatchShellStartsPane(t *testing.T) {
	f := toolstest.New(t)
	cwd := filepath.Join(f.Root, "wt")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	f.Ops.DispatchRes = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Started: true, Sent: true}
	m := mustCall(t, f, "dispatch", `{"pane":"B1",`+dispatchOK+`,"cwd":"`+cwd+`","title":"funid #982"}`)
	if m["started"] != true || m["note_saved"] != false {
		t.Errorf("dispatch = %v", m)
	}
	if got := f.Ops.LastDispatch; got.Cwd != cwd || got.Title != "funid #982" {
		t.Errorf("Ops への引数 = %+v", got)
	}
	if text := mustCall(t, f, "dispatch", `{"pane":"B1",`+dispatchOK+`,"cwd":"`+cwd+`","title":"t","extra_rules":["追加の条件"]}`)["sent"].(string); !strings.HasSuffix(text, "- 追加の条件\n") {
		t.Errorf("extra_rules が末尾に入っていません: %q", text)
	}
}

// 事前検証で 1 つでも落ちたら、何も送らず、メモも保存しない。
func TestDispatchPreflightSendsAndSavesNothing(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: true}
	secret := "ghp_" + strings.Repeat("Z9y8", 8)
	cases := []struct {
		name, args string
		code       apperr.Code
		field      string
	}{
		{"秘密を含む note", `{"pane":"T1",` + dispatchOK + `,"note":{"memo":"` + secret + `"}}`, apperr.SecretDetected, "memo"},
		{"不正な note", `{"pane":"T1",` + dispatchOK + `,"note":{"nope":"x"}}`, apperr.InvalidArgs, "nope"},
		{"task の制御文字", `{"pane":"T1","agent":"omp","profile":"fix","task":"a\u001bb","note":{"from":"x"}}`, apperr.ForbiddenControlChar, ""},
		{"全文が 8000 字超", `{"pane":"T1","agent":"omp","profile":"fix","task":"` + strings.Repeat("あ", 8000) + `","note":{"from":"x"}}`, apperr.TextTooLong, ""},
		{"command の改行", `{"pane":"T1","agent":"omp","profile":"fix","task":"x","command":"/a\n/b"}`, apperr.ForbiddenControlChar, "command"},
		{"extra_rules の改行", `{"pane":"T1","agent":"omp","profile":"fix","task":"x","extra_rules":["a\nb"]}`, apperr.ForbiddenControlChar, "extra_rules"},
		{"shell に cwd なし", `{"pane":"B1",` + dispatchOK + `,"title":"t","note":{"from":"x"}}`, apperr.InvalidArgs, "cwd"},
		{"shell に title なし", `{"pane":"B1",` + dispatchOK + `,"cwd":"` + f.Root + `","note":{"from":"x"}}`, apperr.InvalidArgs, "title"},
		{"許可外の cwd", `{"pane":"B1",` + dispatchOK + `,"cwd":"/etc","title":"t","note":{"from":"x"}}`, apperr.ForbiddenPath, "cwd"},
		{"存在しないペイン", `{"pane":"Z9",` + dispatchOK + `,"note":{"from":"x"}}`, apperr.PaneNotFound, ""},
	}
	for _, c := range cases {
		_, err := call(t, f, "dispatch", c.args)
		d := wantCode(t, err, c.code)
		if c.field != "" && d["field"] != c.field {
			t.Errorf("%s: details = %v", c.name, d)
		}
		if strings.Contains(toolkit.ErrorText(err), secret) {
			t.Errorf("%s: エラー本文に秘密が出ています", c.name)
		}
	}
	if f.Ops.Called() {
		t.Errorf("事前検証で落ちたのに送信が行われました: %v", f.Ops.Calls)
	}
	if ids := f.Notes.ActiveIDs(); len(ids) != 0 {
		t.Errorf("事前検証で落ちたのにメモが保存されました: %v", ids)
	}
}

// Ops が拒否（invalid_state）したときはメモを保存しない。送信後に受理されなかったときは保存する（P-23）。
func TestDispatchNoteSavedOnlyAfterSending(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.Err = apperr.New(apperr.InvalidState, "state", "working")
	_, err := call(t, f, "dispatch", `{"pane":"B2",`+dispatchOK+`,"note":{"from":"x"}}`)
	wantCode(t, err, apperr.InvalidState)
	if ids := f.Notes.ActiveIDs(); len(ids) != 0 {
		t.Fatalf("拒否されたのにメモが保存されました: %v", ids)
	}
	f.Ops.Err = nil
	f.Ops.DispatchRes = pane.DispatchResult{OK: false, State: agent.StateIdle, Accepted: false, Sent: true}
	m := mustCall(t, f, "dispatch", `{"pane":"T1",`+dispatchOK+`,"note":{"from":"x"}}`)
	if m["ok"] != false || m["accepted"] != false || m["note_saved"] != true {
		t.Errorf("受理されなかった dispatch = %v", m)
	}
	if n, ok := f.Notes.Get("%1"); !ok || n.From != "x" {
		t.Errorf("送信後にメモが保存されていません: %+v", n)
	}
}

func TestDispatchKeyOrder(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	text, err := call(t, f, "dispatch", `{"pane":"T1","agent":"omp","task":"x","profile":"fix"}`)
	if err != nil {
		t.Fatal(err)
	}
	prev := -1
	for _, k := range []string{`"ok"`, `"state"`, `"accepted"`, `"started"`, `"sent"`, `"note_saved"`} {
		i := strings.Index(text, k)
		if i <= prev {
			t.Fatalf("キー %s の位置が不正: %s", k, text)
		}
		prev = i
	}
}

// shell のペインで起動に失敗したときは何も送っていないので、sent は空でメモも保存しない。
func TestDispatchShellStartFailureSendsNothing(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: false, State: agent.StateShell, Started: false}
	m := mustCall(t, f, "dispatch", `{"pane":"B1",`+dispatchOK+`,"cwd":"`+f.Root+`","title":"t","note":{"from":"x"}}`)
	if m["ok"] != false || m["sent"] != "" || m["note_saved"] != false || m["started"] != false {
		t.Errorf("dispatch = %v", m)
	}
	if ids := f.Notes.ActiveIDs(); len(ids) != 0 {
		t.Errorf("送っていないのにメモが保存されました: %v", ids)
	}
}

// スナップショットは shell と見ていたが、実際は idle で貼り付けられたとき（Started=false・Sent=true）も、
// sent を返しメモを保存する（P-23）。
func TestDispatchStaleShellSnapshotButSent(t *testing.T) {
	f := toolstest.New(t)
	cwd := filepath.Join(f.Root, "wt")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	f.Ops.DispatchRes = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Started: false, Sent: true}
	m := mustCall(t, f, "dispatch", `{"pane":"B1",`+dispatchOK+`,"cwd":"`+cwd+`","title":"t","note":{"from":"x"}}`)
	if m["sent"] != wantSent(f, "B1") || m["note_saved"] != true || m["started"] != false {
		t.Errorf("dispatch = %v", m)
	}
	if n, ok := f.Notes.Get("%3"); !ok || n.From != "x" {
		t.Errorf("メモが保存されていません: %+v", n)
	}
}

// Issue #175: profile=merge は共通の条件を付けず、merge の条件 → extra_rules の順で組み立てる。command は呼び出し側が書いたまま（サーバーは足さない）。
func TestDispatchMergeProfileOmitsCommonRules(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	m := mustCall(t, f, "dispatch", `{"pane":"T1","agent":"omp","task":"PR #5 をマージする","profile":"merge",`+
		`"command":"/merge-closeout 5 --head 0123456789abcdef0123456789abcdef01234567","extra_rules":["追加"]}`)
	want := "/merge-closeout 5 --head 0123456789abcdef0123456789abcdef01234567\n\n## やること\nPR #5 をマージする\n\n## 条件\n" +
		"- マージだけする。報告は " + filepath.Join(f.Cfg.ReportDir, "T1.md") + " に書く\n- 追加\n"
	if m["sent"] != want || f.Ops.LastDispatch.Text != want {
		t.Errorf("merge の指示文\n got=%q\nwant=%q", m["sent"], want)
	}
}

// Issue #175: merge 以外の profile で command のトークンのどれかが /merge-closeout なら、何も送らず merge_profile_required。自動では profile を切り替えない。
func TestDispatchMergeCommandNeedsMergeProfile(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: true}
	for _, command := range []string{"/merge-closeout 5 --head abc", "/merge-closeout", "  /merge-closeout\t5", "/issue-sweep /merge-closeout", "/issue-sweep #1  /merge-closeout 5 --head abc"} {
		args, _ := json.Marshal(map[string]any{"pane": "T1", "agent": "omp", "task": "x", "profile": "fix", "command": command, "note": map[string]any{"from": "x"}})
		_, err := call(t, f, "dispatch", string(args))
		d := wantCode(t, err, apperr.MergeProfileRequired)
		if d["field"] != "command" {
			t.Errorf("%q: details = %v", command, d)
		}
		if got := apperr.As(err).Message(); got != "マージは profile=merge で頼んでね" {
			t.Errorf("message = %q", got)
		}
	}
	if f.Ops.Called() {
		t.Errorf("送信が行われました: %v", f.Ops.Calls)
	}
	if ids := f.Notes.ActiveIDs(); len(ids) != 0 {
		t.Errorf("メモが保存されました: %v", ids)
	}
	// 別のスラッシュコマンド・語の途中は、このガードの対象ではない。task・extra_rules の本文は見ない。
	for _, command := range []string{"/issue-sweep #1", "/merge-closeout2 1", "/issue-sweep x/merge-closeout"} {
		args, _ := json.Marshal(map[string]any{"pane": "T1", "agent": "omp", "task": "x", "profile": "fix", "command": command})
		if _, err := call(t, f, "dispatch", string(args)); err != nil {
			t.Errorf("%q: %v", command, err)
		}
	}
	body, _ := json.Marshal(map[string]any{"pane": "T1", "agent": "omp", "task": "/merge-closeout 5 を参考にする", "profile": "fix",
		"command": "/issue-sweep #1", "extra_rules": []string{"/merge-closeout は使わない"}})
	if _, err := call(t, f, "dispatch", string(body)); err != nil {
		t.Errorf("task・extra_rules の /merge-closeout でエラーになった: %v", err)
	}
}

// Issue #224: pr-flow-merge（通常マージを許す profile）は dispatch_task の skill=pr-flow が --merge と正しい head で選ぶ。手動の dispatch で指定したら invalid_args（field: profile）で、何も送らず何も保存しない。
func TestDispatchRejectsPRFlowMergeProfile(t *testing.T) {
	f := toolstest.New(t)
	f.Ops.DispatchRes = pane.DispatchResult{OK: true, State: agent.StateWorking, Accepted: true, Sent: true}
	_, err := call(t, f, "dispatch", `{"pane":"T1","agent":"omp","task":"マージして","profile":"pr-flow-merge","command":"/pr-flow #5 --merge","note":{"from":"x"}}`)
	if d := wantCode(t, err, apperr.InvalidArgs); d["field"] != "profile" {
		t.Errorf("details = %v", d)
	}
	if f.Ops.Called() {
		t.Errorf("送信が行われました: %v", f.Ops.Calls)
	}
	if ids := f.Notes.ActiveIDs(); len(ids) != 0 {
		t.Errorf("メモが保存されました: %v", ids)
	}
	// 同じ手動の dispatch でも、pr-flow（マージ禁止）の profile は今までどおり通る。
	mustCall(t, f, "dispatch", `{"pane":"T1","agent":"omp","task":"レビューして","profile":"pr-flow","command":"/pr-flow #5"}`)
}
