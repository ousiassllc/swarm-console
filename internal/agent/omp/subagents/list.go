// Package subagents は omp のセッションの記録のフォルダから、サブエージェントの一覧を作る（Issue #220）。
package subagents

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

const (
	// keep は、終わった（動いていない）サブエージェントを一覧に残す時間（最後のやり取りから）。これを過ぎると一覧から外れる。
	keep = 10 * time.Minute
	// agentName は返す Subagent.Agent（omp のアダプタ名。omp パッケージは import できない）。
	agentName = "omp"
	// maxDepth はサブエージェントの入れ子（子・孫…）をたどる深さの上限。
	maxDepth = 4
	// changesTailBytes は changes.jsonl（書き換えの記録）の末尾からこれだけを読んで、サブエージェントごとの最後に書き換えたファイルを引く。
	changesTailBytes = 256 << 10
)

// Reader は読み終えた記録の結果を、(サイズ, 更新時刻) が変わるまで使い回す（panes_status のたびに数 MB の記録を読み直さない）。
type Reader struct {
	mu sync.Mutex
	m  map[string]cachedSub
	// changes は changes.jsonl の結果（m とは別。changes.jsonl も .jsonl なので、記録の候補として m にも入るため）。
	changes map[string]cachedChanges
}

// cachedChanges は changes.jsonl の末尾から引いた、agent ごとの最後の path（recentFiles）を、(サイズ, 更新時刻) つきで持つ。
type cachedChanges struct {
	size   int64
	mod    time.Time
	recent map[string]string
}

type cachedSub struct {
	size int64
	mod  time.Time
	sum  subSummary
	ok   bool // サブエージェントの記録か
}

