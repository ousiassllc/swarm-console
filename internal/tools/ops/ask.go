package ops

import (
	"context"
	"encoding/json"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

type askPickArgs struct {
	Session *string      `json:"session"`
	Pane    *string      `json:"pane"`
	N       *int         `json:"n"`
	Text    *string      `json:"text"`
	Answers []answerArgs `json:"answers"`
}

// answerArgs は answers の 1 つ（質問 1 つへの答え）。n・ns・text のどれか 1 つ、または複数選択の質問へのチェックと「その他」の文章（ns と text の両方。Issue #237）。
type answerArgs struct {
	N    *int    `json:"n"`
	Ns   []int   `json:"ns"`
	Text *string `json:"text"`
}

type pickedJSON struct {
	N     int    `json:"n"`
	Label string `json:"label"`
}

// answerJSON は answers で送った 1 つの結果。question は質問の番号（1 始まり）。選択肢を選んだときは picked、「その他」に打ったときは custom（本文は返さない）。
// tern の画面で、記録に確定した答えが複数選択で 2 つ以上の選択肢だったときは、picked ではなく picks に全部入れる。
type answerJSON struct {
	Question int          `json:"question"`
	Picked   *pickedJSON  `json:"picked,omitempty"`
	Picks    []pickedJSON `json:"picks,omitempty"`
	Custom   bool         `json:"custom,omitempty"`
}

type askPickJSON struct {
	OK         bool         `json:"ok"`
	State      string       `json:"state"`
	Picked     *pickedJSON  `json:"picked,omitempty"`
	CardClosed bool         `json:"card_closed"`
	Answers    []answerJSON `json:"answers,omitempty"`
}

func (e *env) askPickTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "ask_pick",
		Description: descAskPick,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"pane"}, toolkit.Props{
			"pane":    toolkit.PaneProp(),
			"session": toolkit.SessionProp(),
			"n":       map[string]any{"type": "integer", "minimum": 1, "description": "選ぶ番号（1 始まり）。text・answers と同時に指定しない"},
			"text":    toolkit.StrProp("「その他」に打つ文字（8000 字まで）。n・answers と同時に指定しない"),
			"answers": map[string]any{
				"type":        "array",
				"description": "質問が複数のフォームに、先頭の質問から順にまとめて答える（質問の数だけ）。n・text と同時に指定しない",
				"minItems":    1,
				"items": toolkit.Object(nil, toolkit.Props{
					"n":    map[string]any{"type": "integer", "minimum": 1, "description": "選ぶ番号（1 始まり）。ns・text と同時に指定しない"},
					"ns":   map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "integer", "minimum": 1}, "description": "複数選択（multi: true）の質問に、チェックを付ける番号をまとめて渡す（1 始まり、重ならない）。ちょうどその番号だけにチェックが付く。text と一緒に指定するとチェックと「その他」の文章を 1 問の答えとして渡せる。n と同時に指定しない"},
					"text": toolkit.StrProp("「その他」に打つ文字（8000 字まで）。複数選択の質問では ns と一緒に指定できる（チェックと「その他」の文章を一緒に渡す）。n と同時に指定しない"),
				}),
			},
		}),
		Handler: e.askPick,
	}
}

func (e *env) askPick(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a askPickArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	if a.Answers != nil {
		if a.N != nil || a.Text != nil || len(a.Answers) == 0 {
			return toolkit.Result{}, toolkit.InvalidArg("answers")
		}
		return e.askPickAnswers(ctx, c, a)
	}
	if (a.N == nil) == (a.Text == nil) {
		return toolkit.Result{}, toolkit.InvalidArg("n")
	}
	n, text := 0, ""
	if a.N != nil {
		if n = *a.N; n < 1 {
			return toolkit.Result{}, toolkit.InvalidArg("n")
		}
	} else {
		if text = *a.Text; text == "" {
			return toolkit.Result{}, toolkit.InvalidArg("text")
		}
		if err := e.Safety.CheckText(text); err != nil {
			return toolkit.Result{}, toolkit.WithField(err, "text")
		}
	}
	ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	res, err := e.Ops.PickAsk(ctx, ref, n, text)
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	out := askPickJSON{OK: res.OK, State: string(res.State), CardClosed: res.CardClosed}
	if res.Picked != nil {
		out.Picked = &pickedJSON{N: res.Picked.N, Label: res.Picked.Label}
	}
	return toolkit.MarshalResult(out)
}

// askPickAnswers は answers（質問が複数のフォームへのまとめた答え）を検査してペインへ送る。
func (e *env) askPickAnswers(ctx context.Context, c auth.Client, a askPickArgs) (toolkit.Result, error) {
	answers := make([]pane.PickAnswer, len(a.Answers))
	for i, in := range a.Answers {
		// n・ns・text のどれか 1 つ。ns と text だけは一緒に指定できる（チェックと「その他」の文章。Issue #237）。
		shapeOK := toolkit.ExactlyOne(in.N != nil, in.Ns != nil, in.Text != nil) || (in.Ns != nil && in.Text != nil && in.N == nil)
		if !shapeOK || (in.Ns != nil && !toolkit.DistinctPositive(in.Ns)) || (in.N != nil && *in.N < 1) || (in.Text != nil && *in.Text == "") {
			return toolkit.Result{}, toolkit.InvalidArg("answers")
		}
		answers[i].Ns = in.Ns
		if in.N != nil {
			answers[i].N = *in.N
		}
		if in.Text != nil {
			answers[i].Text = *in.Text
			if err := e.Safety.CheckText(*in.Text); err != nil {
				return toolkit.Result{}, toolkit.WithField(err, "answers")
			}
		}
	}
	ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	res, err := e.Ops.PickAnswers(ctx, ref, answers)
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	out := askPickJSON{OK: res.OK, State: string(res.State), CardClosed: res.CardClosed}
	for _, r := range res.Answers {
		aj := answerJSON{Question: r.Question, Custom: r.Custom}
		if r.Picked != nil {
			aj.Picked = &pickedJSON{N: r.Picked.N, Label: r.Picked.Label}
		}
		for _, o := range r.Picks {
			aj.Picks = append(aj.Picks, pickedJSON{N: o.N, Label: o.Label})
		}
		out.Answers = append(out.Answers, aj)
	}
	return toolkit.MarshalResult(out)
}
