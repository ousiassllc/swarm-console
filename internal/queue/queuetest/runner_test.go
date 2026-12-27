package queuetest

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/queue/autorun"
	"github.com/ousiassllc/swarm-console/internal/testutil"
)

// sender は SendFunc の代わり。送った依頼とペインを記録し、結果は results の順に返す（尽きたら受理）。
// 受理したペインは working にする（本物の omp が受け取って動き出す動き）。
type sender struct {
	rig *rig

	mu      sync.Mutex
	results []bool
	calls   []sentCall
	got     chan sentCall
}

type sentCall struct {
	ID        string
	Issue     int
	Pos       string
	PaneState agent.State
}

func newSender(r *rig, results ...bool) *sender {
	return &sender{rig: r, results: results, got: make(chan sentCall, 64)}
}

func (s *sender) send(_ context.Context, c queue.Claim) (bool, error) {
	s.mu.Lock()
	ok := true
	if len(s.results) > 0 {
		ok, s.results = s.results[0], s.results[1:]
	}
	call := sentCall{ID: c.Entry.ID, Issue: c.Entry.Issues[0], Pos: c.Ref.Pos, PaneState: c.PaneState}
	s.calls = append(s.calls, call)
	s.mu.Unlock()
	if ok {
		s.rig.Reg.set(s.rig.Clk.Now(), map[string]agent.State{c.Ref.Pos: agent.StateWorking})
	}
	s.got <- call
	return ok, nil
}

func (s *sender) snapshot() []sentCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// closer は CloseFunc の代わり。閉じたペインを記録し、閉じたあとは shell にする。
type closer struct {
	rig *rig

	mu     sync.Mutex
	closed []string
	err    error
	hook   func(ref pane.Ref)
}

func (c *closer) close(_ context.Context, ref pane.Ref) (pane.CloseResult, error) {
	c.mu.Lock()
	c.closed = append(c.closed, ref.Pos)
	err, hook := c.err, c.hook
	c.mu.Unlock()
	if hook != nil {
		hook(ref)
	}
	if err == nil {
		c.rig.Reg.set(c.rig.Clk.Now(), map[string]agent.State{ref.Pos: agent.StateShell})
	}
	return pane.CloseResult{OK: err == nil}, err
}

func (c *closer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.closed)
}

// startRunner は rig の Scheduler にランナーをつけて動かす。終了は t.Cleanup でも行う。
func startRunner(t *testing.T, r *rig, s *sender, c *closer) (run *autorun.Runner, stop func()) {
	t.Helper()
	var closeFn queue.CloseFunc
	if c != nil {
		closeFn = c.close
	}
	run = autorun.New(r.Scheduler, r.Reg, s.send, closeFn, nil)
	ctx, cancel := context.WithCancel(context.Background())
	wait := run.Start(ctx)
	var once sync.Once
	stop = func() { once.Do(func() { cancel(); wait() }) }
	t.Cleanup(stop)
	return run, stop
}

// free は pos のペインを states にして、新しいスナップショットとして観測させる（ペインが空いた・変わった）。
func (r *rig) free(run *autorun.Runner, states map[string]agent.State) {
	r.Clk.Advance(time.Second)
	r.Reg.set(r.Clk.Now(), states)
	run.Observe(r.Reg.get())
}

func waitingIssues(r *rig) []int {
	var out []int
	for _, l := range r.List(all) {
		if l.State == queue.StateWaiting {
			out = append(out, l.Issues[0])
		}
	}
	return out
}

func recvCalls(t *testing.T, s *sender, n int) []sentCall {
	t.Helper()
	var out []sentCall
	for range n {
		out = append(out, testutil.Recv(t, s.got, "依頼の送信"))
	}
	return out
}

// ペインが空いたら待ちが自動で流れる。1 ペインに流れるのは 1 件だけで、残りは待ち続ける（空きが増えたら次が流れる）。
func TestRunnerFlowsWaitingWhenPanesFree(t *testing.T) {
	r := newRig(t, nil) // 全部 working
	for i := 1; i <= 3; i++ {
		if sub := mustSubmit(t, r, entry("issue-sweep", i), true); sub.Claim != nil {
			t.Fatalf("空き無しなのに流れました: %d", i)
		}
	}
	s := newSender(r)
	run, _ := startRunner(t, r, s, &closer{rig: r})

	r.free(run, map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateShell}) // 2 つ同時に空く
	calls := recvCalls(t, s, 2)
	byIssue := map[int]string{}
	for _, c := range calls {
		byIssue[c.Issue] = c.Pos
	}
	if byIssue[1] == "" || byIssue[2] == "" || byIssue[1] == byIssue[2] || byIssue[3] != "" {
		t.Fatalf("先頭から 1 ペインに 1 件ずつ流れるはず: %v", byIssue)
	}
	if byIssue[1] != "T1" || byIssue[2] != "T2" { // 位置順（T1 が先頭の依頼）
		t.Errorf("流れた先 = %v", byIssue)
	}
	testutil.Eventually(t, "受理されて一覧から外れる", func() bool { return len(r.List(all)) == 1 })
	if got := waitingIssues(r); !slices.Equal(got, []int{3}) {
		t.Errorf("待ち = %v（3 件目だけ待っているはず）", got)
	}
	// 3 件目は、次に空いたペインへ（T1・T2 は作業中のまま）。
	r.free(run, map[string]agent.State{"B1": agent.StateIdle})
	if c := recvCalls(t, s, 1)[0]; c.Issue != 3 || c.Pos != "B1" {
		t.Errorf("3 件目 = %+v", c)
	}
	if got := s.snapshot(); len(got) != 3 {
		t.Errorf("送信 %d 回", len(got))
	}
	if started, _ := r.Sink.counts(); started != 3 {
		t.Errorf("queue.started = %d", started)
	}
}

