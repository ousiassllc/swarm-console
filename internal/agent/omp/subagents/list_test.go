package subagents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// Issue #220: 親のセッションの記録と同じ名前のフォルダにあるサブエージェントの記録（jsonl）から、一覧を作る。

var subNow = time.Date(2026, 11, 20, 12, 30, 0, 0, time.UTC)

// subRig は、<root>/<stem>.jsonl を親のセッションの記録とし、サブエージェントの記録は <root>/<stem>/ に置く。
type subRig struct {
	t       *testing.T
	r       Reader
	main    string
	sub     string    // <root>/<stem>/ フォルダ
	started time.Time // omp のプロセスの起動時刻。0 は不明
}

func newSubRig(t *testing.T) *subRig {
	t.Helper()
	root := filepath.Join(t.TempDir(), "--work-dir--")
	stem := "2026-11-20T11-00-00-000Z_aaaa"
	g := &subRig{t: t, main: filepath.Join(root, stem+".jsonl"), sub: filepath.Join(root, stem)}
	if err := os.MkdirAll(g.sub, 0o750); err != nil {
		t.Fatal(err)
	}
	g.write(g.main, `{"type":"session","version":3,"id":"m","timestamp":"`+subTime(time.Hour)+`","cwd":"/work"}`)
	return g
}

func (g *subRig) write(path string, lines ...string) {
	g.t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		g.t.Fatal(err)
	}
}

// subTime は subNow から d 前の時刻（RFC3339）。
func subTime(d time.Duration) string { return subNow.Add(-d).Format(time.RFC3339Nano) }

func sessionLine(parent string, d time.Duration) string {
	return fmt.Sprintf(`{"type":"session","version":3,"id":"s","timestamp":%q,"cwd":"/work","parentSession":%q}`, subTime(d), parent)
}

func asst(d time.Duration, stop string, total int, cost float64) string {
	return fmt.Sprintf(`{"type":"message","id":"m","timestamp":%q,"message":{"role":"assistant","stopReason":%q,"content":[{"type":"text","text":"t"}],"usage":{"totalTokens":%d,"cost":{"total":%g}}}}`,
		subTime(d), stop, total, cost)
}

func toolRes(d time.Duration) string {
	return fmt.Sprintf(`{"type":"message","id":"r","timestamp":%q,"message":{"role":"toolResult","content":[{"type":"text","text":"ok"}]}}`, subTime(d))
}

func probe(d time.Duration, reply string) string {
	return fmt.Sprintf(`{"type":"model_usage","timestamp":%q,"purpose":"task-completion-probe","usage":{"cost":{"total":0.01}},"completion":{"reply":%q}}`, subTime(d), reply)
}

func exitLine(d time.Duration) string {
	return fmt.Sprintf(`{"type":"custom","customType":"session_exit","timestamp":%q,"data":{"reason":"dispose","kind":"normal"}}`, subTime(d))
}

// put は <dir>/<name>.jsonl を書き、更新時刻を mod にする。
func (g *subRig) put(dir, name string, mod time.Time, lines ...string) string {
	g.t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		g.t.Fatal(err)
	}
	p := filepath.Join(dir, name+".jsonl")
	g.write(p, lines...)
	if err := os.Chtimes(p, mod, mod); err != nil {
		g.t.Fatal(err)
	}
	return p
}

func (g *subRig) list() []agent.Subagent { return g.r.List(g.main, g.started, subNow) }

func byID(subs []agent.Subagent) map[string]agent.Subagent {
	m := map[string]agent.Subagent{}
	for _, s := range subs {
		m[s.ID] = s
	}
	return m
}

func TestSubagentsRunningFields(t *testing.T) {
	g := newSubRig(t)
	p := g.put(g.sub, "ReviewApi", subNow.Add(-5*time.Second),
		sessionLine(g.main, 10*time.Minute),
		asst(9*time.Minute, "toolUse", 20000, 0.25),
		toolRes(8*time.Minute),
		probe(7*time.Minute, `{"pct": 40, "stage": "読み終えた"}`),
		asst(1*time.Minute, "toolUse", 31000, 0.5),
	)
	subs := g.list()
	if len(subs) != 1 {
		t.Fatalf("subagents = %+v, want 1 件", subs)
	}
	s := subs[0]
	if s.ID != "ReviewApi" || s.Name != "ReviewApi" || s.Parent != "" {
		t.Errorf("名前・親 = %q %q %q", s.ID, s.Name, s.Parent)
	}
	if s.Agent != "omp" {
		t.Errorf("Agent = %q, want omp", s.Agent)
	}
	if s.State != agent.SubagentRunning {
		t.Errorf("State = %q, want running", s.State)
	}
	if s.Stage != "読み終えた" || s.Pct == nil || *s.Pct != 40 {
		t.Errorf("stage・pct = %q %v", s.Stage, s.Pct)
	}
	if s.Elapsed != 10*time.Minute || !s.StartedAt.Equal(subNow.Add(-10*time.Minute)) || !s.UpdatedAt.Equal(subNow.Add(-1*time.Minute)) {
		t.Errorf("時刻 = start %v updated %v elapsed %v", s.StartedAt, s.UpdatedAt, s.Elapsed)
	}
	if s.CtxTokens != 31000 {
		t.Errorf("CtxTokens = %d, want 最後の呼び出しの 31000", s.CtxTokens)
	}
	if want := 0.25 + 0.5 + 0.01; s.CostUSD < want-1e-9 || s.CostUSD > want+1e-9 {
		t.Errorf("CostUSD = %v, want %v（応答 2 つと進捗の確認の合計）", s.CostUSD, want)
	}
	if s.Log != p {
		t.Errorf("Log = %q, want %q", s.Log, p)
	}
}