// List は親のセッションの記録 main（<フォルダ>/<日時>_<id>.jsonl）と同じ名前のフォルダにある、サブエージェントの記録（<フォルダ>/<ID>.jsonl。
// 入れ子は <フォルダ>/<親の ID>/<親の ID>.<ID>.jsonl）を読む。started は omp のプロセスの起動時刻（不明なら 0）、now は今。
// 動いているものと、終わってから keep 以内のものを開始の古い順に返す。無ければ nil。
func (r *Reader) List(main string, started, now time.Time) []agent.Subagent {
	dir := strings.TrimSuffix(main, ".jsonl")
	mainStem := filepath.Base(dir)
	files := subagentFiles(dir, maxDepth)
	if len(files) == 0 {
		return nil
	}
	recent := r.readRecent(filepath.Join(dir, "changes.jsonl"))
	seen := make(map[string]bool, len(files))
	var out []agent.Subagent
	for _, path := range files {
		seen[path] = true
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		mod := info.ModTime()
		// 終わってから長い・このプロセスが起きる前から止まっている記録は、読まなくても一覧に出ない。
		if mod.Before(now.Add(-keep)) && mod.Before(started) {
			continue
		}
		sum, ok := r.readSub(path, info)
		if !ok {
			continue
		}
		s := buildSubagent(path, sum, mod, mainStem, started, now)
		if s.State != agent.SubagentRunning && now.Sub(s.UpdatedAt) > keep {
			continue
		}
		s.RecentFile = firstNonEmpty(recent[s.ID], recent[s.Name])
		out = append(out, s)
	}
	r.forgetSubs(dir, seen)
	slices.SortFunc(out, func(x, y agent.Subagent) int {
		if c := x.StartedAt.Compare(y.StartedAt); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// buildSubagent は記録の読み取り結果から 1 件を組み立てる。mod は記録の更新時刻、started はこのプロセスの起動時刻（不明なら 0）。
func buildSubagent(path string, sum subSummary, mod time.Time, mainStem string, started, now time.Time) agent.Subagent {
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	name := id
	if i := strings.LastIndexByte(id, '.'); i >= 0 {
		name = id[i+1:]
	}
	parent := sum.parentStem
	if parent == mainStem {
		parent = ""
	}
	updated := sum.last
	if updated.IsZero() {
		updated = mod
	}
	start := sum.start
	if start.IsZero() {
		start = updated
	}
	// 動いている証拠は、記録がこのプロセスの起動後に書かれていること。起動時刻が分からなければ、keep 以内に書かれていること。
	alive := !sum.exited
	if started.IsZero() {
		alive = alive && now.Sub(mod) <= keep
	} else {
		alive = alive && !mod.Before(started)
	}
	state := subagentState(sum, alive)
	end := updated
	if state == agent.SubagentRunning {
		end = now
	}
	return agent.Subagent{
		ID: id, Agent: agentName, Name: name, Parent: parent, State: state, Stage: sum.stage, Pct: sum.pct,
		StartedAt: start, UpdatedAt: updated, Elapsed: max(0, end.Sub(start)),
		CtxTokens: sum.ctx, CostUSD: sum.cost, Log: path,
	}
}

// subagentState は最後のやり取りから状態を決める。番の途中（指示・ツールの呼び出し・ツールの結果が最後。まだやり取りが無いのも含む）は、alive なら running、でなければ stopped。
// 番が終わっていれば、最後の応答の stopReason（stop=done・aborted・error。それ以外は stopped）。
func subagentState(sum subSummary, alive bool) agent.SubagentState {
	if sum.role != "assistant" || sum.stop == "toolUse" {
		if alive {
			return agent.SubagentRunning
		}
		return agent.SubagentStopped
	}
	switch sum.stop {
	case "stop":
		return agent.SubagentDone
	case "aborted":
		return agent.SubagentAborted
	case "error":
		return agent.SubagentError
	}
	return agent.SubagentStopped
}

// subagentFiles は dir の下のサブエージェントの記録の候補（補助の `__` 始まりを除く .jsonl）。
// 入れ子のサブエージェントは、親の記録 <名前>.jsonl と同じ階層の <名前>/ フォルダにある（local・blobs などは親の記録が無いので入らない）。
func subagentFiles(dir string, depth int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	has := make(map[string]bool, len(entries))
	for _, e := range entries {
		has[e.Name()] = true
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		switch {
		case e.Type().IsRegular() && strings.HasSuffix(name, ".jsonl") && !strings.HasPrefix(name, "__"):
			out = append(out, filepath.Join(dir, name))
		case e.IsDir() && depth > 1 && has[name+".jsonl"]:
			out = append(out, subagentFiles(filepath.Join(dir, name), depth-1)...)
		}
	}
	return out
}

// readSub は path を読む。(サイズ, 更新時刻) が前と同じなら前の結果を返す。サブエージェントの記録でなければ ok=false。
func (r *Reader) readSub(path string, info os.FileInfo) (subSummary, bool) {
	r.mu.Lock()
	c, hit := r.m[path]
	r.mu.Unlock()
	if hit && c.size == info.Size() && c.mod.Equal(info.ModTime()) {
		return c.sum, c.ok
	}
	sum, ok := parseSub(path)
	r.mu.Lock()
	if r.m == nil {
		r.m = map[string]cachedSub{}
	}
	r.m[path] = cachedSub{size: info.Size(), mod: info.ModTime(), sum: sum, ok: ok}
	r.mu.Unlock()
	return sum, ok
}

// readRecent は changes.jsonl の recentFiles を、(サイズ, 更新時刻) が変わるまで使い回す。
// ペインの状態の判定（Issue #222）で 5 秒ごとに List が呼ばれても、末尾の 256KB を毎回読み直さない。
func (r *Reader) readRecent(path string) map[string]string {
	info, err := os.Stat(path)
	if err != nil {
		r.mu.Lock()
		delete(r.changes, path)
		r.mu.Unlock()
		return nil
	}
	r.mu.Lock()
	c, hit := r.changes[path]
	r.mu.Unlock()
	if hit && c.size == info.Size() && c.mod.Equal(info.ModTime()) {
		return c.recent
	}
	m := recentFiles(path)
	r.mu.Lock()
	if r.changes == nil {
		r.changes = map[string]cachedChanges{}
	}
	r.changes[path] = cachedChanges{size: info.Size(), mod: info.ModTime(), recent: m}
	r.mu.Unlock()
	return m
}

// forgetSubs は dir の下の記録のうち、今回の一覧に無かったものの結果を捨てる。
func (r *Reader) forgetSubs(dir string, seen map[string]bool) {
	prefix := dir + string(filepath.Separator)
	r.mu.Lock()
	defer r.mu.Unlock()
	for p := range r.m {
		if strings.HasPrefix(p, prefix) && !seen[p] {
			delete(r.m, p)
		}
	}
}
