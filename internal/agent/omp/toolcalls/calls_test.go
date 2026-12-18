package toolcalls

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// 記録の行を組み立てる小さな部品（行番号は 1 始まりで、並べた順）。時刻は 2026-12-01T00:00:<秒>Z。
func ts(sec int) string { return fmt.Sprintf("2026-12-01T00:00:%02d.000Z", sec) }

func userLine(sec int, text string) string {
	return fmt.Sprintf(`{"type":"message","timestamp":%q,"message":{"role":"user","content":%q}}`, ts(sec), text)
}

func callLine(sec int, stop string, calls ...string) string {
	return fmt.Sprintf(`{"type":"message","timestamp":%q,"message":{"role":"assistant","stopReason":%q,"content":[{"type":"text","text":"x"},%s]}}`,
		ts(sec), stop, strings.Join(calls, ","))
}

func toolCall(id, name, args string) string {
	return fmt.Sprintf(`{"type":"toolCall","id":%q,"name":%q,"arguments":%s,"intent":"意図"}`, id, name, args)
}

func resultLine(sec int, id string, isErr bool, texts ...string) string {
	var blocks []string
	for _, t := range texts {
		blocks = append(blocks, fmt.Sprintf(`{"type":"text","text":%q}`, t))
	}
	return fmt.Sprintf(`{"type":"message","timestamp":%q,"message":{"role":"toolResult","toolCallId":%q,"isError":%t,"content":[%s]}}`,
		ts(sec), id, isErr, strings.Join(blocks, ","))
}

func write(t *testing.T, name string, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func byID(t *testing.T, calls []agent.ToolCall) map[string]agent.ToolCall {
	t.Helper()
	m := map[string]agent.ToolCall{}
	for _, c := range calls {
		m[c.ID] = c
	}
	return m
}

// 1 件ずつの値：完了・失敗・並列の呼び出し・結果が無いまま止まった呼び出し・実行中。行番号は記録の 1 始まり。
func TestListStatesAndLines(t *testing.T) {
	p := write(t, "2026-12-01T00-00-00-000Z_abc.jsonl",
		`{"type":"title","v":1,"title":"t"}`, // 1
		userLine(1, "やって"),                   // 2
		callLine(2, "toolUse", toolCall("c1", "bash", `{"command":"ls -la","i":"一覧"}`), toolCall("c2", "read", `{"path":"/a/b.go","i":"読む"}`)), // 3
		resultLine(3, "c2", false, "本文 1", "本文 2"),                                // 4
		resultLine(4, "c1", true, "失敗した"),                                         // 5
		callLine(5, "toolUse", toolCall("c3", "edit", `{"x":1,"i":"直す"}`)),        // 6
		userLine(6, "止めた"),                                                        // 7: c3 は結果が無いまま会話が進んだ
		callLine(7, "toolUse", toolCall("c4", "bash", `{"command":"sleep 100"}`)), // 8: 実行中
	)
	page, err := List(p, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.LogID != "2026-12-01T00-00-00-000Z_abc" || page.NextBefore != 0 || len(page.Calls) != 4 {
		t.Fatalf("page = %+v", page)
	}
	if page.Calls[0].ID != "c1" || page.Calls[1].ID != "c2" || page.Calls[3].ID != "c4" {
		t.Errorf("古い順・記録の順になっていません: %+v", page.Calls)
	}
	m := byID(t, page.Calls)
	c1, c2, c3, c4 := m["c1"], m["c2"], m["c3"], m["c4"]
	if c1.State != agent.ToolCallError || c1.Interrupted || c1.Output != "失敗した" || c1.CallLine != 3 || c1.ResultLine != 5 || c1.InputSummary != "ls -la" {
		t.Errorf("c1 = %+v", c1)
	}
	if c2.State != agent.ToolCallDone || c2.Output != "本文 1\n本文 2" || c2.ResultLine != 4 || c2.InputSummary != "/a/b.go" || !c2.FinishedAt.After(c2.StartedAt) {
		t.Errorf("c2 = %+v", c2)
	}
	if c3.State != agent.ToolCallError || !c3.Interrupted || c3.ResultLine != 0 || !c3.FinishedAt.IsZero() || c3.CallLine != 6 || c3.InputSummary != `{"x":1}` {
		t.Errorf("c3 = %+v", c3)
	}
	if c4.State != agent.ToolCallRunning || c4.Interrupted || c4.ResultLine != 0 || c4.CallLine != 8 {
		t.Errorf("c4 = %+v", c4)
	}
}

// 応答が toolUse で終わらなかった（aborted）呼び出しは、会話が進んでいなくても止まったもの。
func TestListAbortedWithoutResultIsInterrupted(t *testing.T) {
	p := write(t, "a.jsonl", userLine(1, "x"), callLine(2, "aborted", toolCall("c1", "bash", `{"command":"x"}`)))
	page, err := List(p, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if c := page.Calls[0]; c.State != agent.ToolCallError || !c.Interrupted {
		t.Errorf("c = %+v", c)
	}
}

// limit と before で、古い方へページ送りできる。並列の呼び出しは分けない。
func TestListPaging(t *testing.T) {
	var lines []string
	var want []string
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("c%d", i)
		want = append(want, id)
		lines = append(lines, callLine(i, "toolUse", toolCall(id, "bash", `{"command":"x"}`)), resultLine(i, id, false, "ok"))
	}
	// 並列 2 件の行を足す（行 15）。limit 2 でも 1 行を割らず 2 件返る。
	lines = append(lines, callLine(9, "toolUse", toolCall("p1", "bash", `{}`), toolCall("p2", "bash", `{}`)), resultLine(9, "p1", false, "a"), resultLine(9, "p2", false, "b"))
	p := write(t, "a.jsonl", lines...)
	var got []string
	before := 0
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("ページ送りが終わらない")
		}
		page, err := List(p, 2, before)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, c := range page.Calls {
			ids = append(ids, c.ID)
		}
		got = append(ids, got...)
		if page.NextBefore == 0 {
			break
		}
		if page.NextBefore >= before && before != 0 {
			t.Fatalf("next_before が進まない: %d (before %d)", page.NextBefore, before)
		}
		if first := page.Calls[0].CallLine; page.NextBefore != first {
			t.Fatalf("NextBefore = %d, 最も古い呼び出しの行 = %d", page.NextBefore, first)
		}
		before = page.NextBefore
	}
	want = append(want, "p1", "p2")
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("全ページをつなぐと %v、want %v", got, want)
	}
}

