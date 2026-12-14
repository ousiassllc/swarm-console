package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestLoadProfilesDefault(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "profiles.toml")} {
		p, err := LoadProfiles(path)
		if err != nil {
			t.Fatalf("%q: %v", path, err)
		}
		if len(p.Common) != 16 || !strings.Contains(p.Common[14], "{report_path}") || !strings.Contains(p.Common[14], "## 要点") || !strings.Contains(p.Common[14], "- 状態: 完了") || !strings.Contains(p.Common[15], "バックグラウンド") {
			t.Fatalf("common = %v", p.Common)
		}
		if got := len(p.Profiles); got != 5 { // sweep・fix・investigate と、組み込みの merge・pr-batch
			t.Fatalf("profiles = %v", p.Profiles)
		}
		if inv := p.Profiles["investigate"]; inv.Name != "investigate" || len(inv.Rules) != 2 {
			t.Fatalf("investigate = %+v", inv)
		}
		if f := p.Profiles["fix"]; len(f.Rules) != 1 || !strings.HasPrefix(f.Rules[0], "PR は 1 本まで。バグの再現確認") {
			t.Fatalf("fix = %+v", f)
		}
		if !strings.HasPrefix(p.Common[0], "コミットは必ず `git commit -s`") {
			t.Fatalf("common[0] = %q", p.Common[0])
		}
	}
}

func profilesBody(common, extra string) string {
	return "[common]\nrules = [" + common + "]\n" +
		"[profile.sweep]\nrules = [\"a\"]\n[profile.fix]\nrules = [\"b\"]\n[profile.investigate]\nrules = [\"c\"]\n" + extra
}

func TestLoadProfilesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.toml")
	body := profilesBody(`"共通 {report_path} と {report_path}"`, "[profile.docs]\nrules = [\"d {report_path}\"]\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := LoadProfiles(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Common, []string{"共通 {report_path} と {report_path}"}) || len(p.Profiles) != 6 ||
		!reflect.DeepEqual(p.Profiles["docs"], Profile{Name: "docs", Rules: []string{"d {report_path}"}}) {
		t.Fatalf("%+v", p)
	}
}

func TestLoadProfilesRejects(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"common なし", "[profile.sweep]\nrules=[]\n[profile.fix]\nrules=[]\n[profile.investigate]\nrules=[]\n", "[common]"},
		{"sweep なし", "[common]\nrules=[\"a\"]\n[profile.fix]\nrules=[]\n[profile.investigate]\nrules=[]\n", "profile.sweep"},
		{"fix なし", "[common]\nrules=[\"a\"]\n[profile.sweep]\nrules=[]\n[profile.investigate]\nrules=[]\n", "profile.fix"},
		{"investigate なし", "[common]\nrules=[\"a\"]\n[profile.sweep]\nrules=[]\n[profile.fix]\nrules=[]\n", "profile.investigate"},
		{"空のルール", profilesBody(`""`, ""), "common の rules[0] が空"},
		{"空白だけのルール", profilesBody(`"  "`, ""), "空"},
		{"改行入りのルール", profilesBody(`"a\nb"`, ""), "1 行"},
		{"CR 入りのルール", profilesBody(`"a\rb"`, ""), "1 行"},
		{"未知のプレースホルダー", profilesBody(`"{pane} を見る"`, ""), "{pane}"},
		{"空のプレースホルダー", profilesBody(`"{}"`, ""), "{}"},
		{"二重の波括弧", profilesBody(`"{{report_path}}"`, ""), "プレースホルダー"},
		{"位置のプレースホルダー", profilesBody(`"x"`, "[profile.docs]\nrules=[\"{pos}\"]\n"), "profile.docs"},
		{"プロファイル名", profilesBody(`"x"`, "[profile.\"a b\"]\nrules=[\"x\"]\n"), "プロファイル名"},
		{"未知のキー", profilesBody(`"x"`, "[profile.docs]\nrule = [\"x\"]\n"), "未知のキー"},
		{"未知のトップキー", profilesBody(`"x"`, "[other]\na=1\n"), "未知のキー"},
		{"壊れた TOML", "[common\n", "TOML"},
		{"inherit_common が文字列", profilesBody(`"x"`, "[profile.docs]\ninherit_common = \"false\"\nrules=[\"x\"]\n"), "TOML"},
		{"inherit_common が数値", profilesBody(`"x"`, "[profile.docs]\ninherit_common = 0\nrules=[\"x\"]\n"), "TOML"},
		{"common に inherit_common", "[common]\ninherit_common = true\nrules=[\"x\"]\n[profile.sweep]\nrules=[]\n[profile.fix]\nrules=[]\n[profile.investigate]\nrules=[]\n", "未知のキー"},
		{"profile の未知のキー（inherit_common の綴り違い）", profilesBody(`"x"`, "[profile.docs]\ninherit-common = false\nrules=[\"x\"]\n"), "未知のキー"},
		{"inherit_common=false で rules なし", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[]\n"), "profile.docs"},
		{"inherit_common=false で秘密の条件なし", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[\""+reportRule+"\"]\n"), "秘密"},
		{"inherit_common=false で最終報告の条件なし", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[\""+secretRule+"\"]\n"), "最終報告"},
		{"最終報告に {report_path} なし", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[\""+secretRule+"\", \""+strings.ReplaceAll(reportRule, "{report_path}", "報告ファイル")+"\"]\n"), "最終報告"},
		{"最終報告に ## 要点 なし", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[\""+secretRule+"\", \""+strings.ReplaceAll(reportRule, "## 要点", "要約")+"\"]\n"), "最終報告"},
		{"最終報告に要点のキーが欠ける", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[\""+secretRule+"\", \""+strings.ReplaceAll(reportRule, "次の一手", "次")+"\"]\n"), "最終報告"},
		{"要点のキーが別々の rule に分かれる", profilesBody(`"x"`, "[profile.docs]\ninherit_common = false\nrules=[\""+secretRule+"\", \"{report_path} に ## 要点 を書く\", \"やったこと・結果・悠太さんに聞きたいこと・次の一手\"]\n"), "最終報告"},
		{"設定の merge も inherit_common=false なら検査する", profilesBody(`"x"`, "[profile.merge]\ninherit_common = false\nrules=[\""+secretRule+"\"]\n"), "profile.merge"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "profiles.toml")
			if err := os.WriteFile(path, []byte(tt.body), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := LoadProfiles(path)
			if err == nil {
				t.Fatalf("エラーのはず: %+v", p)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, %q を含むはず", err, tt.want)
			}
		})
	}
}