// 終わったら状態が変わり（done・aborted・error）、しばらくあとに一覧から外れる。
func TestSubagentsFinishAndExpire(t *testing.T) {
	g := newSubRig(t)
	mod := subNow.Add(-2 * time.Minute)
	g.put(g.sub, "Done", mod, sessionLine(g.main, 20*time.Minute), asst(3*time.Minute, "stop", 1000, 0.1), exitLine(2*time.Minute))
	g.put(g.sub, "Aborted", mod, sessionLine(g.main, 20*time.Minute), asst(3*time.Minute, "aborted", 1000, 0.1), exitLine(2*time.Minute))
	g.put(g.sub, "Failed", mod, sessionLine(g.main, 20*time.Minute), asst(3*time.Minute, "error", 1000, 0.1), exitLine(2*time.Minute))
	m := byID(g.list())
	for id, want := range map[string]agent.SubagentState{"Done": agent.SubagentDone, "Aborted": agent.SubagentAborted, "Failed": agent.SubagentError} {
		if got := m[id].State; got != want {
			t.Errorf("%s の State = %q, want %q", id, got, want)
		}
	}
	if d := m["Done"]; d.Elapsed != 17*time.Minute {
		t.Errorf("終わったあとの Elapsed = %v, want 開始から最後の応答までの 17m（now・片付けの記録まで伸びない）", d.Elapsed)
	}
	// 最後の応答は now の 3 分前。そこから残す時間（keep）ちょうどまでは、状態を変えたまま一覧に残る。
	if got := g.r.List(g.main, g.started, subNow.Add(keep-3*time.Minute)); len(got) != 3 || byID(got)["Done"].State != agent.SubagentDone {
		t.Errorf("最後の応答から %v 以内なのに一覧から外れた／状態が違う: %+v", keep, got)
	}
	if got := g.r.List(g.main, g.started, subNow.Add(keep-3*time.Minute+time.Second)); len(got) != 0 {
		t.Errorf("最後の応答から %v を過ぎても一覧に残っている: %+v", keep, got)
	}
}

// 番の途中のまま、omp が起きる前から止まっている記録は running と読まない（前のプロセスの残り）。
func TestSubagentsLeftoverFromEarlierProcessIsStopped(t *testing.T) {
	g := newSubRig(t)
	started := subNow.Add(-time.Minute)
	g.started = started
	g.put(g.sub, "Left", started.Add(-30*time.Second), sessionLine(g.main, 20*time.Minute), asst(5*time.Minute, "toolUse", 1000, 0.1))
	g.put(g.sub, "Live", started.Add(20*time.Second), sessionLine(g.main, 2*time.Minute), asst(30*time.Second, "toolUse", 1000, 0.1))
	m := byID(g.list())
	if m["Left"].State != agent.SubagentStopped {
		t.Errorf("起動前から止まっている記録 = %q, want stopped", m["Left"].State)
	}
	if m["Live"].State != agent.SubagentRunning {
		t.Errorf("起動後に書かれている記録 = %q, want running", m["Live"].State)
	}
}

// 孫のサブエージェントは、親（子）の ID を parent に持つ。子は parent が空。
func TestSubagentsNestedParent(t *testing.T) {
	g := newSubRig(t)
	mod := subNow.Add(-3 * time.Second)
	child := g.put(g.sub, "Review", mod, sessionLine(g.main, 5*time.Minute), asst(time.Minute, "toolUse", 1, 0))
	g.put(filepath.Join(g.sub, "Review"), "Review.Grep", mod, sessionLine(child, 2*time.Minute), asst(time.Minute, "toolUse", 1, 0))
	m := byID(g.list())
	if len(m) != 2 {
		t.Fatalf("subagents = %+v", m)
	}
	if c := m["Review"]; c.Parent != "" || c.Name != "Review" {
		t.Errorf("子 = %+v", c)
	}
	if gc := m["Review.Grep"]; gc.Parent != "Review" || gc.Name != "Grep" {
		t.Errorf("孫 = %+v, want parent=Review name=Grep", gc)
	}
}

