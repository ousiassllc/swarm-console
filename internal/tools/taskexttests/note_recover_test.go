package taskexttests_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// Issue #253: 送っている最中にサーバーが止まり、再起動で受理済みと分かった依頼は、note をペインのメモに書く。
// 整理の ctx が取り消されても書く。tmux サーバーが起動し直していたら（同じペイン ID は別のペイン）書かない。
func TestTaskNoteWrittenByReconcile(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after string // 予約したとき・整理のときの tmux サーバーの起動時刻
		written       bool
	}{
		"same server":      {"100", "100", true},
		"restarted server": {"100", "200", false},
		"unknown":          {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, taskenv.AllWorking)
			serverStart := func(v string) { e.Reg.Edit(func(s *pane.Snapshot) { s.ServerStart = v }) }
			serverStart(tc.before)
			id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+","+callerNote))["queue_id"].(string)
			e.Reg.SetState("%2", agent.StateIdle)
			claim, err := e.Queue.ClaimNext(context.Background())
			if err != nil || claim == nil {
				t.Fatalf("予約できません: %v", err)
			}
			var sending []byte // 送っている最中の queue.json
			_, err = e.Queue.Run(context.Background(), *claim, func(context.Context, queue.Claim) (bool, error) {
				var rerr error
				sending, rerr = os.ReadFile(e.QueuePath)
				return false, rerr
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(e.QueuePath, sending, 0o600); err != nil {
				t.Fatal(err)
			}
			e.reload(t)
			serverStart(tc.after)
			e.Reg.SetState("%2", agent.StateWorking)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := e.Queue.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			wantCallerMemo(t, e.Get(t, id)["note"].(map[string]any)) // 受理の判定は変わらない
			if !tc.written {
				if n, ok := e.Notes.Get("%2"); ok {
					t.Errorf("別のペインかもしれないのにメモを書きました: %+v", n)
				}
				return
			}
			n := e.memo(t, "T2")
			wantCallerMemo(t, n)
			if n["accepted_via"] != notes.AcceptedViaTask {
				t.Errorf("accepted_via = %v", n["accepted_via"])
			}
		})
	}
}

// ctxStore は、取り消された ctx での書き込みを断る notes.Store（Recover に渡る ctx を確かめる）。
type ctxStore struct{ notes.Store }

func (s ctxStore) Set(ctx context.Context, id string, set map[string]json.RawMessage) (*notes.Note, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.Store.Set(ctx, id, set)
}

// Issue #253: report_to・approval の重複キー・大文字違いのキーに隠れた、検査していない値は保存も表示もしない。
func TestTaskNoteObjectsAreNormalized(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	id := e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs+`,"note":{"report_to":{"kind":"agent","name":"`+secret+`","Name":"base"},"approval":{"text":"`+secret+`","text":"OK"}}`))["queue_id"].(string)
	note := e.Get(t, id)["note"].(map[string]any)
	if got := note["report_to"].(map[string]any); len(got) != 2 || got["name"] != "base" {
		t.Errorf("report_to = %v", got)
	}
	if got := note["approval"].(map[string]any); len(got) != 1 || got["text"] != "OK" {
		t.Errorf("approval = %v", got)
	}
	raw, err := os.ReadFile(e.QueuePath)
	if err != nil || strings.Contains(string(raw), secret) {
		t.Errorf("queue.json に秘密が残っています (%v)", err)
	}
}