// 1 件の本文は、一覧では行ごと読み直して取り出す。Output は id の全文を返し、無い id は ok=false。
func TestOutput(t *testing.T) {
	big := strings.Repeat("あ", 30000)
	p := write(t, "x_id.jsonl", userLine(1, "x"),
		callLine(2, "toolUse", toolCall("c1", "bash", `{"command":"big"}`)), resultLine(3, "c1", false, big),
		callLine(4, "toolUse", toolCall("c2", "bash", `{"command":"run"}`)))
	tc, logID, ok, err := Output(p, "c1")
	if err != nil || !ok || logID != "x_id" || tc.Output != big || tc.CallLine != 2 || tc.ResultLine != 3 || tc.State != agent.ToolCallDone {
		t.Fatalf("Output(c1) = %+v, %q, %v, %v", tc, logID, ok, err)
	}
	if tc, _, ok, _ := Output(p, "c2"); !ok || tc.State != agent.ToolCallRunning || tc.Output != "" {
		t.Errorf("Output(c2) = %+v, %v", tc, ok)
	}
	if _, _, ok, err := Output(p, "nope"); ok || err != nil {
		t.Errorf("Output(nope) ok=%v err=%v", ok, err)
	}
}

// 書きかけの最後の行（改行なし）・壊れた行・message でない行は読み飛ばし、行番号は数える。
func TestListSkipsPartialAndBrokenLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	body := strings.Join([]string{`{"type":"message"`, userLine(1, "x"), `{"type":"note"}`,
		callLine(2, "toolUse", toolCall("c1", "bash", `{"command":"x"}`)), resultLine(3, "c1", false, "ok")}, "\n") +
		"\n" + `{"type":"message","timestamp":"2026-12-01T00:00:09.000Z","message":{"role":"assistant","content":[{"type":"toolCall","id":"c9"`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := List(p, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Calls) != 1 || page.Calls[0].CallLine != 4 || page.Calls[0].ResultLine != 5 {
		t.Errorf("calls = %+v", page.Calls)
	}
}

// 逆向き読みは、チャンクをまたぐ行も、行番号とバイト位置を含めて正しく返す。
func TestEachLineReverseAcrossChunks(t *testing.T) {
	var sb strings.Builder
	var want []string
	for i := 1; i <= 40; i++ {
		l := fmt.Sprintf("%d:%s", i, strings.Repeat("z", i*20000%300000))
		want = append(want, l)
		sb.WriteString(l + "\n")
	}
	p := filepath.Join(t.TempDir(), "a.jsonl")
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p) //nolint:gosec // テストが一時フォルダに作ったファイル
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	next := len(want)
	err = eachLineReverse(f, int64(sb.Len()), func(no int, off int64, data []byte) bool {
		if no != next || string(data) != want[no-1] {
			t.Fatalf("行 %d が違う（期待の行番号 %d）", no, next)
		}
		if got := sb.String()[off : off+int64(len(data))]; got != string(data) {
			t.Fatalf("行 %d のバイト位置が違う", no)
		}
		next--
		return true
	})
	if err != nil || next != 0 {
		t.Errorf("err=%v, 残り %d 行", err, next)
	}
}

// maxLine より長い結果の行は読み飛ばすが、行番号は数え続ける（前後の呼び出しの行番号が狂わない）。
func TestListKeepsLineNumbersAcrossSkippedLongLine(t *testing.T) {
	old := maxLine
	maxLine = 4096
	t.Cleanup(func() { maxLine = old })
	p := write(t, "a.jsonl", userLine(1, "x"),
		callLine(2, "toolUse", toolCall("c1", "bash", `{"command":"big"}`)), resultLine(3, "c1", false, strings.Repeat("あ", 1<<20)),
		callLine(4, "toolUse", toolCall("c2", "bash", `{"command":"after"}`)), resultLine(5, "c2", false, "ok"))
	page, err := List(p, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	m := byID(t, page.Calls)
	if len(page.Calls) != 2 || m["c1"].CallLine != 2 || m["c2"].CallLine != 4 || m["c2"].ResultLine != 5 || m["c2"].Output != "ok" {
		t.Errorf("calls = %+v", page.Calls)
	}
}
