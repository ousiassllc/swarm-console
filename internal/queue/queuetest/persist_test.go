package queuetest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

func TestPersistenceAcrossRestart(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateIdle})
	accSub := mustSubmit(t, r, entry("bug-fix-wt", 3), true) // T1 へ流して受理（作業中）
	if _, err := r.Run(context.Background(), *accSub.Claim, sendOK, nil); err != nil {
		t.Fatal(err)
	}
	started := mustSubmit(t, r, entry("issue-sweep", 1), true) // T2（starting）
	w := entry("issue-sweep", 2)
	w.Comment = "memo"
	waiting := mustSubmit(t, r, w, true)
	if started.Claim == nil || waiting.Claim != nil {
		t.Fatalf("claim = %+v / %+v", started.Claim, waiting.Claim)
	}
	if got := fileMode(t, r.Path); got != 0o600 {
		t.Errorf("queue.json の権限 = %04o", got)
	}
	r.reopen(t)
	l := r.List(all)
	if len(l) != 2 || l[0].ID != started.Entry.ID || l[0].State != queue.StateStarting || l[1].ID != waiting.Entry.ID || l[1].Comment != "memo" || l[1].QueuedAt.IsZero() {
		t.Fatalf("再読込後の一覧 = %+v", l)
	}
	// 受理済み（作業中）の重複キーも残る。starting のペインは予約されたまま。
	if _, err := r.Submit(context.Background(), entry("bug-fix-wt", 3), true); codeOf(err) != apperr.DuplicateRequest {
		t.Errorf("作業中の重複が再起動で消えました: %v", err)
	}
	res, err := r.Cancel(context.Background(), started.Entry.ID, all)
	if err != nil || res.Canceled || res.State != "starting" || res.Pane != "T2" {
		t.Errorf("starting の取り消し = %+v %v", res, err)
	}
	if _, err := r.Guard(context.Background(), pane.Ref{ID: "%2", Pos: "T2"}); codeOf(err) != apperr.InvalidState {
		t.Errorf("starting のペインの予約が再起動で消えました: %v", err)
	}
}

func TestCorruptFileIsQuarantined(t *testing.T) {
	r := newRig(t, nil)
	mustSubmit(t, r, entry("issue-sweep", 1), true)
	if err := os.WriteFile(r.Path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.reopen(t)
	if l := r.List(all); len(l) != 0 {
		t.Errorf("壊れたファイルから読んでいます: %+v", l)
	}
	left, _ := filepath.Glob(r.Path + ".corrupt-*")
	if len(left) != 1 {
		t.Errorf("退避したファイル = %v", left)
	}
	// 版が違う・不正な件を持つファイルも退避する。
	for _, body := range []string{`{"version":9,"entries":[],"active":[]}`, `{"version":1,"entries":[{"queue_id":"q_a","state":"nope"}],"active":[]}`} {
		if err := os.WriteFile(r.Path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		r.reopen(t)
		if l := r.List(all); len(l) != 0 {
			t.Errorf("%s を読んでいます", body)
		}
	}
}
