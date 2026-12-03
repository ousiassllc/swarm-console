package rendertest

import (
	"errors"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/render"
)

func TestDispatchGolden(t *testing.T) {
	for _, profile := range []string{"sweep", "fix", "investigate", "merge"} {
		for _, withCmd := range []bool{true, false} {
			for _, withExtra := range []bool{true, false} {
				in := render.DispatchInput{
					Task: "Issue #982 を実装する。\n詳細は指示ファイルを見る。", Profile: profile,
					Profiles: testProfiles(), ReportDir: reportDir, Pos: "B4",
				}
				name := "dispatch." + profile
				if withCmd {
					in.Command = "/issue-sweep #982 --single-pr --base main"
					if profile == "merge" {
						in.Command = "/merge-closeout 982 --head 0123456789abcdef0123456789abcdef01234567"
					}
					name += ".cmd"
				}
				if withExtra {
					in.ExtraRules = []string{"dependabot PR に触らない", "報告先は {report_path}"}
					name += ".extra"
				}
				t.Run(name, func(t *testing.T) {
					got, err := render.Dispatch(in)
					if err != nil {
						t.Fatal(err)
					}
					golden(t, name+".txt", got)
				})
			}
		}
	}
}

// セッション名に「/」を含む位置でも、指示文のパスとサーバーが探すパス（pane.ReportPath）が同じになる。
func TestDispatchReportPathMatchesPane(t *testing.T) {
	for _, tc := range []struct{ pos, want string }{
		{"a/b:T1", "/r/a_b_T1.md"},
		{"work:B2", "/r/work_B2.md"},
	} {
		got, err := render.Dispatch(render.DispatchInput{
			Task: "T", Profile: "fix", Profiles: testProfiles(), ReportDir: "/r", Pos: tc.pos,
		})
		if err != nil {
			t.Fatal(err)
		}
		if p := pane.ReportPath("/r", tc.pos); p != tc.want || !strings.Contains(got, "`"+p+"`") {
			t.Errorf("pos %q: pane.ReportPath=%q want %q, 指示文:\n%s", tc.pos, p, tc.want, got)
		}
	}
}

func TestDispatchShape(t *testing.T) {
	got, err := render.Dispatch(render.DispatchInput{
		Command: "/x", Task: "T", Profile: "fix", ExtraRules: []string{"E"},
		Profiles: testProfiles(), ReportDir: "/r", Pos: "work:B2",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "/x\n\n## やること\nT\n\n## 条件\n" +
		"- コミットは必ず `git commit -s`（cherry-pick も `-s`）、マージは `git merge --signoff`\n" +
		"- マージ・Issue の close・デプロイはしない\n" +
		"- 最終報告を `/r/work_B2.md` にも書く。先頭に「## 要点」ブロック（キーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」）を置き、「結果」には PR・head・CI を書く。マージしたなら、同じ「結果」にマージ SHA と親も書く\n" +
		"- PR は 1 本まで。バグの再現確認と回帰テストを含める。PR を出して CI が緑になったら止まる\n" +
		"- E\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "{report_path}") || !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") {
		t.Fatal("置換漏れ・末尾改行")
	}
}

func TestDispatchUnknownProfile(t *testing.T) {
	for _, p := range []string{"nope", "", "SWEEP"} {
		_, err := render.Dispatch(render.DispatchInput{Task: "t", Profile: p, Profiles: testProfiles()})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.InvalidArgs || ae.Details["field"] != "profile" {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestDispatchDeterministic(t *testing.T) {
	in := render.DispatchInput{Task: "t", Profile: "sweep", Profiles: testProfiles(), ReportDir: reportDir, Pos: "T1"}
	first, _ := render.Dispatch(in)
	for i := 0; i < 100; i++ {
		if got, _ := render.Dispatch(in); got != first {
			t.Fatal("出力が変わった")
		}
	}
}

// Issue #120: 作業中に足す追加の指示は、見出し以外は dispatch と同じ形（同じ条件・同じ順・同じ {report_path} の置換）。
func TestDispatchFollowUpDiffersOnlyInHeading(t *testing.T) {
	for _, profile := range []string{"sweep", "fix", "investigate", "merge"} {
		in := render.DispatchInput{
			Task: "テストを足す。\n2 行目", Profile: profile, ExtraRules: []string{"E", "報告先は {report_path}"},
			Profiles: testProfiles(), ReportDir: "/r", Pos: "work:B2",
		}
		base, err := render.Dispatch(in)
		if err != nil {
			t.Fatal(err)
		}
		in.FollowUp = true
		follow, err := render.Dispatch(in)
		if err != nil {
			t.Fatal(err)
		}
		const heading = "## 追加の指示（いまの作業への追記。条件は dispatch で渡したものと同じ）"
		if !strings.HasPrefix(follow, heading+"\nテストを足す。\n2 行目\n\n## 条件\n") {
			t.Fatalf("%s: 追加の指示の形が違う:\n%s", profile, follow)
		}
		if want := strings.Replace(base, "## やること", heading, 1); follow != want {
			t.Fatalf("%s: 見出し以外が dispatch と違う\ngot:\n%s\nwant:\n%s", profile, follow, want)
		}
		if strings.Contains(follow, "{report_path}") {
			t.Fatalf("%s: 置換漏れ", profile)
		}
	}
}

// 組み込みの profiles.default.toml（実際の文面）で組み立てた指示文。共通条件 8（Issue #176）以外の sweep・fix・investigate の文面は
// 変わらないことを、ゴールデンで固定する。merge は共通の条件を付けず、組み込みの 10 行だけが「## 条件」に入る（Issue #175）。
func TestDispatchBuiltinProfilesGolden(t *testing.T) {
	profiles, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"sweep", "fix", "investigate", "merge"} {
		t.Run(profile, func(t *testing.T) {
			got, err := render.Dispatch(render.DispatchInput{
				Task: "Issue #982 を実装する。", Profile: profile, Profiles: *profiles, ReportDir: reportDir, Pos: "B4",
				ExtraRules: []string{"dependabot PR に触らない"},
			})
			if err != nil {
				t.Fatal(err)
			}
			golden(t, "dispatch.builtin."+profile+".txt", got)
		})
	}
}

// Issue #175: inherit_common = false の profile は共通の条件を付けず、profile の条件 → extra_rules の順。
// 共通の条件を付ける profile と、条件の本数・順序がはっきり違う。
func TestDispatchNoCommonOmitsCommonRules(t *testing.T) {
	profiles := testProfiles()
	merge, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: "merge", ExtraRules: []string{"E"}, Profiles: profiles, ReportDir: "/r", Pos: "T1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, common := range profiles.Common {
		if strings.Contains(merge, "- "+strings.ReplaceAll(common, "{report_path}", "/r/T1.md")) {
			t.Errorf("merge に共通の条件が入っています: %q", common)
		}
	}
	if strings.Contains(merge, "マージ・Issue の close・デプロイはしない") {
		t.Error("merge に共通の「マージしない」が入っています")
	}
	conds := strings.Split(strings.TrimSuffix(strings.SplitN(merge, "## 条件\n", 2)[1], "\n"), "\n")
	if len(conds) != len(profiles.Profiles["merge"].Rules)+1 || conds[len(conds)-1] != "- E" || !strings.HasPrefix(conds[0], "- このペインの仕事は") {
		t.Errorf("条件の順序・本数: %q", conds)
	}
	if strings.Contains(merge, "{report_path}") {
		t.Error("置換漏れ")
	}
}
