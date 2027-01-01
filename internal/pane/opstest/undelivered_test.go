package opstest

import (
	"context"
	"errors"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// 待ちの終わりに idle なら送れていない根拠がある（Issue #258）。画面が読めなければ不明のままで、キーも送らない。
// 入力欄の指示を捨てるのは、送れていない根拠があり、DiscardUndelivered のときだけ。
func TestDispatchDistinguishesUndeliveredFromUnknown(t *testing.T) {
	for _, tc := range []struct {
		name                string
		discard, unreadable bool
		notDelivered        bool
		wantCtrlC           int
	}{
		{"idle のまま", false, false, true, 0},
		{"idle のまま・捨てる", true, false, true, 1},
		{"画面が読めない", true, true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ref, p := f.ompLargePaste(t, false)
			p.dropEnters = 1 << 30
			if tc.unreadable {
				f.env.Tmux.OnOp(func(o panetest.Op) {
					p.onOp(o)
					if o.Kind == "keys" && o.Keys[0] == "Enter" {
						f.env.Tmux.SetCaptureErr("%0", errors.New("capture"))
					}
				})
			}
			res, err := run(t, f.env.Clock, func() (pane.DispatchResult, error) {
				return f.op.Dispatch(context.Background(), ref, pane.DispatchArgs{Agent: "omp", Text: shortRequest(), DiscardUndelivered: tc.discard})
			})
			if err != nil {
				t.Fatal(err)
			}
			if !res.Unknown || res.NotDelivered != tc.notDelivered {
				t.Fatalf("res = %+v", res)
			}
			if n := f.env.Tmux.CountKeys("C-c"); n != tc.wantCtrlC {
				t.Fatalf("C-c = %d 回, want %d", n, tc.wantCtrlC)
			}
		})
	}
}
