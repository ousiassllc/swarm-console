package server_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Issue #262: notify_add / notify_set_secret の token は、応答・監査ログ・ログ・エラーのどこにも出ない。
// notify_set_secret は渡した方だけを書き換える。
func TestNotifyTokenNeverInLogsOrResponses(t *testing.T) {
	const tok = "TOK-AUDIT-SECRET-4e8d03"
	e := newEnv(t)
	ops := e.connect(t, "/ops", "boss")
	text, isErr := callText(t, ops, "notify_add", map[string]any{"name": "bot", "url": "https://bot.example.com/hook", "token": tok})
	if isErr || !strings.Contains(text, `"has_token":true`) || !strings.Contains(text, `"has_secret":false`) {
		t.Fatalf("notify_add isErr=%v has_token・has_secret が期待と違う", isErr)
	}
	var added struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(text), &added); err != nil {
		t.Fatal(err)
	}
	outs := []string{text}
	call := func(tool string, args map[string]any, wantErr bool, want ...string) {
		t.Helper()
		out, isErr := callText(t, ops, tool, args)
		outs = append(outs, out)
		if isErr != wantErr {
			t.Errorf("%s の isError = %v, want %v", tool, isErr, wantErr)
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s の応答に %s がありません: %s", tool, w, strings.ReplaceAll(out, tok, "<token>"))
			}
		}
	}
	stored := func(wantSecret, wantToken string) {
		t.Helper()
		d, err := e.f.Dests.Get(context.Background(), added.ID)
		if err != nil || d.Secret.Reveal() != wantSecret || d.Token.Reveal() != wantToken {
			t.Errorf("保存された secret・token が期待と違う: %v", err)
		}
	}

	call("notify_set_secret", map[string]any{"id": added.ID, "token": tok + "-2"}, false, `"has_token":true`, `"has_secret":false`)
	stored("", tok+"-2")
	call("notify_set_secret", map[string]any{"id": added.ID, "secret": "KEY-1"}, false, `"has_token":true`, `"has_secret":true`)
	stored("KEY-1", tok+"-2")
	call("notify_set_secret", map[string]any{"id": added.ID, "token": tok + "\n"}, true, `"field":"token"`)
	call("notify_set_secret", map[string]any{"id": "nd_0000000000000000", "token": tok + "-3"}, true, "not_found")
	call("notify_set_secret", map[string]any{"id": added.ID}, true, `"field":"secret"`)
	call("notify_add", map[string]any{"name": "bad", "url": "https://bot.example.com/hook", "token": tok + "\r\nX: 1"}, true, `"field":"token"`)
	stored("KEY-1", tok+"-2")
	call("notify_list", nil, false, `"has_token":true`)
	call("notify_set_secret", map[string]any{"id": added.ID, "token": ""}, false, `"has_token":false`, `"has_secret":true`)
	stored("KEY-1", "")

	for i, out := range outs {
		if strings.Contains(out, "TOK-AUDIT") {
			t.Errorf("応答 %d に token が出ている", i)
		}
	}
	if strings.Contains(e.logs.String(), "TOK-AUDIT") {
		t.Error("ログに token が出ている")
	}
}
