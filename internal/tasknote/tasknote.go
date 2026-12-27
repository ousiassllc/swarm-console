// Package tasknote は、サーバーが受理したペインのメモに書く項目を組み立てる。
package tasknote

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"strconv"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/notes"
)

// Task は dispatch_task の依頼のメモを組む。サーバーの items（#<issue>・PR #<n>）の上に呼び出し側の caller（note 引数）を重ね
// （items は呼び出し側が勝つ）、repo は常に依頼の repo にする。caller は重ねる前に note_set と同じ検証をする
// （型の違う repo などが、サーバーの値の上書きで黙って消えないように）。
func Task(repo string, issues []int, pr int, prs []int, caller map[string]json.RawMessage, detect notes.SecretDetector) (map[string]json.RawMessage, error) {
	if err := notes.Check(caller, detect); err != nil {
		return nil, apperr.As(err)
	}
	items := make([]string, 0, len(issues)+len(prs)+1)
	for _, n := range issues {
		items = append(items, "#"+strconv.Itoa(n))
	}
	if pr != 0 {
		items = append(items, "PR #"+strconv.Itoa(pr))
	}
	for _, n := range prs {
		items = append(items, "PR #"+strconv.Itoa(n))
	}
	repoJSON, _ := json.Marshal(repo) // string は失敗しない
	itemsJSON, _ := json.Marshal(items)
	note := map[string]json.RawMessage{"items": itemsJSON}
	maps.Copy(note, caller)
	note["repo"] = repoJSON
	// オブジェクトの項目は、検証した型に読み直して書き直す（重複キー・大文字違いのキーに隠れた未検査の値を保存・表示しない）
	normalize[notes.ReportTo](note, "report_to")
	normalize[notes.Approval](note, "approval")
	if err := notes.Check(note, detect); err != nil {
		return nil, apperr.As(err)
	}
	return note, nil
}

// normalize は note[key] を T に読んで書き直す（null は null のまま）。検証済みの値だけを渡す。
func normalize[T any](note map[string]json.RawMessage, key string) {
	raw, ok := note[key]
	if !ok {
		return
	}
	var v *T
	_ = json.Unmarshal(raw, &v)    // Check が同じ型に読めることを確かめている
	note[key], _ = json.Marshal(v) // 文字列だけの型は失敗しない
}

// WithStart は note に、起動時に指定した model・thinking（指定があった項目だけ）を重ねたメモの項目を返す。
// 重なる項目は起動時の指定が勝つ（実際に使った値を書く）。note も指定も無ければ nil。note は書き換えない。
func WithStart(note map[string]json.RawMessage, opts agent.StartOptions) map[string]json.RawMessage {
	if opts.IsZero() {
		return note
	}
	out := make(map[string]json.RawMessage, len(note)+2)
	maps.Copy(out, note)
	for k, v := range map[string]string{"model": opts.Model, "thinking": opts.Thinking} {
		if v != "" {
			b, _ := json.Marshal(v) // string は失敗しない
			out[k] = b
		}
	}
	return out
}

// Recover は、再起動の整理で受理済みと分かった依頼のメモを書く queue.Options.Recovered を返す（送ったあと、メモを保存する前にサーバーが止まった分）。
// 失敗しても依頼は受理済みなので、ログに残して続ける。
func Recover(store notes.Store, logger *slog.Logger) func(context.Context, string, map[string]json.RawMessage) {
	return func(ctx context.Context, paneID string, note map[string]json.RawMessage) {
		if _, err := store.Set(ctx, paneID, note); err != nil {
			logger.Warn("再起動後のメモの保存に失敗しました", "pane", paneID, "code", string(apperr.As(err).Code))
		}
		if err := store.MarkAccepted(ctx, paneID, notes.AcceptedViaTask); err != nil {
			logger.Warn("受理の経路（accepted_via）をメモに書けませんでした", "pane", paneID, "code", string(apperr.As(err).Code))
		}
	}
}
