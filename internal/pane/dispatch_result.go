package pane

import "github.com/ousiassllc/swarm-console/internal/agent"

// Unconfirmed は受理を確かめきれず、送れていない根拠も無いか。
func (r DispatchResult) Unconfirmed() bool { return r.Unknown && !r.NotDelivered }

// Proceeds は受理されたか、受理を確かめきれないか。実際は作業中のことがあるので、確かめきれないものを失敗と扱わない。
// 送れていない根拠がある依頼は、受理されなかったものとする（Issue #258）。
func (r DispatchResult) Proceeds() bool { return r.Accepted || r.Unconfirmed() }

// Undecided は Unconfirmed のうち、作業中とも idle とも読めなかったか（画面が読めない・エージェントが見えない）。
// 順番待ちは受理済みにせず、読めるようになってから確かめ直す。
func (r DispatchResult) Undecided() bool {
	return r.Unconfirmed() && (r.State == agent.StateUnknown || r.State == agent.StateShell)
}
