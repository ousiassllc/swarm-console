package omp

import (
	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/agent/omp/transcript"
)

var _ interface {
	agent.AskForm
	agent.AskAnswers
} = (*adapter)(nil)

// AskForm は pid の omp の会話の記録の、答え待ちの ask の全問（agent.AskForm。Issue #185）。普通の画面・tern の画面のどちらのペインでも同じ。
func (a *adapter) AskForm(pid int) ([]agent.FormQuestion, bool) {
	msgs, ok := transcript.Read(a.sessionFile(pid))
	call, pending := transcript.PendingAsk(msgs)
	if !ok || !pending {
		return nil, false
	}
	form := transcript.Form(transcript.ParseAsk(call.Args))
	return form, len(form) > 0
}

// AskAnswers は pid の omp の会話の記録の、callID の ask の結果に確定した答え（agent.AskAnswers。読み方は transcript.AskAnswers）。
func (a *adapter) AskAnswers(pid int, callID string, form []agent.FormQuestion) ([]agent.AskAnswer, bool) {
	return transcript.AskAnswers(a.sessionFile(pid), callID, form)
}
