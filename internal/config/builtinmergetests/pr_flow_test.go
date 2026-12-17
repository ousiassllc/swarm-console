package builtinmergetests_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/config"
)

const commonNoMerge = "マージ・Issue の close・デプロイはしない。"

// Issue #224: 組み込みの pr-flow は共通の条件を 1 行も外さず（マージ禁止のまま）、通常マージを許す行を持たない。profiles.toml が無くても使える。
// pr-flow-merge は共通の「マージ・Issue の close・デプロイはしない。」だけを外し（文面の一致を固定）、通常マージだけを許し、Issue の close・デプロイの禁止は rules に残す。
func TestLoadProfilesBuiltinPRFlow(t *testing.T) {
	for name, path := range map[string]string{"既定": "", "pr-flow なし": writeProfiles(t, profilesBody(""))} {
		p, err := config.LoadProfiles(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if path == "" && !slices.Contains(p.Common, commonNoMerge) {
			t.Fatalf("%s: 共通の条件に %q が無い", name, commonNoMerge)
		}
		f, ok := p.Profiles[config.PRFlowProfile]
		if !ok || f.NoCommon || len(f.OmitCommon) != 0 || len(f.Rules) == 0 {
			t.Fatalf("%s: pr-flow = %+v（共通の条件を外していないこと）", name, f)
		}
		for _, r := range f.Rules {
			for _, allowed := range []string{"通常のマージコミット", "gh pr merge --merge", "マージしてよい"} {
				if strings.Contains(r, allowed) {
					t.Errorf("%s: pr-flow にマージを許す行 %q がある: %q", name, allowed, r)
				}
			}
		}
		m, ok := p.Profiles[config.PRFlowMergeProfile]
		if !ok || m.NoCommon || !slices.Equal(m.OmitCommon, []string{commonNoMerge}) {
			t.Fatalf("%s: pr-flow-merge = %+v（外すのは共通のマージ禁止の 1 行だけ）", name, m)
		}
		joined := strings.Join(m.Rules, "\n")
		for _, want := range []string{"`gh pr merge --merge`", "squash・rebase・fast-forward・`--admin`・`--auto` は使わない", "Issue は close しない", "デプロイを手で起こさない", "`--head <sha>` と PR の head が一致しないときもマージしない"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: pr-flow-merge に %q が無い: %q", name, want, m.Rules)
			}
		}
	}
}

// 設定に pr-flow・pr-flow-merge があればそれを使う（組み込みで上書きしない）。
func TestLoadProfilesConfiguredPRFlowWins(t *testing.T) {
	p, err := config.LoadProfiles(writeProfiles(t, profilesBody("[profile.pr-flow]\nrules = [\"自分の条件\"]\n")))
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Profiles["pr-flow"]; !slices.Equal(f.Rules, []string{"自分の条件"}) {
		t.Fatalf("pr-flow = %+v", f)
	}
	if m := p.Profiles["pr-flow-merge"]; len(m.OmitCommon) != 1 {
		t.Fatalf("pr-flow の書き換えが pr-flow-merge に効いた: %+v", m)
	}
}
