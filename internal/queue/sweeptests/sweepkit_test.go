package sweeptests_test

import (
	"context"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

// このファイルは Issue #199〜#203 のテストが共有する道具（entry の上書き・ペインの時間を進める操作・受理）。

// sweepOn は skill のスイープ系の依頼を repo に置く（entry() は Issue 番号ごとに別 repo にするので、同じ repo にしたいときはこちらを使う）。
func sweepOn(repo, skill string, issues ...int) queue.Entry {
	e := entry(skill, issues...)
	e.Repo = repo
	return e
}

// step は時計を 1 秒進め、そのときのスナップショットとして fn で pos のペインを書き換えたものに差し替える（受理のあとのスナップショットを作る）。
func (r *rig) step(pos string, fn func(*pane.PaneState)) {
	r.Clk.Advance(time.Second)
	r.Reg.mu.Lock()
	defer r.Reg.mu.Unlock()
	next := *r.Reg.snap
	next.At = r.Clk.Now()
	next.Panes = append([]pane.PaneState(nil), r.Reg.snap.Panes...)
	for i := range next.Panes {
		if next.Panes[i].Pos == pos {
			fn(&next.Panes[i])
		}
	}
	r.Reg.snap = &next
}

// become は pos のペインを st にする（shell はエージェントなし、それ以外は omp）。
func (r *rig) become(pos string, st agent.State) {
	r.step(pos, func(p *pane.PaneState) {
		p.State = st
		p.Agent = "omp"
		if st == agent.StateShell {
			p.Agent, p.AgentPID = "", 0
		}
	})
}

// idleAs は pos のペインを、pid のエージェントが起動した idle にする。
func (r *rig) idleAs(pos string, pid int) {
	r.step(pos, func(p *pane.PaneState) { p.State, p.Agent, p.AgentPID = agent.StateIdle, "omp", pid })
}

// vanish は pos のペインを消す（新しい時刻のスナップショットで）。
func (r *rig) vanish(pos string) {
	r.Clk.Advance(time.Second)
	r.Reg.mu.Lock()
	defer r.Reg.mu.Unlock()
	next := *r.Reg.snap
	next.At = r.Clk.Now()
	next.Panes = nil
	for _, p := range r.Reg.snap.Panes {
		if p.Pos != pos {
			next.Panes = append(next.Panes, p)
		}
	}
	r.Reg.snap = &next
}

// serverStart は tmux サーバーの起動時刻を変える（時刻とペインは変えない）。
func (r *rig) serverStart(s string) {
	r.Reg.mu.Lock()
	defer r.Reg.mu.Unlock()
	next := *r.Reg.snap
	next.ServerStart = s
	r.Reg.snap = &next
}

// accept は e を受け付けて空きペインへ流し、sendOK で受理させる（ペインはまだ受理前のスナップショットのまま）。
func (r *rig) accept(t *testing.T, e queue.Entry) queue.Submission {
	t.Helper()
	sub := mustSubmit(t, r, e, true)
	if sub.Claim == nil {
		t.Fatalf("空きペインへ流れませんでした: %+v", sub.Entry)
	}
	if acc, err := r.Run(context.Background(), *sub.Claim, sendOK, nil); err != nil || !acc {
		t.Fatalf("Run: accepted=%v err=%v", acc, err)
	}
	return sub
}

// working は e を受け付けて受理させ、受理したペイン（位置を返す）を作業中にする。
func (r *rig) working(t *testing.T, e queue.Entry) (queue.Submission, string) {
	t.Helper()
	sub := r.accept(t, e)
	pos := sub.Claim.Ref.Pos
	r.become(pos, agent.StateWorking)
	return sub, pos
}

// claimNext は ClaimNext の依頼の queue_id（無ければ ""）。
func (r *rig) claimNext(t *testing.T) string {
	t.Helper()
	c, err := r.ClaimNext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		return ""
	}
	return c.Entry.ID
}

// listed は queue_id の一覧の 1 件。
func (r *rig) listed(t *testing.T, id string) queue.Listed {
	t.Helper()
	for _, l := range r.List(all) {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("一覧に %s がありません: %+v", id, r.List(all))
	return queue.Listed{}
}

// order は一覧の queue_id を並び順に返す。
func (r *rig) order() []string {
	var ids []string
	for _, l := range r.List(all) {
		ids = append(ids, l.ID)
	}
	return ids
}
