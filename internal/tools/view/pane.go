package view

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// 数量の上限（API 仕様 §7）。
const (
	tailDefaultLines = 30
	tailMaxLines     = 200
	reportReadMax    = reportsummary.WindowRunes
)

type paneTailArgs struct {
	Session *string `json:"session"`
	Pane    *string `json:"pane"`
	Lines   *int    `json:"lines"`
	Raw     *bool   `json:"raw"`
}

type paneTailJSON struct {
	Pane      string `json:"pane"`
	Lines     int    `json:"lines"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

func (e *env) paneTailTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "pane_tail",
		Description: descPaneTail,
		Scope:       toolkit.ScopeReport,
		Schema: toolkit.Object([]string{"pane"}, toolkit.Props{
			"pane":    toolkit.PaneProp(),
			"session": toolkit.SessionProp(),
			"lines":   toolkit.IntProp("最後の行数（既定 30）", 1, tailMaxLines),
			"raw":     toolkit.BoolProp("true なら飾りも残す"),
		}),
		Handler: e.paneTail,
	}
}

func (e *env) paneTail(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a paneTailArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	lines := tailDefaultLines
	if a.Lines != nil {
		lines = *a.Lines
		if lines < 1 || lines > tailMaxLines {
			return toolkit.Result{}, toolkit.InvalidArg("lines")
		}
	}
	ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	t, err := e.Registry.Tail(ctx, ref, lines, a.Raw != nil && *a.Raw)
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	return toolkit.MarshalResult(paneTailJSON{Pane: ref.Local, Lines: lines, Text: t.Text, Truncated: t.Truncated})
}

type optionJSON struct {
	N           int    `json:"n"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
}

// formQuestionJSON は質問が複数のフォームの質問 1 つ（ask_card の questions）。n は質問の番号（1 始まり）。
type formQuestionJSON struct {
	N            int          `json:"n"`
	Question     string       `json:"question"`
	Options      []optionJSON `json:"options"`
	Multi        bool         `json:"multi,omitempty"`
	AllowsCustom bool         `json:"allows_custom"`
	// Answered は omp の html フォームだけ。画面から分からない質問には付かない。
	Answered *bool `json:"answered,omitempty"`
}

// askCardJSON の question・options・cursor・allows_custom は、画面に開いているカードのもの。
// questions・current は質問が複数のフォームのときだけ付く（current は画面から決められないとき付かない）。
type askCardJSON struct {
	Asking       bool               `json:"asking"`
	Question     string             `json:"question"`
	Options      []optionJSON       `json:"options"`
	Cursor       int                `json:"cursor"`
	AllowsCustom bool               `json:"allows_custom"`
	Questions    []formQuestionJSON `json:"questions,omitempty"`
	Current      int                `json:"current,omitempty"`
	Truncated    bool               `json:"truncated,omitempty"`
	// multi・selected は omp の html フォームのカードだけに付く（開いている質問が複数選択か・いま選ばれている番号）。
	Multi    bool  `json:"multi,omitempty"`
	Selected []int `json:"selected,omitempty"`
	// Blocked は質問を返せない理由。"offscreen" は選択肢が画面の外にあって、開いている質問が決まらないこと（Issue #246・#257）。ほかは付かない。
	Blocked string `json:"blocked,omitempty"`
}

func (e *env) askCardTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "ask_card",
		Description: descAskCard,
		Scope:       toolkit.ScopeReport,
		Schema:      toolkit.Object([]string{"pane"}, toolkit.Props{"pane": toolkit.PaneProp(), "session": toolkit.SessionProp()}),
		Handler:     e.askCard,
	}
}

func (e *env) askCard(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a toolkit.PaneArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	card, err := e.Registry.Card(ctx, ref)
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	if card == nil {
		return toolkit.Result{Text: `{"asking":false}`}, nil
	}
	out := askCardJSON{
		Asking: true, Question: card.Question,
		Cursor: card.Cursor, AllowsCustom: card.AllowsCustom, Truncated: card.Truncated,
	}
	out.Options = optionsJSON(card.Options)
	out.Current = card.Current
	if card.Inline != nil {
		out.Multi, out.Selected = card.Inline.Multi, card.Inline.Selected
		if card.Inline.Offscreen && len(card.Options) == 0 {
			out.Blocked = "offscreen"
		}
	}
	for i, q := range card.Form {
		out.Questions = append(out.Questions, formQuestionJSON{
			N: i + 1, Question: q.Question, Options: optionsJSON(q.Options), Multi: q.Multi, AllowsCustom: q.AllowsCustom, Answered: q.Answered,
		})
	}
	return toolkit.MarshalResult(out)
}

func optionsJSON(opts []agent.Option) []optionJSON {
	out := make([]optionJSON, 0, len(opts))
	for _, o := range opts {
		out = append(out, optionJSON{N: o.N, Label: o.Label, Recommended: o.Recommended})
	}
	return out
}

type reportReadJSON struct {
	Exists    bool   `json:"exists"`
	Path      string `json:"path"`
	UpdatedAt string `json:"updated_at"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	// Summary は先頭の「## 要点」ブロックの要点（FR-R4）。text の窓（reportReadMax 字）の中だけを読み、読めなければ {ok:false,error}。
	Summary reportsummary.Summary `json:"summary"`
}

func (e *env) reportReadTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "report_read",
		Description: descReportRead,
		Scope:       toolkit.ScopeReport,
		Schema:      toolkit.Object([]string{"pane"}, toolkit.Props{"pane": toolkit.PaneProp(), "session": toolkit.SessionProp()}),
		Handler:     e.reportRead,
	}
}

func (e *env) reportRead(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a toolkit.PaneArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	path := pane.ReportPath(e.Cfg.ReportDir, ref.Pos)
	text, mtime, ok, err := readReportFile(path)
	if err != nil {
		return toolkit.Result{}, apperr.Wrap(apperr.Internal, err)
	}
	if !ok {
		return toolkit.Result{Text: `{"exists":false}`}, nil
	}
	out := reportReadJSON{Exists: true, Path: path, UpdatedAt: mtime.Format(time.RFC3339), Summary: reportsummary.Parse(text)}
	if utf8.RuneCountInString(text) > reportReadMax {
		text, out.Truncated = string([]rune(text)[:reportReadMax]), true
	}
	out.Text = text
	return toolkit.MarshalResult(out)
}

// readReportFile は最終報告ファイルを読む。通常ファイルでなければ（無い・リンク・ディレクトリ）ok=false（pane.ReadReportHead）。
func readReportFile(path string) (text string, mtime time.Time, ok bool, err error) {
	// 1 字は UTF-8 で最大 4 バイト。上限字数ぶん＋1 字だけ読めば切り詰めの判定ができる。
	data, mtime, ok, err := pane.ReadReportHead(path, reportsummary.WindowBytes)
	if err != nil || !ok {
		return "", time.Time{}, false, err
	}
	return strings.ToValidUTF8(string(data), "\uFFFD"), mtime, true, nil
}