func TestLoadProfilesUnreadable(t *testing.T) {
	// ファイルが無いのとは違い、ディレクトリなど読めないものは組み込みに黙って落とさずエラー。
	if _, err := LoadProfiles(t.TempDir()); err == nil {
		t.Fatal("ディレクトリはエラーのはず")
	}
}

// 共通の「マージ・Issue の close・デプロイはしない。」。merge だけが omit_common で外す（Issue #208）。
const mergeForbiddenRule = "マージ・Issue の close・デプロイはしない。"

// 共通の「CI が緑になったら止める。」。merge はマージ後に main の CI を待って報告するので、これも omit_common で外す。
const stopAtGreenRule = "CI が緑になったら止める。"

// 秘密と最終報告の条件（inherit_common = false の profile に必須。固定の判定基準は profiles.go の secretRuleWords・reportRuleWords）。
const (
	secretRule = "秘密を書かない。" //nolint:gosec // G101 の誤検知（条件の文面）
	reportRule = "最終報告を {report_path} にも書く。先頭に「## 要点」ブロック（キーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」）を置く。"
)

func writeProfiles(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profiles.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// 組み込みの merge profile（Issue #175・#208）: 共通の条件を付け（inherit_common 既定）、共通の「マージ・Issue の close・デプロイはしない。」だけ omit_common で外す。
// 秘密・最終報告・ジョブの行は共通から来るので merge の rules には複製しない。profiles.default.toml が唯一の定義。
func TestLoadProfilesBuiltinMerge(t *testing.T) {
	for name, path := range map[string]string{
		"既定":              "",
		"ファイル無し":          filepath.Join(t.TempDir(), "nope.toml"),
		"merge の無い設定ファイル": writeProfiles(t, profilesBody(`"x"`, "")),
	} {
		p, err := LoadProfiles(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		m, ok := p.Profiles[MergeProfile]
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

// omit_common は inherit_common = false の profile では意味が無いのでエラー。omit_common の各行も空でない 1 行。
func TestLoadProfilesOmitCommonValidation(t *testing.T) {
	for name, extra := range map[string]string{
		"NoCommon と併用": "[profile.a]\ninherit_common = false\nomit_common = [\"x\"]\nrules=[\"" + secretRule + "\", \"" + reportRule + "\"]\n",
		"空の行":          "[profile.a]\nomit_common = [\" \"]\nrules=[\"a\"]\n",
		"配列でない":        "[profile.a]\nomit_common = \"x\"\nrules=[\"a\"]\n",
	} {
		if _, err := LoadProfiles(writeProfiles(t, profilesBody(`"x"`, extra))); err == nil {
			t.Errorf("%s: エラーのはず", name)
		}
	}
	p, err := LoadProfiles(writeProfiles(t, profilesBody(`"x", "y"`, "[profile.a]\nomit_common = [\"y\", \"無い行\"]\nrules=[\"a\"]\n")))
	if err != nil {
		t.Fatal(err)
	}
	if a := p.Profiles["a"]; a.NoCommon || !reflect.DeepEqual(a.OmitCommon, []string{"y", "無い行"}) {
		t.Errorf("a = %+v", a)
	}
}

// 設定に merge があればそれを使う（組み込みで上書きしない）。必須ではない。
func TestLoadProfilesConfiguredMergeWins(t *testing.T) {
	body := profilesBody(`"x"`, "[profile.merge]\ninherit_common = false\nrules = [\""+secretRule+"\", \""+reportRule+"\"]\n")
	p, err := LoadProfiles(writeProfiles(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if m := p.Profiles["merge"]; !m.NoCommon || !reflect.DeepEqual(m.Rules, []string{secretRule, reportRule}) {
		t.Fatalf("merge = %+v", m)
	}
}

// inherit_common: 省略は true（共通を付ける）。true・false を書ける。false の profile は必須条件を満たせば通る。
func TestLoadProfilesInheritCommon(t *testing.T) {
	extra := "[profile.a]\nrules=[\"a\"]\n[profile.b]\ninherit_common = true\nrules=[\"b\"]\n" +
		"[profile.c]\ninherit_common = false\nrules=[\"" + secretRule + "\", \"" + reportRule + "\", \"c\"]\n"
	p, err := LoadProfiles(writeProfiles(t, profilesBody(`"x"`, extra)))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"a": false, "b": false, "c": true, "sweep": false, "fix": false, "investigate": false, "merge": false} {
		if got := p.Profiles[name].NoCommon; got != want {
			t.Errorf("%s.NoCommon = %v, want %v", name, got, want)
		}
	}
}

// 組み込みの common・sweep・fix・investigate の文面が変わっていない（#175・#176・#180 で変えてよいのは common の最終報告の行と、#180 のバックグラウンドのジョブの行だけ）。
func TestLoadProfilesDefaultTextUnchangedExceptReport(t *testing.T) {
	p, err := LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	wantCommon := []string{
		"コミットは必ず `git commit -s` で行う（cherry-pick も `-s`）。マージは `git merge --signoff`。",
		"force push・rebase・amend・squash・reset・`--no-verify` はしない。フックが落ちたら止めて報告する。",
		"リモートブランチは作業用でも消さない（削除はローカルだけ）。",
		mergeForbiddenRule,
		"トークン・パスワードなどの秘密をコード・ログ・PR・Issue に書かない。",
		"オーナーの checkout と `~/dotfiles` には触らず、worktree で作業する。",
		stopAtGreenRule,
		"pkill・killall などパターンでプロセスを止めない。止めるのは自分で起動したものだけで、PID を指定して止める。",
		"push は `git push origin HEAD:refs/heads/<ブランチ>` で行う。",
		"`core.hooksPath` を上書きしない。",
		"CI・ジョブの再実行をしない。落ちたら直すか、止めて報告する。",
		"テストを消す・skip する・期待値を緩めるだけで進めない。",
		"テスト用の HOME やプロセスを立てたら、止める前に `/proc/<pid>/environ` の HOME を確かめ、PID を指定して止める。",
		"調べるための workflow を push しない・動かさない。",
		"最終報告を {report_path} にも書く。先頭に「## 要点」ブロック（最初の項目は状態行で、`- 状態: 完了`・`- 状態: 判断待ち`・`- 状態: 失敗` のどれか 1 つをそのまま書く。続くキーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」）を置き、「結果」には PR・head・CI を書く。マージしたなら、同じ「結果」にマージ SHA と親も書く。",
		"「状態: 完了」と書く前に、自分で始めたバックグラウンドのジョブ・サービスをすべて終わらせる（終わらせられないなら「状態: 判断待ち」にする）。",
	}
	if !reflect.DeepEqual(p.Common, wantCommon) {
		t.Errorf("common = %q", p.Common)
	}
	want := map[string][]string{
		"sweep": {"PR は 1 本まで（`--single-pr`）。PR を出して CI が緑になったら止まる。"},
		"fix":   {"PR は 1 本まで。バグの再現確認と回帰テストを含める。PR を出して CI が緑になったら止まる。"},
		"investigate": {
			"調査だけを行い、ファイルの変更・コミット・push・PR 作成はしない。",
			"分かったこと・根拠・残りの判断を報告する。",
		},
	}
	for name, rules := range want {
		if got := p.Profiles[name]; !reflect.DeepEqual(got.Rules, rules) || got.NoCommon {
			t.Errorf("%s = %+v", name, got)
		}
	}
}
