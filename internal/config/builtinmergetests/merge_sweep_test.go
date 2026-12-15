// Package builtinmergetests は組み込みの merge（Issue #175・#208）・merge-sweep（Issue #216）の profile のテスト。
package builtinmergetests_test

import (
	"os"
	"path/filepath"
	"reflect"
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

// Issue #216: 組み込みの merge-sweep はベースへのマージを許さない。共通の条件を 1 行も外さず（omit_common なし）、
// 「マージ」に触れる行はどれも禁止の文（「しない」）で、通常マージを命じる pr-batch・merge の行を付けない。profiles.toml が無くても使える。
func TestLoadProfilesBuiltinMergeSweepForbidsMerge(t *testing.T) {
	for name, path := range map[string]string{
		"既定":             "",
		"merge-sweep なし": writeProfiles(t, profilesBody("")),
	} {
		p, err := config.LoadProfiles(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s, ok := p.Profiles[config.MergeSweepProfile]
		if !ok || s.Name != "merge-sweep" || s.NoCommon || len(s.OmitCommon) != 0 || len(s.Rules) == 0 {
			t.Fatalf("%s: merge-sweep = %+v（共通の条件を外していないこと）", name, s)
		}
		for _, r := range s.Rules {
			if strings.Contains(r, "マージ") && !strings.Contains(r, "しない") {
				t.Errorf("%s: マージを許す行がある: %q", name, r)
			}
			for _, allowed := range []string{"通常マージすること", "`/pr-batch`", "`/merge-closeout`", "`head`", "マージの後は"} {
				if strings.Contains(r, allowed) {
					t.Errorf("%s: pr-batch・merge のマージを許す行 %q が残っている: %q", name, allowed, r)
				}
			}
		}
		if !strings.Contains(strings.Join(s.Rules, "\n"), "ベースへマージしない") {
			t.Errorf("%s: ベースへのマージを禁じる行がない: %q", name, s.Rules)
		}
		if name == "既定" {
			for _, want := range []string{"マージ・Issue の close・デプロイはしない。", "CI が緑になったら止める。"} {
				found := false
				for _, c := range p.Common {
					found = found || c == want
				}
				if !found {
					t.Errorf("共通の条件に %q がない（merge-sweep に残す行が無い）", want)
				}
			}
		}
	}
}

// 設定に merge-sweep があればそれを使う（組み込みで上書きしない）。merge・pr-batch を書き換えても merge-sweep には効かない。
func TestLoadProfilesConfiguredMergeSweepWins(t *testing.T) {
	p, err := config.LoadProfiles(writeProfiles(t, profilesBody("[profile.merge-sweep]\nrules = [\"自分の条件\"]\n")))
	if err != nil {
		t.Fatal(err)
	}
	if s := p.Profiles["merge-sweep"]; !reflect.DeepEqual(s.Rules, []string{"自分の条件"}) || len(s.OmitCommon) != 0 {
		t.Fatalf("merge-sweep = %+v", s)
	}
	p, err = config.LoadProfiles(writeProfiles(t, profilesBody("[profile.merge]\nrules = [\"自分の merge\"]\n[profile.pr-batch]\nrules = [\"自分の pr-batch\"]\n")))
	if err != nil {
		t.Fatal(err)
	}
	if s := p.Profiles["merge-sweep"]; len(s.Rules) < 2 || s.Rules[0] == "自分の merge" || s.Rules[0] == "自分の pr-batch" {
		t.Fatalf("merge・pr-batch の書き換えが merge-sweep に効いた: %+v", s)
	}
}
