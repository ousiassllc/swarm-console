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
	c.AllowsCustom = f.AllowsCustom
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
		return locateOther(q, form)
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

// locateOther は「その他」の行だけが映っている（上の選択肢がカードより長い・画面の上へ送られた）ときの質問を返す。offset は選択肢の数。
// 1 問のフォームはその質問。複数なら、下に映る次の質問の 1 つ前（下に Submit が映れば最後）か、すぐ上の続きの行が最後の選択肢の終わりになる質問。
func locateOther(q inlineQuestion, form []agent.FormQuestion) (idx, offset int, ok bool) {
	if !q.card.AllowsCustom {
		return 0, 0, false
	}
	idx = -1
	switch {
	case len(form) == 1:
		idx = 0
	case q.next != "":
		next := squash(q.next)
		for i := 1; i < len(form); i++ {
			if want := squash(form[i].Question); want != "" && strings.HasPrefix(next, want) {
				if idx >= 0 {
					return 0, 0, false
				}
				idx = i - 1
			}
		}
	case q.last:
		idx = len(form) - 1
	default:
		i, _, found := endingWith(form, q.above, func(i, n int) bool { return n == len(form[i].Options)-1 })
		if found {
			idx = i
		}
	}
	if idx < 0 || form[idx].Multi != q.card.Inline.Multi {
		return 0, 0, false
	}
	return idx, len(form[idx].Options), true
}

// endingWith は文言が tail で終わる選択肢（質問 idx の n 番目。0 始まり）を返す。keep が真のものから 1 つに決まらなければ ok=false。
func endingWith(form []agent.FormQuestion, tail string, keep func(idx, n int) bool) (idx, n int, ok bool) {
	want := squash(RecommendedRE.ReplaceAllString(tail, ""))
	if want == "" {
		return 0, 0, false
	}
	hits := 0
	for i, f := range form {
		for j, o := range f.Options {
			if keep(i, j) && strings.HasSuffix(squash(RecommendedRE.ReplaceAllString(o.Label, "")), want) {
				idx, n = i, j
				hits++
			}
		}
	}
	return idx, n, hits == 1
}

// tailOnly はスクロールしている枠に、選択肢の続きの行（字下げの行）だけが映っているか。カードより長い選択肢の終わりや途中の画面。
func tailOnly(rows []string, scrolled bool) bool {
	return scrolled && len(rows) > 0 && !slices.ContainsFunc(rows, func(r string) bool { return !isContinuation(r) })
}

// tailCard は、カーソルのある選択肢の終わりだけが映っている画面（omp は選んでいる行の下端を枠の下端に合わせる。Issue #257）を、
// 続きの文で終わる選択肢が記録の全問の中で 1 つのときに、その選択肢にカーソルがあるカード（Inline.Tail）にする。
func tailCard(title string, rows []string, scrolled bool, form []agent.FormQuestion) (agent.Card, bool) {
	if !tailOnly(rows, scrolled) {
		return agent.Card{}, false
	}
	i, n, ok := endingWith(form, strings.Join(rows, " "), func(int, int) bool { return true })
	if !ok {
		return agent.Card{}, false
	}
	f := form[i]
	c := agent.Card{
		Question: f.Question, Options: marked(f.Options), Cursor: n + 1, AllowsCustom: f.AllowsCustom, Current: i + 1,
		Inline: &agent.InlineCard{Multi: f.Multi, Fields: fields(title), Scrolled: true, Partial: true, Tail: true},
	}
	return c, true
}

// marked は記録の選択肢の写しに、かっこ書きのおすすめを付ける。
func marked(opts []agent.Option) []agent.Option {
	out := slices.Clone(opts)
	for i, o := range out {
		out[i].Recommended = o.Recommended || agent.MarkedRecommended(o.Label)
	}
	return out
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
