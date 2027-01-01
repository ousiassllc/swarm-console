package taskenv

import (
	"context"
	"sync"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest"
)

// Reg は状態を書き換えられる pane.Registry（Ops の送信が受理されたら、その pane を working にする本物らしい動き）。
type Reg struct {
	Mu   sync.Mutex
	Snap *pane.Snapshot
}

var _ pane.Registry = (*Reg)(nil)

// Current は pane.Registry の実装。
func (r *Reg) Current(context.Context) (*pane.Snapshot, error) { return r.Get(), nil }

// Refresh は pane.Registry の実装。
func (r *Reg) Refresh(context.Context) (*pane.Snapshot, error) { return r.Get(), nil }

// Tail は pane.Registry の実装。
func (r *Reg) Tail(context.Context, pane.Ref, int, bool) (pane.Tail, error) {
	return pane.Tail{}, nil
}

// Card は pane.Registry の実装。
func (r *Reg) Card(context.Context, pane.Ref) (*agent.Card, error) { return nil, nil }

// Get はいまのスナップショット。
func (r *Reg) Get() *pane.Snapshot {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	return r.Snap
}

// Edit は全ペインに f を当てた新しいスナップショットに差し替える。
func (r *Reg) Edit(f func(next *pane.Snapshot)) {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	next := *r.Snap
	next.Panes = append([]pane.PaneState(nil), r.Snap.Panes...)
	f(&next)
	r.Snap = &next
}

// SetState は id のペインの状態を変えた新しいスナップショットに差し替える。
func (r *Reg) SetState(id string, st agent.State) {
	r.Edit(func(s *pane.Snapshot) {
		for i := range s.Panes {
			if s.Panes[i].ID == id {
				s.Panes[i].State = st
			}
		}
	})
}

// setCwd は全ペインの作業フォルダを cwd にした新しいスナップショットに差し替える。
func (r *Reg) setCwd(cwd string) {
	r.Edit(func(s *pane.Snapshot) {
		for i := range s.Panes {
			s.Panes[i].Cwd = cwd
		}
	})
}

// SetPaneCwd は id のペインの作業フォルダだけを変えた新しいスナップショットに差し替える。
func (r *Reg) SetPaneCwd(id, cwd string) {
	r.Edit(func(s *pane.Snapshot) {
		for i := range s.Panes {
			if s.Panes[i].ID == id {
				s.Panes[i].Cwd = cwd
			}
		}
	})
}

// Rec は pane.Ops のうち Dispatch だけを記録する（ペインごとの回数と引数）。同時に呼ばれても安全。
type Rec struct {
	toolstest.Ops
	reg *Reg

	Mu      sync.Mutex
	ByID    map[string]int
	Args    []pane.DispatchArgs
	Res     pane.DispatchResult
	Seq     []pane.DispatchResult // 先頭から 1 回ずつ使う（尽きたら res）
	Err     error
	Entered chan string   // nil でなければ、Dispatch に入ったペイン ID を送る
	Gate    chan struct{} // nil でなければ、閉じられるまで Dispatch を終えない
	OnClose func()        // 閉じる直前に呼ぶ
}

// Dispatch は呼び出しを記録し、受理したペインを working にする。
func (r *Rec) Dispatch(_ context.Context, ref pane.Ref, a pane.DispatchArgs) (pane.DispatchResult, error) {
	r.Mu.Lock()
	if r.ByID == nil {
		r.ByID = map[string]int{}
	}
	r.ByID[ref.ID]++
	r.Args = append(r.Args, a)
	res, err, entered, gate := r.Res, r.Err, r.Entered, r.Gate
	if len(r.Seq) > 0 {
		res, r.Seq = r.Seq[0], r.Seq[1:]
	}
	r.Mu.Unlock()
	if entered != nil {
		entered <- ref.ID
	}
	if gate != nil {
		<-gate
	}
	if err == nil && res.Accepted {
		r.reg.SetState(ref.ID, agent.StateWorking)
	}
	return res, err
}

// Close は OnClose を呼んでから閉じる。
func (r *Rec) Close(ctx context.Context, ref pane.Ref) (pane.CloseResult, error) {
	if r.OnClose != nil {
		r.OnClose()
	}
	return r.Ops.Close(ctx, ref)
}

// Count は id のペインへの Dispatch の回数。
func (r *Rec) Count(id string) int {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	return r.ByID[id]
}

// Total は Dispatch の回数。
func (r *Rec) Total() int {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	return len(r.Args)
}

// Last は最後の Dispatch の引数。
func (r *Rec) Last() pane.DispatchArgs {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	return r.Args[len(r.Args)-1]
}
