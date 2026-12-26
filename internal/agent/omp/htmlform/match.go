package htmlform

import (
	"slices"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// bindInline は画面の読み取り q を form の質問に結び付けたカードを返す。
// 結び付いたら、選択肢・質問文・おすすめは記録のもの、カーソル・選択・チェックは画面のもの（スクロールで隠れた分は番号をずらして合わせる）。
// 結び付かないときは画面の読み取りのまま。ただし選択肢が隠れているかもしれない画面は番号が決まらないので ok=false。
// 記録があるのに、スクロールしてカーソルも映らない画面の並びが結び付かないときも、本文の `○` などの行かもしれないので ok=false。
func bindInline(q inlineQuestion, form []agent.FormQuestion) (agent.Card, bool) {
	idx, offset, ok := locate(q, form)
	if !ok {
		lost := len(form) > 0 && q.card.Inline.Scrolled && q.card.Cursor == 0
		return q.card, !lost && !q.clippedTop && !q.clippedBottom && len(q.card.Options) > 0
	}
	c, info, f := q.card, q.card.Inline, form[idx]
	visible := len(c.Options)
	c.Options = slices.Clone(f.Options)
	for i := range c.Options {
		if i >= offset && i < offset+visible {
			c.Options[i].Recommended = c.Options[i].Recommended || q.card.Options[i-offset].Recommended
		}
	}
	if f.Question != "" {
		c.Question = f.Question
	}
	c.Current = idx + 1
	// 画面の番号（1 始まり）を全体の番号にする。「その他」のカーソルは len(Options)+1。
	switch {
	case c.Cursor > visible:
		c.Cursor = len(c.Options) + 1
	case c.Cursor > 0:
		c.Cursor += offset
	}
	for i := range info.Selected {
		info.Selected[i] += offset
	}
	if visible != len(c.Options) {
		info.Partial = true
		c.Checked = nil // 隠れた選択肢のチェックは分からない
	}
	return c, true
}

// locate は画面に見えている選択肢の並びを持つ form の質問と、その並びが何番目から始まるかを返す。1 つに決まらなければ ok=false。
func locate(q inlineQuestion, form []agent.FormQuestion) (idx, offset int, ok bool) {
	visible := q.card.Options
	if len(visible) == 0 {
		return 0, 0, false
	}
	type hit struct{ idx, offset int }
	var hits []hit
	for i, f := range form {
		if f.Multi != q.card.Inline.Multi {
			continue
		}
		for off := 0; off+len(visible) <= len(f.Options); off++ {
			if (!q.clippedTop && off != 0) || (!q.clippedBottom && off+len(visible) != len(f.Options)) {
				continue
			}
			if sameRun(f.Options[off:off+len(visible)], visible, q.clippedBottom) {
				hits = append(hits, hit{i, off})
			}
		}
	}
	if len(hits) > 1 { // 同じ選択肢の質問が複数。選択肢の上に質問文があるもの（複数あれば長いもの）に絞る
		head := squash(q.head)
		hits = slices.DeleteFunc(hits, func(h hit) bool {
			want := squash(form[h.idx].Question)
			return want == "" || !strings.Contains(head, want)
		})
		longest := 0
		for _, h := range hits {
			longest = max(longest, len(squash(form[h.idx].Question)))
		}
		hits = slices.DeleteFunc(hits, func(h hit) bool { return len(squash(form[h.idx].Question)) < longest })
	}
	if len(hits) != 1 {
		return 0, 0, false
	}
	return hits[0].idx, hits[0].offset, true
}

// sameRun は記録の選択肢 want と画面の選択肢 got が同じ並びか。空白は除いて比べる。cut なら、最後の 1 つは途中まで映っていてもよい。
func sameRun(want, got []agent.Option, cut bool) bool {
	for i := range got {
		w, g := squash(RecommendedRE.ReplaceAllString(want[i].Label, "")), squash(got[i].Label)
		partial := cut && i == len(got)-1 && g != "" && strings.HasPrefix(w, g)
		if w != g && !partial {
			return false
		}
	}
	return true
}

func squash(s string) string { return strings.Join(strings.Fields(s), "") }
