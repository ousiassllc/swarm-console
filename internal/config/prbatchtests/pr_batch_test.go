// Package prbatchtests は組み込みの pr-batch の profile（Issue #211）のテスト。
package prbatchtests_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
)

// profilesBody は共通 1 行と、必須の 3 つの profile に extra を足した profiles.toml の本文。
func profilesBody(extra string) string {
	return "[common]\nrules = [\"x\"]\n[profile.sweep]\nrules = [\"a\"]\n[profile.fix]\nrules = [\"b\"]\n[profile.investigate]\nrules = [\"c\"]\n" + extra
}

func writeProfiles(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profiles.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Issue #211: 組み込みの pr-batch は、複数の PR 向けの条件で、merge と同じ共通の条件の外し方をする。profiles.toml が無くても使える。
func TestLoadProfilesBuiltinPRBatch(t *testing.T) {
	for name, path := range map[string]string{
		"既定":                "",
		"merge・pr-batch なし": writeProfiles(t, profilesBody("")),
	} {
		p, err := config.LoadProfiles(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, ok := p.Profiles[config.PRBatchProfile]
		if !ok || b.Name != "pr-batch" || b.NoCommon || len(b.Rules) == 0 {
			t.Fatalf("%s: pr-batch = %+v", name, b)
		}
		if m := p.Profiles[config.MergeProfile]; !reflect.DeepEqual(b.OmitCommon, m.OmitCommon) {
			t.Errorf("%s: omit_common が merge と違う: %q / %q", name, b.OmitCommon, m.OmitCommon)
		}
		if !strings.Contains(strings.Join(b.Rules, "\n"), "複数の PR") {
			t.Errorf("%s: 複数の PR 向けの条件がない: %q", name, b.Rules)
		}
		for _, r := range b.Rules {
			if strings.Contains(r, "指定された 1 本の PR") || strings.Contains(r, "`head`") {
				t.Errorf("%s: 1 本の PR 向けの文が残っている: %q", name, r)
			}
		}
		if name == "既定" {
			for _, r := range b.OmitCommon {
				if !slices.Contains(p.Common, r) {
					t.Errorf("omit_common の文面が共通の条件と一致しない（pr-batch に %q が戻る）: %q", r, p.Common)
				}
			}
		}
	}
}

// 設定に pr-batch があればそれを使う（組み込みで上書きしない）。merge を書き換えても pr-batch には効かない。
func TestLoadProfilesConfiguredPRBatchWins(t *testing.T) {
	p, err := config.LoadProfiles(writeProfiles(t, profilesBody("[profile.pr-batch]\nrules = [\"自分の条件\"]\n[profile.merge]\nrules = [\"自分の merge\"]\n")))
	if err != nil {
		t.Fatal(err)
	}
	if b := p.Profiles["pr-batch"]; !reflect.DeepEqual(b.Rules, []string{"自分の条件"}) || len(b.OmitCommon) != 0 {
		t.Fatalf("pr-batch = %+v", b)
	}
	p, err = config.LoadProfiles(writeProfiles(t, profilesBody("[profile.merge]\nrules = [\"自分の merge\"]\n")))
	if err != nil {
		t.Fatal(err)
	}
	if b := p.Profiles["pr-batch"]; reflect.DeepEqual(b.Rules, []string{"自分の merge"}) || len(b.Rules) == 0 {
		t.Fatalf("merge の書き換えが pr-batch に効いた: %+v", b)
	}
}
