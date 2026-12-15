package rendertest

import (
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/render"
)

// Issue #216: merge-sweep の指示文は、共通の条件を全部付け（pr-batch・merge のように 2 行を外さない）、そのあとに統合 PR 向けの条件が続く。
// 実際の文面はゴールデンで固定する。
func TestDispatchBuiltinMergeSweepGolden(t *testing.T) {
	profiles, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	got, err := render.Dispatch(render.DispatchInput{
		Command: "/merge-sweep #12 #7 --base main", Task: "ousiassllc/swarm-console の PR #12 #7 を merge-sweep で1本の PR にまとめる（ベース main）。",
		Profile: "merge-sweep", Profiles: *profiles, ReportDir: reportDir, Pos: "B4", ExtraRules: []string{"--max-fix 5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "dispatch.builtin.merge-sweep.txt", got)
}

func TestDispatchBuiltinMergeSweepConditions(t *testing.T) {
	profiles, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	sent, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: "merge-sweep", Profiles: *profiles, ReportDir: "/r", Pos: "T1"})
	if err != nil {
		t.Fatal(err)
	}
	got := conditionsOf(t, sent)
	path := pane.ReportPath("/r", "T1")
	var want []string
	for _, c := range profiles.Common {
		want = append(want, "- "+strings.ReplaceAll(c, "{report_path}", path))
	}
	n := len(want)
	if len(got) != n+len(profiles.Profiles["merge-sweep"].Rules) || !slices.Equal(got[:n], want) {
		t.Fatalf("共通の条件が全部そのまま先頭に付いていない:\ngot  %q\nwant %q", got, want)
	}
	for _, forbidden := range []string{"- マージ・Issue の close・デプロイはしない。", "- CI が緑になったら止める。"} {
		if !slices.Contains(got, forbidden) {
			t.Errorf("merge-sweep に残すはずの共通の条件がない: %q", forbidden)
		}
	}
	for _, c := range got[n:] {
		for _, banned := range []string{"通常マージすること", "`/pr-batch`", "`/merge-closeout`", "`pr` と `head`", "`--close`"} {
			if strings.Contains(c, banned) {
				t.Errorf("pr-batch・merge の行 %q が残っている: %q", banned, c)
			}
		}
	}
}
