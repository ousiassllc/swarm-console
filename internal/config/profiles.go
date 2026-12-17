package config

import (
	_ "embed" // 組み込みの初期値（profiles.default.toml）
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

//go:embed profiles.default.toml
var defaultProfilesTOML []byte

var (
	placeholderRe    = regexp.MustCompile(`\{[^{}]*\}`)
	profileNameRe    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	requiredProfiles = []string{"sweep", "fix", "investigate"}
)

const reportPathPlaceholder = "{report_path}"

// MergeProfile はマージを頼む組み込みの profile 名（Issue #175）。必須ではなく、設定に無ければ組み込みの定義を使う。
const MergeProfile = "merge"

// PRBatchProfile は複数の PR をまとめてマージする pr-batch の組み込みの profile 名（Issue #211）。MergeProfile と同じく必須ではない。
const PRBatchProfile = "pr-batch"

// MergeSweepProfile は複数の PR を 1 本の統合 PR にまとめる merge-sweep の組み込みの profile 名（Issue #216）。必須ではない。
// ベースへのマージは許さない（共通の条件を外さない）。
const MergeSweepProfile = "merge-sweep"

// PRFlowProfile・PRFlowMergeProfile は単発の PR 1 本を扱う pr-flow の組み込みの profile 名（Issue #224）。必須ではない。
// PRFlowProfile はマージを許さない（共通の条件を外さない）。PRFlowMergeProfile は --merge が付いた依頼用で、共通の「マージ・Issue の close・デプロイはしない。」だけ外し、通常マージだけを許す。
const (
	PRFlowProfile      = "pr-flow"
	PRFlowMergeProfile = "pr-flow-merge"
)

type rawRules struct {
	Rules []string `toml:"rules"`
}

// rawProfile は [profile.<name>]。InheritCommon は省略（nil）なら true。bool 以外は TOML の読み取りでエラーになる。
type rawProfile struct {
	Rules         []string `toml:"rules"`
	InheritCommon *bool    `toml:"inherit_common"`
	OmitCommon    []string `toml:"omit_common"`
}

type rawProfiles struct {
	Common  *rawRules             `toml:"common"`
	Profile map[string]rawProfile `toml:"profile"`
}

// LoadProfiles は profiles.toml を読んで検証する。ファイルが無い（または path が空）なら組み込みの初期値を返す。
// 検証（ER §6）: common と sweep・fix・investigate が必須。各 rules は空でない 1 行。
// プレースホルダーは {report_path} だけ。他の {...} はエラー。未知のキーも拒否。
// inherit_common（bool、既定 true）が false の profile は、rules に秘密と最終報告の条件が必要（checkStandalone）。
// 組み込みの merge・pr-batch・merge-sweep は必須ではなく、設定に無ければ初期値（profiles.default.toml）の定義を足す（初期値に書いた profile のうち、設定に無いもの）。
func LoadProfiles(path string) (*Profiles, error) {
	data := defaultProfilesTOML
	if path != "" {
		b, err := readLimited(path)
		switch {
		case err == nil:
			data = b
		case !errors.Is(err, os.ErrNotExist):
			return nil, fmt.Errorf("profiles: %s を読めません: %w", path, err)
		}
	}
	var raw rawProfiles
	if err := decodeStrict(data, &raw); err != nil {
		return nil, fmt.Errorf("profiles: %w", err)
	}
	p, err := buildProfiles(&raw)
	if err != nil {
		return nil, fmt.Errorf("profiles: %w", err)
	}
	return p, nil
}

func buildProfiles(raw *rawProfiles) (*Profiles, error) {
	if raw.Common == nil {
		return nil, errors.New("[common] がありません")
	}
	if err := checkRules("common", raw.Common.Rules); err != nil {
		return nil, err
	}
	out := &Profiles{Common: append([]string{}, raw.Common.Rules...), Profiles: make(map[string]Profile, len(raw.Profile))}
	for _, name := range requiredProfiles {
		if _, ok := raw.Profile[name]; !ok {
			return nil, fmt.Errorf("[profile.%s] がありません（sweep・fix・investigate は必須）", name)
		}
	}
	for name, r := range raw.Profile {
		if !profileNameRe.MatchString(name) {
			return nil, fmt.Errorf("プロファイル名 %q は英字で始まる英数字・_・- にしてください", name)
		}
		p, err := buildProfile(name, r)
		if err != nil {
			return nil, err
		}
		out.Profiles[name] = p
	}
	var def rawProfiles // 設定に無い組み込みの profile（merge・pr-batch・merge-sweep）を、初期値から足す
	err := decodeStrict(defaultProfilesTOML, &def)
	if err != nil {
		return nil, fmt.Errorf("組み込みの profiles.default.toml を読めません: %w", err)
	}
	for name, r := range def.Profile {
		if _, ok := out.Profiles[name]; !ok {
			if out.Profiles[name], err = buildProfile(name, r); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func buildProfile(name string, r rawProfile) (Profile, error) {
	where := "profile." + name
	if err := checkRules(where, r.Rules); err != nil {
		return Profile{}, err
	}
	if err := checkRules(where+".omit_common", r.OmitCommon); err != nil {
		return Profile{}, err
	}
	p := Profile{Name: name, Rules: append([]string{}, r.Rules...), NoCommon: r.InheritCommon != nil && !*r.InheritCommon, OmitCommon: slices.Clone(r.OmitCommon)}
	if p.NoCommon && len(p.OmitCommon) > 0 {
		return Profile{}, fmt.Errorf("%s は inherit_common = false なので omit_common は使えません（共通の条件を付けない profile で外す行はありません）", where)
	}
	if p.NoCommon {
		if err := checkStandalone(where, p.Rules); err != nil {
			return Profile{}, err
		}
	}
	return p, nil
}

// 共通の条件を付けない profile（inherit_common = false）が rules に必ず持つ条件の判定基準（Issue #175 決定事項 2・Issue #176）。
// 判定は rules の文字列に対する固定の部分一致で、組み込みの文面（profiles.default.toml の [profile.merge]）と同じ語を使う。
//
//   - 秘密: 1 つの rule が「秘密」と「書かない」の両方を含む。
//   - 最終報告: 1 つの rule が {report_path}・「## 要点」と、要点の 4 つのキー（やったこと・結果・悠太さんに聞きたいこと・次の一手）の全部を含む。
//
// 共通の条件を付ける profile（既定）には適用しない（既存の profiles.toml をそのまま動かすため）。
var (
	secretRuleWords = []string{"秘密", "書かない"}
	reportRuleWords = []string{reportPathPlaceholder, "## 要点", "やったこと", "結果", "悠太さんに聞きたいこと", "次の一手"}
)

// containsAll は s が words をすべて含むか。
func containsAll(s string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

// checkStandalone は inherit_common = false の profile の rules に、秘密と最終報告（## 要点ブロック指定）の条件があるか確かめる。
func checkStandalone(where string, rules []string) error {
	has := func(words []string) bool {
		for _, r := range rules {
			if containsAll(r, words) {
				return true
			}
		}
		return false
	}
	if !has(secretRuleWords) {
		return fmt.Errorf("%s は inherit_common = false なので、rules に「秘密を書かない」条件（1 つの rule に「秘密」と「書かない」）が必要です", where)
	}
	if !has(reportRuleWords) {
		return fmt.Errorf("%s は inherit_common = false なので、rules に最終報告の条件（1 つの rule に %s・「## 要点」・キー 4 つ「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」）が必要です", where, reportPathPlaceholder)
	}
	return nil
}

// checkRules は rules の各要素を検査する（空でない 1 行・プレースホルダーは {report_path} だけ）。
func checkRules(where string, rules []string) error {
	for i, r := range rules {
		if strings.TrimSpace(r) == "" {
			return fmt.Errorf("%s の rules[%d] が空です", where, i)
		}
		if strings.IndexFunc(r, unicode.IsControl) >= 0 {
			return fmt.Errorf("%s の rules[%d] に改行・制御文字は使えません（1 行で書く）", where, i)
		}
		if strings.Contains(r, "{{") || strings.Contains(r, "}}") {
			return fmt.Errorf("%s の rules[%d] に {{ または }} は使えません（プレースホルダーは %s だけ）", where, i, reportPathPlaceholder)
		}
		for _, ph := range placeholderRe.FindAllString(r, -1) {
			if ph != reportPathPlaceholder {
				return fmt.Errorf("%s の rules[%d] に使えないプレースホルダー %s があります（使えるのは %s だけ）", where, i, ph, reportPathPlaceholder)
			}
		}
	}
	return nil
}
