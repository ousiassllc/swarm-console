package dedicatedpane_test

import (
	"testing"

	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue/dedicatedpane"
)

// 専用はセッション＋セッション内の位置で持つ。別のセッションの同じ位置には効かず、位置の大文字小文字は区別しない。
func TestRecordsAreScopedBySession(t *testing.T) {
	rs, changed := dedicatedpane.Records(nil).Set("0", "T1", true)
	if !changed || !rs.Has("0", "t1") || rs.Has("1", "T1") || rs.Has("0", "T2") {
		t.Fatalf("Has: %+v", rs)
	}
	snap := &pane.Snapshot{Panes: []pane.PaneState{
		{ID: "%1", Pos: "T1", Session: "0"}, {ID: "%9", Pos: "1:T1", Local: "T1", Session: "1"},
	}}
	if got := rs.Of(snap); len(got) != 1 || !got["%1"] {
		t.Errorf("Of = %v, want %%1 だけ", got)
	}
}

// Set は元の一覧を書き換えず、すでにその状態なら変わらない。外すと消える。
func TestSetIsIdempotentAndDoesNotMutate(t *testing.T) {
	a, _ := dedicatedpane.Records(nil).Set("0", "T1", true)
	if same, changed := a.Set("0", "T1", true); changed || len(same) != 1 {
		t.Errorf("同じ状態: changed=%v %+v", changed, same)
	}
	b, changed := a.Set("0", "t1", false)
	if !changed || len(b) != 0 || len(a) != 1 {
		t.Errorf("外す: changed=%v b=%+v a=%+v", changed, b, a)
	}
	if _, changed := b.Set("0", "T1", false); changed {
		t.Error("専用でないペインを外して changed になりました")
	}
}
