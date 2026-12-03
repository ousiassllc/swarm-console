package tooltests_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

const summaryBlock = "# 完了報告: swarm-console #172\n\n## 要点\n" +
	"- やったこと: #172 の修正を入れ、PR #174 を出した\n" +
	"- 結果: PR #174、head 4eda7cda6d65b8032c3951b2a6c9505108f0a711、CI pass\n" +
	"- 悠太さんに聞きたいこと: なし\n" +
	"- 次の一手: レビュー待ち\n\n（以降は自由な詳細）\n"

// readReportWith は T1 の最終報告を置いて report_read を呼ぶ。
func readReportWith(t *testing.T, f *toolstest.Fixture, body string) map[string]any {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.Cfg.ReportDir, "T1.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return mustCall(t, f, "report_read", `{"pane":"T1"}`)
}

// Issue #176: 要点ブロックがあれば summary.ok が true で、what_done・result・ask・next が取れる。text は今どおり全文（窓まで）。
func TestReportReadSummary(t *testing.T) {
	f := toolstest.New(t)
	m := readReportWith(t, f, summaryBlock)
	want := map[string]any{
		"ok": true, "status": "", "what_done": "#172 の修正を入れ、PR #174 を出した",
		"result": "PR #174、head 4eda7cda6d65b8032c3951b2a6c9505108f0a711、CI pass", "ask": "なし", "next": "レビュー待ち", "truncated": false,
	}
	if got, _ := json.Marshal(m["summary"]); !jsonEqual(t, got, want) {
		t.Errorf("summary = %s", got)
	}
	if m["text"] != summaryBlock || m["truncated"] != false {
		t.Errorf("text が全文のままではありません: %v", m["text"])
	}
	text, _ := call(t, f, "report_read", `{"pane":"T1"}`)
	prev := -1
	for _, k := range []string{`"exists"`, `"path"`, `"updated_at"`, `"text"`, `"truncated"`, `"summary"`} {
		if i := strings.Index(text, k); i <= prev {
			t.Fatalf("キー %s の位置が不正: %s", k, text)
		} else {
			prev = i
		}
	}
}

// Issue #176: ブロック無し・壊れたキー・窓（20,000 字）の外のブロックは ok:false と固定語彙の error だけ。値は出さない。text は今どおり。
func TestReportReadSummaryFailures(t *testing.T) {
	long := strings.Repeat("あ", 20000)
	for _, tc := range []struct{ name, body, want string }{
		{"ブロック無し", "# 完了報告\n\n## 結果\nPR #1\n", "missing_block"},
		{"空のファイル", "", "missing_block"},
		{"キーが壊れている", "## 要点\n- やったこと: x\n- 結果は y\n- 悠太さんに聞きたいこと: なし\n- 次の一手: z\n", "malformed_key"},
		{"キーが足りない", "## 要点\n- やったこと: x\n- 結果: y\n- 悠太さんに聞きたいこと: なし\n", "missing_key"},
		{"窓の外のブロック", "# 完了報告\n\n" + long + "\n\n" + summaryBlock, "missing_block"},
	} {
		f := toolstest.New(t)
		m := readReportWith(t, f, tc.body)
		sum, _ := m["summary"].(map[string]any)
		if len(sum) != 2 || sum["ok"] != false || sum["error"] != tc.want {
			t.Errorf("%s: summary = %v", tc.name, m["summary"])
		}
		if tc.body != "" && m["text"] == "" {
			t.Errorf("%s: text が消えています", tc.name)
		}
	}
	// exists:false の形は変えない。
	f := toolstest.New(t)
	if text, _ := call(t, f, "report_read", `{"pane":"T1"}`); text != `{"exists":false}` {
		t.Errorf("ファイルなし = %s", text)
	}
}

// Issue #176: 4 つの値は各 1,000 字まで。超えたら切って truncated:true（値は足さない）。
func TestReportReadSummaryTruncatesValues(t *testing.T) {
	f := toolstest.New(t)
	body := "## 要点\n- やったこと: " + strings.Repeat("あ", 1001) + "\n- 結果: " + strings.Repeat("い", 1000) +
		"\n- 悠太さんに聞きたいこと: なし\n- 次の一手: 次\n"
	sum := readReportWith(t, f, body)["summary"].(map[string]any)
	if sum["ok"] != true || sum["truncated"] != true {
		t.Fatalf("summary = %v", sum)
	}
	if got := sum["what_done"].(string); got != strings.Repeat("あ", 1000) {
		t.Errorf("what_done の字数 = %d, want 1000", len([]rune(got)))
	}
	if got := sum["result"].(string); got != strings.Repeat("い", 1000) {
		t.Errorf("ちょうど 1000 字は切らない: %d", len([]rune(got)))
	}
}

// Issue #176・P-30: 要点のパースも O_NOFOLLOW。リンクの先に要点ブロックがあっても読まない（exists:false で summary も付かない）。
func TestReportReadSummaryDoesNotFollowSymlink(t *testing.T) {
	f := toolstest.New(t)
	target := filepath.Join(f.Root, "elsewhere.md")
	if err := os.WriteFile(target, []byte(summaryBlock), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(f.Cfg.ReportDir, "T1.md")); err != nil {
		t.Fatal(err)
	}
	if text, _ := call(t, f, "report_read", `{"pane":"T1"}`); text != `{"exists":false}` {
		t.Errorf("リンクを読んでしまいました: %s", text)
	}
}

func jsonEqual(t *testing.T, got []byte, want map[string]any) bool {
	t.Helper()
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var a, c map[string]any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal(b, &c) != nil {
		return false
	}
	return reflect.DeepEqual(a, c)
}
