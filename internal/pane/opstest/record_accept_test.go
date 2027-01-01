package opstest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

var userMessage = agent.ReactionReading{Reaction: agent.ReactionUnverified, Basis: agent.BasisUserMessageNoAns}

// probeFixture は会話の記録を読める擬似 omp の idle のペイン（pid は 101）。
func probeFixture(t *testing.T) (*fixture, *panetest.ProbeAdapter, pane.Ref) {
	t.Helper()
	probe := panetest.NewProbeAdapter("omp")
	f := newFixtureWith(t, func(e *panetest.Env) { e.Adapters["omp"] = probe })
	return f, probe, f.single(panetest.ScreenIdle("omp"), []string{"omp"})
}

func (f *fixture) dispatch(t *testing.T, ref pane.Ref, a pane.DispatchArgs) (pane.DispatchResult, error) {
	t.Helper()
	a.Agent = "omp"
	if a.Text == "" {
		a.Text = shortRequest()
	}
	return run(t, f.env.Clock, func() (pane.DispatchResult, error) { return f.op.Dispatch(context.Background(), ref, a) })
}

func (f *fixture) countPastes() int {
	n := 0
	for _, o := range f.env.Tmux.Ops() {
		if o.Kind == "paste" {
			n++
		}
	}
	return n
}

