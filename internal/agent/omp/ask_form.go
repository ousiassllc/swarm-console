package omp

import (
	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/omp/transcript"
)

var _ agent.AskForm = (*adapter)(nil)

// AskForm は pid の omp の会話の記録の、答え待ちの ask の全問（agent.AskForm。Issue #185）。普通の画面・tern の画面のどちらのペインでも同じ。
func (a *adapter) AskForm(pid int) ([]agent.FormQuestion, bool) {
	msgs, ok := transcript.Read(a.sessionFile(pid))
	call, pending := transcript.PendingAsk(msgs)
	if !ok || !pending {
		return nil, false
	}
	form := formOf(transcript.ParseAsk(call.Args))
	return form, len(form) > 0
}

// formOf は ask の質問を agent.FormQuestion にする。文言の ` (recommended)` は外して Recommended に移す（ParseCard と同じ）。
// 「その他」の行は、組み立てる画面（askCard）と同じく、どの質問にも付くとする。
func formOf(qs []transcript.Question) []agent.FormQuestion {
	out := make([]agent.FormQuestion, len(qs))
	for i, q := range qs {
		out[i] = agent.FormQuestion{Question: q.Question, Multi: q.Multi, AllowsCustom: true, Options: make([]agent.Option, len(q.Options))}
		for j, label := range q.Options {
			rec := (q.HasRecommended && j == q.Recommended) || recommendedRE.MatchString(label)
			out[i].Options[j] = agent.Option{N: j + 1, Label: recommendedRE.ReplaceAllString(label, ""), Recommended: rec}
		}
	}
	return out
}
