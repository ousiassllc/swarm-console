package builtinmergetests_test

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
)

// 共通の「マージ・Issue の close・デプロイはしない。」と「CI が緑になったら止める。」。merge だけが omit_common で外す。
const (
	mergeForbiddenRule = "マージ・Issue の close・デプロイはしない。"
	stopAtGreenRule    = "CI が緑になったら止める。"
)

// 組み込みの merge profile（Issue #175・#208）: 共通の条件を付け（inherit_common 既定）、共通の「マージ・Issue の close・デプロイはしない。」だけ omit_common で外す。
// 秘密・最終報告・ジョブの行は共通から来るので merge の rules には複製しない。profiles.default.toml が唯一の定義。
func TestLoadProfilesBuiltinMerge(t *testing.T) {
	for name, path := range map[string]string{
		"既定":              "",
		"ファイル無し":          filepath.Join(t.TempDir(), "nope.toml"),
		"merge の無い設定ファイル": writeProfiles(t, profilesBody("")),
	} {
		p, err := config.LoadProfiles(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		m, ok := p.Profiles[config.MergeProfile]
		if !ok || m.Name != "merge" || m.NoCommon || len(m.Rules) != 7 {
			t.Fatalf("%s: merge = %+v", name, m)
		}
		if !reflect.DeepEqual(m.OmitCommon, []string{mergeForbiddenRule, stopAtGreenRule}) {
			t.Errorf("%s: omit_common = %q", name, m.OmitCommon)
		}
		if name == "既定" {
			for _, r := range []string{mergeForbiddenRule, stopAtGreenRule} {
				if !slices.Contains(p.Common, r) {
					t.Errorf("%s: omit_common の文面が共通の条件と一致しない（merge に %q が戻る）: %q", name, r, p.Common)
				}
			}
		}
		if !strings.HasPrefix(m.Rules[0], "このペインの仕事は、指定された 1 本の PR を `/merge-closeout` で通常マージすること。") {
			t.Errorf("%s: rules[0] = %q", name, m.Rules[0])
		}
		for _, r := range m.Rules {
			if strings.Contains(r, "マージ・Issue の close・デプロイはしない") {
				t.Errorf("%s: 共通の「マージしない」が入っている: %q", name, r)
			}
		}
		for _, r := range m.Rules {
			if strings.Contains(r, "{report_path}") || strings.Contains(r, "バックグラウンドのジョブ") || strings.Contains(r, "秘密") {
				t.Errorf("%s: 共通と重複する rule が merge に残っている: %q", name, r)
			}
		}
		if !strings.Contains(m.Rules[2], "head が指定された SHA と一致しない") || !strings.Contains(m.Rules[2], "競合") || !strings.Contains(m.Rules[2], "必須の CI が pass でない") {
			t.Errorf("%s: 止まる条件の rule = %q", name, m.Rules[2])
		}
		if !strings.HasPrefix(m.Rules[4], "`--close` に無い Issue は close しない。") {
			t.Errorf("%s: close の rule = %q", name, m.Rules[4])
		}
	}
}
