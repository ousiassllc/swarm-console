package reportsummary

import (
	"encoding/json"
	"strings"
	"testing"
)

const block = "## 要点\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n"

func TestParseOK(t *testing.T) {
	for name, text := range map[string]string{
		"先頭":            block,
		"タイトルの後ろ":       "# 完了報告: x\n\n" + block + "\n詳細\n",
		"次の見出しで終わる":     "# t\n" + block + "## 詳細\n- 結果: 無関係\n",
		"CRLF":          strings.ReplaceAll("# t\n"+block, "\n", "\r\n"),
		"見出しの後ろの空行":     strings.Replace(block, "要点\n", "要点\n\n", 1),
		"* の箇条書きと全角コロン": "## 要点\n* やったこと：a\n* 結果：b\n* 悠太さんに聞きたいこと：なし\n* 次の一手：d\n",
		"キーの順番が違う":      "## 要点\n- 次の一手: d\n- 結果: b\n- やったこと: a\n- 悠太さんに聞きたいこと: なし\n",
		"値に : を含む":      "## 要点\n- やったこと: a\n- 結果: b: c\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n",
		"コードブロックの中の見出しは飛ばす": "# t\n```\n## 要点\n- やったこと: 偽\n```\n\n" + block,
	} {
		s := Parse(text)
		if !s.OK || s.WhatDone != "a" || s.Ask != "なし" || s.Next != "d" || s.Truncated {
			t.Errorf("%s: %+v", name, s)
		}
		if name == "値に : を含む" && s.Result != "b: c" {
			t.Errorf("%s: result = %q", name, s.Result)
		}
	}
}

func TestParseFailures(t *testing.T) {
	long := strings.Repeat("あ", WindowRunes)
	for _, tc := range []struct{ name, text, want string }{
		{"空", "", ErrMissingBlock},
		{"見出し無し", "# t\n- やったこと: a\n", ErrMissingBlock},
		{"見出しが違う", "## 要約\n- やったこと: a\n", ErrMissingBlock},
		{"見出しに余計な字", "## 要点まとめ\n- やったこと: a\n", ErrMissingBlock},
		{"コードブロックの中だけ", "```\n" + block + "```\n", ErrMissingBlock},
		{"窓の外", long + "\n" + block, ErrMissingBlock},
		{"キーが足りない", "## 要点\n- やったこと: a\n- 結果: b\n", ErrMissingKey},
		{"見出しだけ", "## 要点\n", ErrMissingKey},
		{"未知のキー", strings.Replace(block, "次の一手", "次", 1), ErrMalformedKey},
		{"キーの重複", block + "- 結果: again\n", ErrMalformedKey},
		{"空の値", strings.Replace(block, "結果: b", "結果:   ", 1), ErrMalformedKey},
		{"コロン無し", strings.Replace(block, "- 結果: b", "- 結果 b", 1), ErrMalformedKey},
		{"箇条書きでない行", strings.Replace(block, "- 結果: b", "結果: b", 1), ErrMalformedKey},
		{"ブロックが窓の終わりで切れる", "## 要点\n- やったこと: " + strings.Repeat("あ", WindowRunes), ErrTruncatedBlock},
	} {
		s := Parse(tc.text)
		if s.OK || s.Error != tc.want || s.WhatDone != "" || s.Result != "" || s.Ask != "" || s.Next != "" {
			t.Errorf("%s: %+v, want error %s", tc.name, s, tc.want)
		}
	}
}

func TestParseTruncatesEachValue(t *testing.T) {
	text := "## 要点\n- やったこと: " + strings.Repeat("あ", ValueRunes+1) + "\n- 結果: " + strings.Repeat("い", ValueRunes) +
		"\n- 悠太さんに聞きたいこと: なし\n- 次の一手: " + strings.Repeat("😀", ValueRunes+5) + "\n"
	s := Parse(text)
	if !s.OK || !s.Truncated {
		t.Fatalf("%+v", s)
	}
	if len([]rune(s.WhatDone)) != ValueRunes || len([]rune(s.Result)) != ValueRunes || len([]rune(s.Next)) != ValueRunes {
		t.Errorf("字数 = %d %d %d", len([]rune(s.WhatDone)), len([]rune(s.Result)), len([]rune(s.Next)))
	}
	if s := Parse(block); s.Truncated {
		t.Error("切っていないのに truncated")
	}
}