// 直近のファイルは、書き換えの記録（changes.jsonl）の agent が名前に当たるものの最後の path。
func TestSubagentsRecentFile(t *testing.T) {
	g := newSubRig(t)
	g.put(g.sub, "Fix", subNow.Add(-time.Second), sessionLine(g.main, time.Minute), asst(time.Second, "toolUse", 1, 0))
	g.write(filepath.Join(g.sub, "changes.jsonl"),
		`{"type":"change","at":1,"agent":"Fix","path":"/w/a.go"}`,
		`{"type":"change","at":2,"agent":"Main","path":"/w/main.go"}`,
		`{"type":"change","at":3,"agent":"Fix","path":"/w/b.go"}`,
	)
	subs := g.list()
	if len(subs) != 1 || subs[0].RecentFile != "/w/b.go" {
		t.Fatalf("subagents = %+v, want RecentFile=/w/b.go（Main の書き換えは入らない）", subs)
	}
}

// 記録が伸びたら、次の読み取りに反映される（読み取り結果の使い回しが古いままにならない）。
func TestSubagentsSeeAppendedLines(t *testing.T) {
	g := newSubRig(t)
	p := g.put(g.sub, "Grow", subNow.Add(-time.Second), sessionLine(g.main, time.Minute), asst(30*time.Second, "toolUse", 1, 0))
	if s := g.list(); len(s) != 1 || s[0].State != agent.SubagentRunning || s[0].Stage != "" || s[0].Pct != nil {
		t.Fatalf("最初 = %+v", s)
	}
	g.put(g.sub, "Grow", subNow.Add(-time.Second), sessionLine(g.main, time.Minute), asst(30*time.Second, "toolUse", 1, 0),
		probe(20*time.Second, `{"pct": 150, "stage": "仕上げ"}`), asst(10*time.Second, "stop", 5, 0), exitLine(9*time.Second))
	s := g.list()
	if len(s) != 1 || s[0].Log != p || s[0].State != agent.SubagentDone || s[0].Stage != "仕上げ" || s[0].Pct == nil || *s[0].Pct != 100 {
		t.Fatalf("伸びたあと = %+v, want done・stage=仕上げ・pct は 100 に丸める", s)
	}
}

// サブエージェントのいないセッション・サブエージェントの記録でないファイルは、空。
func TestSubagentsNone(t *testing.T) {
	g := newSubRig(t)
	if s := g.list(); s != nil {
		t.Errorf("フォルダが無いのに = %+v", s)
	}
	// 助言役の補助の記録（__ 始まり）、親の無い session の記録、親の記録の無いフォルダは数えない。
	g.put(g.sub, "__advisor", subNow, sessionLine(g.main, time.Minute), asst(time.Second, "toolUse", 1, 0))
	g.put(g.sub, "NotSub", subNow, `{"type":"session","version":3,"id":"s","timestamp":"`+subTime(time.Minute)+`","cwd":"/w"}`, asst(time.Second, "toolUse", 1, 0))
	g.put(filepath.Join(g.sub, "local"), "x", subNow, sessionLine(g.main, time.Minute), asst(time.Second, "toolUse", 1, 0))
	if s := g.list(); len(s) != 0 {
		t.Errorf("サブエージェントでない記録が入った: %+v", s)
	}
}

// changes.jsonl が書き足されたら、次の読み取りの RecentFile に反映される（読み取り結果の使い回しが古いままにならない）。
func TestSubagentsRecentFileSeesAppendedChanges(t *testing.T) {
	g := newSubRig(t)
	g.put(g.sub, "Fix", subNow.Add(-time.Second), sessionLine(g.main, time.Minute), asst(time.Second, "toolUse", 1, 0))
	changes := filepath.Join(g.sub, "changes.jsonl")
	g.write(changes, `{"type":"change","at":1,"agent":"Fix","path":"/w/a.go"}`)
	if s := g.list(); len(s) != 1 || s[0].RecentFile != "/w/a.go" {
		t.Fatalf("最初 = %+v", s)
	}
	g.write(changes, `{"type":"change","at":1,"agent":"Fix","path":"/w/a.go"}`, `{"type":"change","at":2,"agent":"Fix","path":"/w/b.go"}`)
	if s := g.list(); len(s) != 1 || s[0].RecentFile != "/w/b.go" {
		t.Fatalf("書き足したあと = %+v, want RecentFile=/w/b.go", s)
	}
}