// 先頭の待ちが先に流れる（空きが 1 つなら 1 件目。2 件目は追い越さない）。
func TestRunnerHeadOfQueueFirst(t *testing.T) {
	r := newRig(t, nil)
	mustSubmit(t, r, entry("issue-sweep", 1), true)
	mustSubmit(t, r, entry("issue-sweep", 2), true)
	s := newSender(r)
	run, _ := startRunner(t, r, s, nil)
	r.free(run, map[string]agent.State{"T3": agent.StateIdle})
	if c := recvCalls(t, s, 1)[0]; c.Issue != 1 || c.Pos != "T3" {
		t.Fatalf("先頭の待ちが先のはず: %+v", c)
	}
	testutil.Eventually(t, "1 件目が受理されて、2 件目だけ待つ", func() bool { return len(r.List(all)) == 1 })
	if got := waitingIssues(r); !slices.Equal(got, []int{2}) {
		t.Errorf("待ち = %v", got)
	}
}

// 再起動のあと、永続化された待ちを、起動時の 1 回で流す（スナップショットの観測を待たない）。
func TestRunnerFlowsPersistedWaitingAtStart(t *testing.T) {
	r := newRig(t, nil)
	mustSubmit(t, r, entry("issue-sweep", 1), true)
	r.reopen(t) // 再起動
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T2": agent.StateIdle})
	s := newSender(r)
	startRunner(t, r, s, nil)
	if c := recvCalls(t, s, 1)[0]; c.Issue != 1 || c.Pos != "T2" {
		t.Fatalf("起動時に流れるはず: %+v", c)
	}
}

// Wake（待ちが入った・予約が解けたなど）でも流れる。順番待ちに入ったあとで、予約が解けたペインへ。
func TestRunnerFlowsOnQueueChange(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	s := newSender(r)
	startRunner(t, r, s, nil)
	first := mustSubmit(t, r, entry("issue-sweep", 1), true) // T1 を予約（送るのはこのテスト。ランナーは流さない）
	if first.Claim == nil {
		t.Fatal("T1 が空いているので流れるはず")
	}
	mustSubmit(t, r, entry("issue-sweep", 2), true) // 空きが無い → 待ち
	// 1 件目を送れず failed → 予約が解けて Wake → ランナーが 2 件目を T1 へ流す。
	r.Fail(*first.Claim, "tmux_error")
	if c := recvCalls(t, s, 1)[0]; c.Issue != 2 || c.Pos != "T1" {
		t.Fatalf("予約が解けたら次の待ちが流れるはず: %+v", c)
	}
}

// 止めたあとに goroutine が残らない: wait が戻り、そのあとの観測では何も流さない。
func TestRunnerStopsWithoutLeak(t *testing.T) {
	r := newRig(t, nil)
	mustSubmit(t, r, entry("issue-sweep", 1), true)
	s := newSender(r)
	run, stop := startRunner(t, r, s, nil)
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	testutil.Recv(t, done, "ランナーの終了")
	r.free(run, map[string]agent.State{"T1": agent.StateIdle})
	if got := s.snapshot(); len(got) != 0 {
		t.Errorf("停止後に送信しました: %+v", got)
	}
	if l := waitingIssues(r); !slices.Equal(l, []int{1}) {
		t.Errorf("待ち = %v", l)
	}
}

// ランナーが何本あっても（同時の ClaimNext でも）、1 つのペインに予約される依頼は 1 件だけ。順番は先頭から。
func TestConcurrentClaimNextNeverSharesAPane(t *testing.T) {
	r := newRig(t, nil)
	for i := 1; i <= 10; i++ {
		mustSubmit(t, r, entry("issue-sweep", i), true)
	}
	r.Reg.set(r.Clk.Now(), map[string]agent.State{"T1": agent.StateIdle, "T2": agent.StateShell, "B3": agent.StateIdle})
	var mu sync.Mutex
	claimed := map[string]int{}
	var issues []int
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 16 {
		wg.Go(func() {
			<-start
			c, err := r.ClaimNext(context.Background())
			if err != nil {
				t.Errorf("ClaimNext: %v", err)
				return
			}
			if c == nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			claimed[c.Ref.Pos]++
			issues = append(issues, c.Entry.Issues[0])
		})
	}
	close(start)
	wg.Wait()
	slices.Sort(issues)
	if len(claimed) != 3 || !slices.Equal(issues, []int{1, 2, 3}) {
		t.Fatalf("予約 = %v, 依頼 = %v", claimed, issues)
	}
	for pos, n := range claimed {
		if n != 1 {
			t.Errorf("%s に %d 件", pos, n)
		}
	}
}
