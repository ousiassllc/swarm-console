package render

import (
	"bytes"
	"encoding/json"
	"math"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// JSON のキー順は構造体の宣言順で固定（API 仕様 §4）。

type jsonHost struct {
	Load1     float64 `json:"load1"`
	MemFreeGB float64 `json:"mem_free_gb"`
}

type jsonLayout struct {
	Rows int   `json:"rows"`
	Cols []int `json:"cols"`
}

type jsonPane struct {
	Pos        string  `json:"pos"`
	ID         string  `json:"id"`
	Agent      *string `json:"agent"`
	State      string  `json:"state"`
	Title      string  `json:"title"`
	Cwd        string  `json:"cwd"`
	Elapsed    *string `json:"elapsed"`
	Activity   *string `json:"activity"`
	ChangedAgo *string `json:"changed_ago"`
	// Model・Thinking は起動時に指定した値（メモの同じ値。無ければキーごと出さない）。
	Model    string `json:"model,omitempty"`
	Thinking string `json:"thinking,omitempty"`
	// PluginDir は plugin_dir つきで起動したペインだけ（plugin なし・不明はキーごと出さない。Issue #210）。
	PluginDir string `json:"plugin_dir,omitempty"`
	// Reserved は専用のペイン（pane_reserve）だけ true（専用でないペインはキーごと出さない。Issue #234）。
	Reserved bool           `json:"reserved,omitempty"`
	Note     *notes.Summary `json:"note"`
	// Subagents はサブエージェントが 1 件でもあるペインだけ（無いペインはキーごと出さない。Issue #220）。
	Subagents []jsonSubagent `json:"subagents,omitempty"`
	// Truncated は activity を上限で切ったときだけ true（API 仕様 §4。切っていなければキーごと出さない）。
	Truncated bool `json:"truncated,omitempty"`
}

// jsonSubagent は panes_status の subagents の 1 件（Issue #220）。agent はどのエージェントのサブエージェントか（omp・claude。ペインの agent と同じ）。親は parent（ペインのエージェント本体の直下は null）、一覧は平ら。
type jsonSubagent struct {
	ID         string  `json:"id"`
	Agent      string  `json:"agent"`
	Name       string  `json:"name"`
	Parent     *string `json:"parent"`
	State      string  `json:"state"`
	Stage      *string `json:"stage"`
	Pct        *int    `json:"pct"`
	StartedAt  string  `json:"started_at"`
	UpdatedAt  string  `json:"updated_at"`
	ElapsedSec int     `json:"elapsed_sec"`
	CtxTokens  int     `json:"ctx_tokens"`
	CostUSD    float64 `json:"cost_usd"`
	Log        string  `json:"log"`
	RecentFile *string `json:"recent_file"`
}

func newJSONSubagents(subs []agent.Subagent) []jsonSubagent {
	if len(subs) == 0 {
		return nil
	}
	out := make([]jsonSubagent, len(subs))
	for i, s := range subs {
		out[i] = jsonSubagent{
			ID: s.ID, Agent: s.Agent, Name: s.Name, Parent: nilIfEmpty(s.Parent), State: string(s.State), Stage: nilIfEmpty(s.Stage), Pct: s.Pct,
			StartedAt: s.StartedAt.UTC().Format(rfc3339), UpdatedAt: s.UpdatedAt.UTC().Format(rfc3339),
			ElapsedSec: int(s.Elapsed / time.Second), CtxTokens: s.CtxTokens, CostUSD: round6(s.CostUSD),
			Log: s.Log, RecentFile: nilIfEmpty(s.RecentFile),
		}
	}
	return out
}

// round6 は費用を 6 桁（百万分の 1 ドル）に丸める（足し算の誤差の尾を出さない）。
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

type jsonWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type jsonAttention struct {
	Kind   string `json:"kind"`
	Pane   string `json:"pane"`
	Detail string `json:"detail"`
}

type jsonStatus struct {
	At       string        `json:"at"`
	Host     jsonHost      `json:"host"`
	Layout   jsonLayout    `json:"layout"`
	Panes    []jsonPane    `json:"panes"`
	Warnings []jsonWarning `json:"warnings"`
}

// jsonReportHost は report の host（panes_status の host に mem・cpu・swap・disk を足したもの）。
type jsonReportHost struct {
	Load1     float64    `json:"load1"`
	MemFreeGB float64    `json:"mem_free_gb"`
	Mem       MemJSON    `json:"mem"`
	CPU       CPUJSON    `json:"cpu"`
	Swap      SwapJSON   `json:"swap"`
	Disk      []DiskJSON `json:"disk"`
}

type jsonReport struct {
	At        string          `json:"at"`
	Host      jsonReportHost  `json:"host"`
	Layout    jsonLayout      `json:"layout"`
	Panes     []jsonPane      `json:"panes"`
	Attention []jsonAttention `json:"attention"`
	Usage     UsageJSON       `json:"usage"`
	Omp       OmpJSON         `json:"omp"`
	Update    UpdateJSON      `json:"update"`
	Auth      AuthJSON        `json:"auth"`
	Warnings  []jsonWarning   `json:"warnings"`
}

// nilIfEmpty は空文字を null にする。
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func newJSONPane(p *pane.PaneState) jsonPane {
	jp := jsonPane{
		Pos: p.Pos, ID: p.ID, Agent: nilIfEmpty(p.Agent), State: string(p.State), Title: p.Title, Cwd: p.Cwd,
		Elapsed: nilIfEmpty(p.Elapsed), Activity: nilIfEmpty(p.Activity), ChangedAgo: nilIfEmpty(p.ChangedAgo),
		Truncated: p.ActivityTrunc, PluginDir: p.PluginDir, Reserved: p.Reserved, Subagents: newJSONSubagents(p.Subagents),
	}
	if p.Note != nil && !p.Note.IsZero() {
		n := *p.Note
		jp.Note = &n
		jp.Model, jp.Thinking = n.Model, n.Thinking
	}
	return jp
}

func jsonParts(snap *pane.Snapshot) (jsonHost, jsonLayout, []jsonWarning) {
	cols := append([]int{}, snap.Layout.Cols...)
	warns := make([]jsonWarning, 0, len(snap.Warnings))
	for _, w := range snap.Warnings {
		warns = append(warns, jsonWarning{Code: w.Code, Message: w.Message})
	}
	return jsonHost{Load1: round1(snap.Host.Load[0]), MemFreeGB: round1(snap.Host.MemFreeGB)},
		jsonLayout{Rows: snap.Layout.Rows, Cols: cols}, warns
}

func jsonPanes(panes []pane.PaneState) []jsonPane {
	out := make([]jsonPane, 0, len(panes))
	for i := range panes {
		out = append(out, newJSONPane(&panes[i]))
	}
	return out
}

// marshal は HTML エスケープなしの 1 行 JSON にする。
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// PanesStatusJSON は panes_status の返り値（キー順: at, host, layout, panes, warnings）。
func PanesStatusJSON(snap *pane.Snapshot) ([]byte, error) {
	host, layout, warns := jsonParts(snap)
	return marshal(jsonStatus{At: snap.At.Format(rfc3339), Host: host, Layout: layout, Panes: jsonPanes(snap.Panes), Warnings: warns})
}

// reportJSON は report の json 形式。target があれば panes と、ペインの要対応をその 1 ペインに絞る
// （ログイン期限の要対応・使用状況・更新・auth はペインに属さないので、絞らず常に入れる。FR-REP-16）。
func reportJSON(in *ReportInput, target *pane.PaneState) ([]byte, error) {
	snap := in.Snapshot
	panes := snap.Panes
	if target != nil {
		panes = []pane.PaneState{*target}
	}
	host, layout, warns := jsonParts(snap)
	att := make([]jsonAttention, 0)
	for _, a := range attentionItems(panes, in.ReportDir, snap.Auth) {
		att = append(att, jsonAttention{Kind: a.Kind, Pane: a.Pane, Detail: a.Detail})
	}
	return marshal(jsonReport{
		At: snap.At.Format(rfc3339),
		Host: jsonReportHost{
			Load1: host.Load1, MemFreeGB: host.MemFreeGB,
			Mem: NewMemJSON(snap), CPU: NewCPUJSON(snap), Swap: NewSwapJSON(snap), Disk: NewDiskJSON(snap),
		},
		Layout: layout, Panes: jsonPanes(panes), Attention: att,
		Usage: NewUsageJSON(snap), Omp: NewOmpJSON(snap), Update: NewUpdateJSON(snap), Auth: NewAuthJSON(snap),
		Warnings: warns,
	})
}