// 画面が idle のまま止まった omp の受理を会話の記録で確かめたあとも、作業中と読み、次の dispatch を重ねて送らない（Issue #113・#258）。
func TestDispatchAcceptedByRecordKeepsPaneBusy(t *testing.T) {
	f, probe, ref := probeFixture(t)
	f.env.Tmux.OnOp(func(o panetest.Op) {
		if o.Kind == "keys" && o.Keys[0] == "Enter" {
			probe.SetTurn(101, f.env.Clock.Now(), true)
			probe.SetReaction(101, userMessage)
		}
	})
	res, err := f.dispatch(t, ref, pane.DispatchArgs{})
	if err != nil || !res.Accepted || res.State != agent.StateWorking {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if _, err := f.dispatch(t, ref, pane.DispatchArgs{}); code(err) != apperr.InvalidState || f.countPastes() != 1 {
		t.Fatalf("作業中のペインに重ねて送った: err=%v 貼り付け=%d", err, f.countPastes())
	}
}

// 待ちの終わりの capture が一時的に失敗しても、読み直して「送れていない」と決める。
func TestDispatchRereadsUnreadableEndOfWait(t *testing.T) {
	f := newFixture(t)
	ref, p := f.ompLargePaste(t, false)
	p.dropEnters = 1 << 30
	end := panetest.T0.Add(time.Second + f.env.Cfg.AcceptTimeout)
	f.env.Tmux.OnCapture(func() {
		var err error
		if now := f.env.Clock.Now(); !now.Before(end.Add(-500*time.Millisecond)) && now.Before(end.Add(time.Second)) {
			err = errors.New("capture")
		}
		f.env.Tmux.SetCaptureErr("%0", err)
	})
	res, err := f.dispatch(t, ref, pane.DispatchArgs{DiscardUndelivered: true})
	if err != nil || !res.NotDelivered || f.env.Tmux.CountKeys("C-c") != 1 {
		t.Fatalf("res=%+v err=%v C-c=%d", res, err, f.env.Tmux.CountKeys("C-c"))
	}
}

// 画面が読めず決められなかった指示は、読めてから貼り直さずに確かめ直す。記録にあれば受理、作業中なら invalid_state、
// idle で記録にも無ければ入力欄を片付けて「送れていない」。
func TestDispatchConfirmAfterUndecided(t *testing.T) {
	for _, tc := range []struct {
		name     string
		recover  func(*fixture, *panetest.ProbeAdapter)
		accepted bool
		code     apperr.Code
		ctrlC    int
	}{
		{"記録にある", func(_ *fixture, a *panetest.ProbeAdapter) { a.SetReaction(101, userMessage) }, true, "", 0},
		{"作業中", func(f *fixture, _ *panetest.ProbeAdapter) {
			f.env.Tmux.SetScreen("%0", panetest.ScreenWorking("omp", "1", "x"))
		}, false, apperr.InvalidState, 0},
		{"残っている", func(*fixture, *panetest.ProbeAdapter) {}, false, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, probe, ref := probeFixture(t)
			f.env.Tmux.OnOp(func(o panetest.Op) {
				if o.Kind == "keys" && o.Keys[0] == "Enter" {
					f.env.Tmux.SetCaptureErr("%0", errors.New("capture"))
				}
			})
			if res, err := f.dispatch(t, ref, pane.DispatchArgs{}); err != nil || !res.Undecided() {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if _, err := f.dispatch(t, ref, pane.DispatchArgs{Confirm: true}); code(err) != apperr.UnsupportedAgent {
				t.Fatalf("読めない間に決めた: %v", err)
			}
			f.env.Tmux.SetCaptureErr("%0", nil)
			tc.recover(f, probe)
			res, err := f.dispatch(t, ref, pane.DispatchArgs{Confirm: true})
			if code(err) != tc.code || res.Accepted != tc.accepted || (err == nil && res.NotDelivered == tc.accepted) {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if n := f.env.Tmux.CountKeys("C-c"); n != tc.ctrlC || f.countPastes() != 1 {
				t.Fatalf("C-c=%d 貼り付け=%d", n, f.countPastes())
			}
		})
	}
}

// 入力欄に残っているかもしれない指示は、次の指示を貼る前に片付ける（2 件が混ざって送られない）。片付けたら繰り返さない。
func TestNextPasteClearsLeftDraftFirst(t *testing.T) {
	f := newFixture(t)
	ref, p := f.ompLargePaste(t, false)
	p.dropEnters = 1 << 30
	if res, err := f.dispatch(t, ref, pane.DispatchArgs{}); err != nil || !res.NotDelivered {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	before := len(f.env.Tmux.Ops())
	p.dropEnters = 0
	if res, err := f.dispatch(t, ref, pane.DispatchArgs{}); err != nil || !res.Accepted {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got := opStrings(f)[before:]; got[0] != "keys %0 C-c" || f.env.Tmux.Ops()[before+1].Kind != "paste" {
		t.Fatalf("貼る前に片付けていない: %q", got[0])
	}
	p.show("idle.txt")
	if res, err := f.dispatch(t, ref, pane.DispatchArgs{}); err != nil || !res.Accepted || f.env.Tmux.CountKeys("C-c") != 1 {
		t.Fatalf("受理されたあとも C-c を送った: res=%+v err=%v", res, err)
	}
}

// 貼ったあとのキーの送信の失敗。届いていれば受理、一時的なら送り直し、最後まで駄目なら入力欄を片付けてからエラー。
func TestDispatchKeyFailureAfterPaste(t *testing.T) {
	boom := errors.New("send-keys: 時間切れ")
	for _, tc := range []struct {
		name            string
		fails           int
		drop            int
		recorded        bool
		code            apperr.Code
		ctrlC, maxEnter int
	}{
		{"失敗したが記録にある", 1 << 30, 1 << 30, true, "", 0, 1},
		{"一時的な失敗", 1, 1, false, "", 0, 2},
		{"失敗し続ける", 1 << 30, 1 << 30, false, apperr.TmuxError, 1, 99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, probe, ref := probeFixture(t)
			fails, drop := tc.fails, tc.drop
			f.env.Tmux.OnOp(func(o panetest.Op) {
				if o.Kind != "keys" || o.Keys[0] != "Enter" {
					return
				}
				if tc.recorded {
					probe.SetReaction(101, userMessage)
				}
				if drop--; drop < 0 {
					f.env.Tmux.SetScreen("%0", panetest.ScreenWorking("omp", "1", "x"))
				}
			})
			f.env.Tmux.FailKeys(func(keys []string) error {
				if keys[0] != "Enter" {
					return nil
				}
				if fails--; fails >= 0 {
					return boom
				}
				return nil
			})
			res, err := f.dispatch(t, ref, pane.DispatchArgs{})
			if code(err) != tc.code || res.Accepted != (tc.code == "") || !res.Sent {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if c, e := f.env.Tmux.CountKeys("C-c"), f.env.Tmux.CountKeys("Enter"); c != tc.ctrlC || e > tc.maxEnter {
				t.Fatalf("C-c=%d Enter=%d", c, e)
			}
		})
	}
}

// BeforePaste は貼る直前だけに呼ぶ。何も送らずに断ったときは呼ばない（前の作業の完了通知を失わない。Issue #261）。
func TestBeforePasteOnlyWhenPasting(t *testing.T) {
	f, _, ref := probeFixture(t)
	calls := 0
	hook := func() {
		if calls++; f.countPastes() != 0 {
			t.Error("貼ったあとに呼んだ")
		}
	}
	a := pane.DispatchArgs{BeforePaste: hook, Start: agent.StartOptions{Model: "m"}}
	if _, err := f.dispatch(t, ref, a); code(err) != apperr.StartOptionsNA || calls != 0 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	if _, err := f.dispatch(t, ref, pane.DispatchArgs{BeforePaste: hook}); err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
