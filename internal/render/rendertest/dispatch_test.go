package rendertest

import (
	"errors"
	"slices"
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
// 変わらないことを、ゴールデンで固定する。merge は共通の条件から「マージ・Issue の close・デプロイはしない。」だけ外し、
// そのあとに merge の条件 7 行が続く（Issue #175・#208）。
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

// conditionsOf は指示文の「## 条件」の各行（先頭の「- 」付き）。
func conditionsOf(t *testing.T, sent string) []string {
	t.Helper()
	_, after, ok := strings.Cut(sent, "## 条件\n")
	if !ok {
		t.Fatalf("条件が無い:\n%s", sent)
	}
	return strings.Split(strings.TrimSuffix(after, "\n"), "\n")
}

// Issue #175: inherit_common = false の profile は共通の条件を付けず、profile の条件 → extra_rules の順。
// 共通の条件を付ける profile と、条件の本数・順序がはっきり違う。
func TestDispatchNoCommonOmitsCommonRules(t *testing.T) {
	profiles := testProfiles()
	solo, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: "solo", ExtraRules: []string{"E"}, Profiles: profiles, ReportDir: "/r", Pos: "T1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"- この条件だけを付ける", "- 報告先は `/r/T1.md`", "- E"}
	if got := conditionsOf(t, solo); !slices.Equal(got, want) {
		t.Errorf("条件 = %q, want %q", got, want)
	}
}

// Issue #208: merge は共通の条件から omit_common に完全一致する行だけ外し、順は変えない（共通 → merge の条件 → extra_rules）。
func TestDispatchOmitCommonDropsOnlyMatchingRule(t *testing.T) {
	profiles := testProfiles()
	merge, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: "merge", ExtraRules: []string{"E"}, Profiles: profiles, ReportDir: "/r", Pos: "T1"})
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, c := range profiles.Common {
		if c != "マージ・Issue の close・デプロイはしない" {
			want = append(want, "- "+strings.ReplaceAll(c, "{report_path}", "/r/T1.md"))
		}
	}
	for _, r := range profiles.Profiles["merge"].Rules {
		want = append(want, "- "+r)
	}
	want = append(want, "- E")
	if got := conditionsOf(t, merge); !slices.Equal(got, want) {
		t.Errorf("条件 = %q\nwant %q", got, want)
	}
	if len(want) != len(profiles.Common)-1+len(profiles.Profiles["merge"].Rules)+1 {
		t.Fatalf("外れたのが 1 行ではない: %d", len(want))
	}
	// 同じ共通の条件でも、omit_common の無い profile には外れない。
	fix, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: "fix", Profiles: profiles, ReportDir: "/r", Pos: "T1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fix, "- マージ・Issue の close・デプロイはしない\n") {
		t.Errorf("fix に共通の「マージしない」が無い:\n%s", fix)
	}
}

// Issue #208: 組み込みの profiles.default.toml で合成した指示文の「## 条件」。
// 共通 16 行のうち、新しい 7 行（決まり）は全 profile に付く。「マージ・Issue の close・デプロイはしない。」「CI が緑になったら止める。」は merge だけに付かず、
// merge には代わりに「head 不一致・競合・必須 CI が pass でなければ止まる」「--close に無い Issue は close しない」が付く。
func TestDispatchBuiltinCompositionPerProfile(t *testing.T) {
	profiles, err := config.LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	newCommon := []string{
		"pkill・killall などパターンでプロセスを止めない。止めるのは自分で起動したものだけで、PID を指定して止める。",
		"push は `git push origin HEAD:refs/heads/<ブランチ>` で行う。",
		"`core.hooksPath` を上書きしない。",
		"CI・ジョブの再実行をしない。落ちたら直すか、止めて報告する。",
		"テストを消す・skip する・期待値を緩めるだけで進めない。",
		"テスト用の HOME やプロセスを立てたら、止める前に `/proc/<pid>/environ` の HOME を確かめ、PID を指定して止める。",
		"調べるための workflow を push しない・動かさない。",
	}
	const forbidden = "マージ・Issue の close・デプロイはしない。"
	const stopAtGreen = "CI が緑になったら止める。" // merge はマージ後に main の CI を待って報告するので外す
	mergeStops := []string{"head が指定された SHA と一致しない", "競合", "必須の CI が pass でない", "`--close` に無い Issue は close しない。"}
	path := pane.ReportPath("/r", "T1")
	for _, profile := range []string{"sweep", "fix", "investigate", "merge"} {
		sent, err := render.Dispatch(render.DispatchInput{Task: "T", Profile: profile, Profiles: *profiles, ReportDir: "/r", Pos: "T1"})
		if err != nil {
			t.Fatal(err)
		}
		conds := conditionsOf(t, sent)
		for _, r := range newCommon {
			if !slices.Contains(conds, "- "+r) {
				t.Errorf("%s: 共通の決まりが付いていない: %q", profile, r)
			}
		}
		if got := slices.Contains(conds, "- "+forbidden); got == (profile == "merge") {
			t.Errorf("%s: 「マージしない」が付いている = %v", profile, got)
		}
		if got := slices.Contains(conds, "- "+stopAtGreen); got == (profile == "merge") {
			t.Errorf("%s: 「CI が緑になったら止める」が付いている = %v", profile, got)
		}
		var want []string
		for _, c := range profiles.Common {
			if profile == "merge" && (c == forbidden || c == stopAtGreen) {
				continue
			}
			want = append(want, "- "+strings.ReplaceAll(c, "{report_path}", path))
		}
		for _, r := range profiles.Profiles[profile].Rules {
			want = append(want, "- "+r)
		}
		if !slices.Equal(conds, want) {
			t.Errorf("%s: 条件 = %q\nwant %q", profile, conds, want)
		}
		if profile == "merge" {
			if len(conds) != 14+7 {
				t.Errorf("merge の条件は 21 行（共通 14 + merge 7）のはず: %d", len(conds))
			}
			for _, w := range mergeStops {
				if !strings.Contains(sent, w) {
					t.Errorf("merge に %q が付いていない", w)
				}
			}
		} else if len(conds) != 16+len(profiles.Profiles[profile].Rules) {
			t.Errorf("%s: 条件の本数 = %d", profile, len(conds))
		}
		for _, w := range mergeStops[:3] {
			if profile != "merge" && strings.Contains(sent, w) {
				t.Errorf("%s に merge の条件 %q が付いている", profile, w)
			}
		}
	}
}
