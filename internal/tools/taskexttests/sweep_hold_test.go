package taskexttests_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// settle は id のペインを、作業を終えて st（idle・shell）に戻った状態にする。スナップショットの時刻は進め（受理より前のスナップショットは信じない）、
// pid・tmux サーバーの起動時刻も付ける。agentName が空でなければペインのエージェントも差し替える。
func (e *env) settle(id string, st agent.State, pid int, agentName string) {
	e.Clock.Advance(time.Minute)
	e.Reg.Mu.Lock()
	defer e.Reg.Mu.Unlock()
	next := *e.Reg.Snap
	next.At, next.ServerStart = e.Clock.Now(), "srv"
	next.Panes = append([]pane.PaneState(nil), e.Reg.Snap.Panes...)
	for i := range next.Panes {
		if next.Panes[i].ID == id {
			next.Panes[i].State, next.Panes[i].AgentPID = st, pid
			if agentName != "" {
				next.Panes[i].Agent = agentName
			}
		}
	}
	e.Reg.Snap = &next
}

// sweepOf は repo・skill・issues の依頼を出して、応答を返す。
func (e *env) sweepOf(t *testing.T, repo, skill string, issues ...int) map[string]any {
	t.Helper()
	args := `"repo":"` + repo + `","skill":"` + skill + `"`
	if len(issues) > 0 {
		args += `,"issues":[`
		for i, n := range issues {
			if i > 0 {
				args += ","
			}
			args += strconv.Itoa(n)
		}
		args += `]`
	}
	return e.Must(t, "dispatch_task", e.Task(args))
}

func heldBy(it map[string]any) any { return it["held_by"] }

// 同じ repo のスイープが作業中のあいだ、2 本目の issue-sweep・refine-sweep は waiting のまま held_by（1 本目の queue_id）が出る。
// 後ろの bug-fix-wt・別 repo のスイープは先に流れる。1 本目のペインが idle に戻ると 2 本目が流れ、held_by が消える。
func TestSweepsRunOnePerRepo(t *testing.T) {
	const repo = "ousiassllc/swarm-console"
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	first := e.sweepOf(t, repo, "issue-sweep", 1)
	if first["accepted"] != true || first["pane"] != "T1" {
		t.Fatalf("1 本目 = %v", first)
	}
	firstID := first["queue_id"].(string)
	second := e.sweepOf(t, repo, "issue-sweep", 2)["queue_id"].(string)
	refine := e.sweepOf(t, repo, "refine-sweep")["queue_id"].(string)
	fix := e.sweepOf(t, repo, "bug-fix-wt", 3)["queue_id"].(string)
	other := e.sweepOf(t, "ousiassllc/other", "issue-sweep", 1)["queue_id"].(string)

	for _, id := range []string{second, refine} {
		g := e.Get(t, id)
		if g["state"] != "waiting" || heldBy(g) != firstID {
			t.Errorf("%s の queue_get = %v", id, g)
		}
	}
	for _, it := range e.List(t) {
		switch it["queue_id"] {
		case second, refine:
			if heldBy(it) != firstID {
				t.Errorf("一覧の %v の held_by = %v, want %s", it["skill"], heldBy(it), firstID)
			}
		default:
			if _, ok := it["held_by"]; ok { // bug-fix-wt・別 repo のスイープは止められていない
				t.Errorf("止められていない待ちに held_by: %v", it)
			}
		}
	}
	// 空きが出ても、止められた 2 本は飛ばし、後ろの bug-fix-wt・別 repo のスイープが先に流れる。
	var got []string
	for _, p := range []string{"%2", "%3", "%4"} {
		e.Reg.SetState(p, agent.StateIdle)
		c, err := e.Queue.ClaimNext(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if c != nil {
			got = append(got, c.Entry.ID)
		}
	}
	if len(got) != 2 || got[0] != fix || got[1] != other {
		t.Fatalf("流れた順 = %v, want [%s %s]", got, fix, other)
	}
	// 1 本目のペインが idle に戻ると、2 本目（先に出した方）が流れる。refine-sweep は、こんどは 2 本目に止められる。
	e.settle("%1", agent.StateIdle, 4242, "")
	c, err := e.Queue.ClaimNext(t.Context())
	if err != nil || c == nil || c.Entry.ID != second {
		t.Fatalf("ClaimNext = %+v, %v; want %s", c, err, second)
	}
	if g := e.Get(t, second); g["state"] != "starting" || heldBy(g) != nil {
		t.Errorf("流れた 2 本目 = %v", g)
	}
	if g := e.Get(t, refine); heldBy(g) != second {
		t.Errorf("refine-sweep の held_by = %v, want %s", heldBy(g), second)
	}
}

// 同じ repo でも、大文字小文字の違いは同じ repo として止める。ペインが shell に戻る（作業を終えた）ときも空く。
func TestSweepHoldIsCaseInsensitiveAndReleasedByShell(t *testing.T) {
	e := newEnv(t, map[string]agent.State{"T1": agent.StateIdle})
	firstID := e.sweepOf(t, "ousiassllc/swarm-console", "issue-sweep", 1)["queue_id"].(string)
	second := e.sweepOf(t, "OusiassLLC/Swarm-Console", "issue-sweep", 2)["queue_id"].(string)
	if g := e.Get(t, second); heldBy(g) != firstID {
		t.Fatalf("大文字小文字違いの held_by = %v", heldBy(g))
	}
	e.Reg.SetState("%2", agent.StateIdle) // 空きがあっても流れない
	if c, err := e.Queue.ClaimNext(t.Context()); err != nil || c != nil {
		t.Fatalf("止められているのに流れた: %+v %v", c, err)
	}
	e.settle("%1", agent.StateShell, 0, "")
	c, err := e.Queue.ClaimNext(t.Context())
	if err != nil || c == nil || c.Entry.ID != second {
		t.Fatalf("ClaimNext = %+v, %v", c, err)
	}
}

// 先に作業中のスイープが無ければ、同じ repo でもそのまま流れる。waiting どうしでは held_by は付かない（先のスイープが動いていないので）。
func TestSweepHeldByAbsentWithoutRunningSweep(t *testing.T) {
	e := newEnv(t, taskenv.AllWorking)
	a := e.sweepOf(t, "ousiassllc/swarm-console", "issue-sweep", 1)["queue_id"].(string)
	b := e.sweepOf(t, "ousiassllc/swarm-console", "refine-sweep")["queue_id"].(string)
	for _, id := range []string{a, b} {
		if _, ok := e.Get(t, id)["held_by"]; ok {
			t.Errorf("%s: 作業中のスイープが無いのに held_by が出ています", id)
		}
	}
}
