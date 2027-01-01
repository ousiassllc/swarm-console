package tasktests_test

import (
	"strconv"
	"sync"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/tools/toolstest/taskenv"
)

// 同時の dispatch_task でも、空きペイン 1 つに流れる依頼は 1 件だけ（同じペインに 2 件流れない）。残りは順番待ち。
func TestConcurrentDispatchTaskNeverSharesAPane(t *testing.T) {
	free := map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateShell, "B2": agent.StateIdle}
	e := taskenv.NewEnv(t, free)
	const n = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	panes, waiting := map[string]int{}, 0
	start := make(chan struct{})
	for i := 1; i <= n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			m := e.Must(t, "dispatch_task", e.Task(`"skill":"bug-fix-wt","issues":[`+itoa(i)+`]`))
			mu.Lock()
			defer mu.Unlock()
			if p, ok := m["pane"].(string); ok {
				panes[p]++
			} else {
				waiting++
			}
		}()
	}
	close(start)
	wg.Wait()
	if len(panes) != 3 || waiting != n-3 {
		t.Fatalf("流れたペイン = %v, 待ち = %d", panes, waiting)
	}
	for id, c := range e.Rec.ByID {
		if c != 1 {
			t.Errorf("%s に %d 件送りました", id, c)
		}
	}
	if len(e.List(t)) != waiting {
		t.Errorf("一覧 = %d 件, 待ち = %d", len(e.List(t)), waiting)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// dispatch と dispatch_task が同じ空きペインを同時に取りに来ても、そのペインへ送るのは 1 回だけ。
func TestConcurrentDispatchAndDispatchTaskExclusive(t *testing.T) {
	for range 40 {
		e := taskenv.NewEnv(t, map[string]agent.State{"T1": agent.StateIdle})
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			if _, err := e.Call(t, "dispatch", `{"pane":"T1","agent":"omp","profile":"sweep","task":"x"}`); err != nil && apperr.As(err).Code != apperr.InvalidState {
				t.Errorf("dispatch: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			e.Must(t, "dispatch_task", e.Task(taskenv.SweepArgs))
		}()
		close(start)
		wg.Wait()
		if got := e.Rec.Count("%1"); got != 1 {
			t.Fatalf("T1 への送信 = %d 回", got)
		}
	}
}