// 窓の境目: 20,000 字ちょうどで終わるブロックは読める（終わりが読める）。
func TestParseBlockEndingAtWindow(t *testing.T) {
	head := "## 要点\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n\n"
	text := head + strings.Repeat("x", WindowRunes-len([]rune(head))+10)
	if s := Parse(text); !s.OK {
		t.Fatalf("%+v", s)
	}
}

func TestFromBytesReplacesInvalidUTF8(t *testing.T) {
	b := append([]byte("## 要点\n- やったこと: a\xff\n"), "- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n"...)
	if s := FromBytes(b); !s.OK || s.WhatDone != "a\uFFFD" {
		t.Fatalf("%+v", s)
	}
}

// Issue #180: 状態行（`- 状態: …`）は任意のキー。あれば値を書かれたまま持ち、Done は「完了」ちょうどのときだけ。
// 状態行が無い要点は今までどおり読める（status は ""）。重複・空の値は malformed_key。
func TestParseStatus(t *testing.T) {
	rest := "- やったこと: a\n- 結果: 完了しました\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n"
	for _, tc := range []struct {
		name, status string
		done         bool
	}{
		{"- 状態: 完了\n", "完了", true},
		{"* 状態：判断待ち\n", "判断待ち", false},
		{"- 状態: 失敗\n", "失敗", false},
		{"- 状態: 完了（CI 緑）\n", "完了（CI 緑）", false},
		{"状態: 完了\n", "完了", true}, // 状態行だけは箇条書きの記号なしも受ける（Issue #180 の書き方）
		{"", "", false},          // 状態行が無い。「結果」に完了と書いてあっても完了とはみなさない
	} {
		s := Parse("## 要点\n" + tc.name + rest)
		if !s.OK || s.Status != tc.status || s.Done() != tc.done || s.Result != "完了しました" {
			t.Errorf("%q: %+v done=%v", tc.name, s, s.Done())
		}
	}
	// 4 つのキーのあとに書いてもよい。
	if s := Parse("## 要点\n" + rest + "- 状態: 完了\n"); !s.Done() {
		t.Errorf("末尾の状態行: %+v", s)
	}
	for _, bad := range []string{"- 状態: 完了\n- 状態: 失敗\n", "- 状態:\n", "状態: 完了\n- 状態: 完了\n", "やったこと: a\n"} {
		if s := Parse("## 要点\n" + bad + rest); s.OK || s.Error != ErrMalformedKey {
			t.Errorf("%q: %+v", bad, s)
		}
	}
}

func TestJSONShape(t *testing.T) {
	ok, _ := json.Marshal(Parse(block))
	if string(ok) != `{"ok":true,"status":"","what_done":"a","result":"b","ask":"なし","next":"d","truncated":false}` {
		t.Errorf("ok = %s", ok)
	}
	withStatus, _ := json.Marshal(Parse("## 要点\n- 状態: 完了\n- やったこと: a\n- 結果: b\n- 悠太さんに聞きたいこと: なし\n- 次の一手: d\n"))
	if string(withStatus) != `{"ok":true,"status":"完了","what_done":"a","result":"b","ask":"なし","next":"d","truncated":false}` {
		t.Errorf("status つき = %s", withStatus)
	}
	bad, _ := json.Marshal(Failed(ErrMissingBlock))
	if string(bad) != `{"ok":false,"error":"missing_block"}` {
		t.Errorf("bad = %s", bad)
	}
	var back Summary
	if err := json.Unmarshal(ok, &back); err != nil || back != Parse(block) {
		t.Errorf("round trip: %+v %v", back, err)
	}
	if err := json.Unmarshal(bad, &back); err != nil || back != Failed(ErrMissingBlock) {
		t.Errorf("round trip: %+v %v", back, err)
	}
}
