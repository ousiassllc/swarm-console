package transcript

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// otherPrefix は omp が「その他」に打った文字の答えの前に付ける文字（omp v19 の `Other: <文字>`）。
const otherPrefix = "Other: "

var recommendedSuffix = regexp.MustCompile(`(?i)\s*\(recommended\)\s*$`)

// Form は ask の質問を agent.FormQuestion にする。文言の ` (recommended)` は外して Recommended に移す（omp アダプタの ParseCard と同じ）。
// 「その他」の行は、tern の画面に組み立てるカードと同じく、どの質問にも付くとする。
func Form(qs []Question) []agent.FormQuestion {
	out := make([]agent.FormQuestion, len(qs))
	for i, q := range qs {
		out[i] = agent.FormQuestion{Question: q.Question, Multi: q.Multi, Dropdown: q.Dropdown, AllowsCustom: true, Options: make([]agent.Option, len(q.Options))}
		for j, label := range q.Options {
			rec := (q.HasRecommended && j == q.Recommended) || recommendedSuffix.MatchString(label)
			out[i].Options[j] = agent.Option{N: j + 1, Label: recommendedSuffix.ReplaceAllString(label, ""), Recommended: rec}
		}
	}
	return out
}

// AskAnswers は path の会話の記録で、callID の ask の結果（toolResult の details.answers）に確定した答えを、form の選択肢の番号にする（Issue #185）。
// 答えは記録の順（form の質問の順）。form より多い答えは、選択肢と結び付けずに空のまま返す。
// 記録が読めない・結果がまだ無いときは ok=false。取り消されたなどで答えが無いときは ok=true で空。
func AskAnswers(path, callID string, form []agent.FormQuestion) ([]agent.AskAnswer, bool) {
	msgs, ok := Read(path)
	if !ok {
		return nil, false
	}
	recorded, ok := AskResult(msgs, callID)
	if !ok {
		return nil, false
	}
	out := make([]agent.AskAnswer, len(recorded))
	for i, text := range recorded {
		if i < len(form) {
			out[i] = answerOf(form[i], text)
		}
	}
	return out, true
}

// answerOf は omp が記録した 1 問の答えの文言を、q の選択肢の番号にする。omp は選んだ選択肢の文言を書き、複数選択なら選択肢の順に ", " でつなぎ、
// 「その他」の文字は `Other: <文字>` として最後に付ける。結び付かない部分があれば、答えを読めなかったとして空を返す。
func answerOf(q agent.FormQuestion, text string) agent.AskAnswer {
	if text == "" {
		return agent.AskAnswer{}
	}
	if n := optionByLabel(q, text); n > 0 {
		return agent.AskAnswer{Picks: []int{n}}
	}
	var ans agent.AskAnswer
	for rest := text; rest != ""; {
		if strings.HasPrefix(rest, otherPrefix) {
			ans.Custom = true
			break
		}
		part, after, _ := strings.Cut(rest, ", ")
		n := optionByLabel(q, part)
		if n == 0 {
			return agent.AskAnswer{}
		}
		ans.Picks = append(ans.Picks, n)
		rest = after
	}
	return ans
}

// optionByLabel は q のうち文言が label の選択肢の番号（1 始まり）。無ければ 0。
// 空白と ` (recommended)` を除いて比べる（記録の文言と、ask の引数から読んだ文言の整形の違いを吸収する）。
func optionByLabel(q agent.FormQuestion, label string) int {
	want := labelKey(label)
	for _, o := range q.Options {
		if labelKey(o.Label) == want {
			return o.N
		}
	}
	return 0
}

func labelKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, recommendedSuffix.ReplaceAllString(s, ""))
}
