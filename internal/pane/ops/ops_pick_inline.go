package ops

import (
	"context"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/askcard"
)

// answerInlineMulti は html フォームの複数選択の n・text を、全部の選択肢のチェックを画面で確かめる answerChecks で答える。
// n は ns: [n] と同じで、最初から付いているチェックは外す（呼ぶ側が指定していない選択肢を答えに混ぜない）。「その他」だけの答え（text）は、チェックを全部外してから入れる。
func (o *Operator) answerInlineMulti(ctx context.Context, id string, ad agent.Adapter, card agent.Card, a pane.PickAnswer, picked *agent.Option, j *askcard.Journal) (*agent.Option, error) {
	var ns []int
	if a.Text == "" {
		ns = []int{a.N}
	}
	if _, err := o.answerChecks(ctx, id, ad, card, ns, a.Text, j); err != nil {
		return nil, err
	}
	return picked, nil
}
