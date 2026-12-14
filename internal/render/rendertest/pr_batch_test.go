package rendertest

import (
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/render"
)

// Issue #211: pr-batch の指示文は、merge の「指定された 1 本の PR」「pr と head」「--close」の文ではなく、複数の PR 向けの条件になる。
// 共通の条件の扱い（merge と同じ 2 行を外す）は merge と同じ。実際の文面はゴールデンで固定する。
func TestDispatchBuiltinPRBatchGolden(t *testing.T) {
	profiles, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	got, err := render.Dispatch(render.DispatchInput{
		Command: "/pr-batch #12 #7 --review fix --base main", Task: "ousiassllc/swarm-console の PR #12 #7 を pr-batch でマージまで進める（ベース main）。",
		Profile: "pr-batch", Profiles: *profiles, ReportDir: reportDir, Pos: "B4", ExtraRules: []string{"--review fix"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "dispatch.builtin.pr-batch.txt", got)
}

func TestDispatchBuiltinPRBatchConditions(t *testing.T) {
	profiles, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	render1 := func(profile string) []string {
		sent, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: profile, Profiles: *profiles, ReportDir: "/r", Pos: "T1"})
		if err != nil {
			t.Fatal(err)
		}
		return conditionsOf(t, sent)
	}
	batch, merge := render1("pr-batch"), render1("merge")
	for _, banned := range []string{"指定された 1 本の PR", "`pr` と `head`", "指定された SHA", "`--close`"} {
		for _, c := range batch {
			if strings.Contains(c, banned) {
				t.Errorf("pr-batch の条件に 1 本の PR 向けの文 %q が残っている: %q", banned, c)
			}
		}
	}
	if !strings.Contains(strings.Join(batch, "\n"), "複数の PR") {
		t.Errorf("pr-batch の条件が複数の PR を扱う内容ではない: %q", batch)
	}
	// 共通の条件は merge と同じ（同じ 2 行を外し、順は変えない）。違うのは profile の rules だけ。
	path := pane.ReportPath("/r", "T1")
	var common []string
	for _, c := range profiles.Common {
		if !slices.Contains(profiles.Profiles["pr-batch"].OmitCommon, c) {
			common = append(common, "- "+strings.ReplaceAll(c, "{report_path}", path))
		}
	}
	nBatch, nMerge := len(profiles.Profiles["pr-batch"].Rules), len(profiles.Profiles["merge"].Rules)
	if !slices.Equal(batch[:len(common)], common) || !slices.Equal(merge[:len(common)], common) {
		t.Errorf("共通の条件が merge と違う:\npr-batch %q\nmerge    %q\nwant     %q", batch[:len(common)], merge[:len(common)], common)
	}
	if len(batch) != len(common)+nBatch || len(merge) != len(common)+nMerge {
		t.Errorf("条件の本数: pr-batch %d, merge %d", len(batch), len(merge))
	}
	for _, forbidden := range []string{"マージ・Issue の close・デプロイはしない。", "CI が緑になったら止める。"} {
		if slices.Contains(batch, "- "+forbidden) {
			t.Errorf("pr-batch に外すはずの共通の条件が付いている: %q", forbidden)
		}
	}
}
