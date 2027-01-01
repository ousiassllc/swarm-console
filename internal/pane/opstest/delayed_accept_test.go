package opstest

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// 高負荷の omp は accept_timeout を超えてから Enter を受ける（Issue #258）。load が CPU 数を超えるなら start_timeout まで
// 送り直して待ち、指示を入力欄に残さない。
func TestDispatchUnderLoadKeepsPressingEnterPastAcceptTimeout(t *testing.T) {
	f := newFixture(t)
	f.env.Host.Load = 40
	ref, p := f.ompLargePaste(t, false)
	p.dropEnters = 7 // 2 秒おきの送り直しで、受けるのは約 14 秒後
	res, err := run(t, f.env.Clock, func() (pane.DispatchResult, error) {
		return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: "omp", Text: shortRequest()})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.Accepted || res.Unknown || res.State != agent.StateWorking || p.typed {
		t.Fatalf("res = %+v, 入力欄に残った = %v", res, p.typed)
	}
}

// 画面が idle のまま変わらなくても（描き直しが遅れる・番がすぐ終わる）、会話の記録にユーザーの指示があれば受理。
func TestSendTextAcceptedBySessionRecordWhileScreenLags(t *testing.T) {
	probe := panetest.NewProbeAdapter("omp")
	f := newFixtureWith(t, func(e *panetest.Env) { e.Adapters["omp"] = probe })
	ref := f.single(panetest.ScreenIdle("omp"), []string{"omp"})
	f.env.Tmux.OnOp(func(o panetest.Op) {
		if o.Kind == "keys" && o.Keys[0] == "Enter" {
			probe.SetReaction(101, agent.ReactionReading{Reaction: agent.ReactionUnverified, Basis: agent.BasisUserMessageNoAns})
		}
	})
	res, err := run(t, f.env.Clock, func() (pane.SendResult, error) { return f.op.SendText(context.Background(), ref, shortRequest()) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.Accepted || res.Unknown {
		t.Fatalf("res = %+v", res)
	}
	if n := f.env.Tmux.CountKeys("Enter"); n != 1 {
		t.Fatalf("受理したのに Enter を %d 回送った", n)
	}
	if got := f.env.Clock.Now().Sub(panetest.T0); got > 5*time.Second {
		t.Fatalf("記録で受理が分かるのに %v 待った", got)
	}
}
