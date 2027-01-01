package htmlform

import (
	"slices"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
)

// hit は画面の選択肢の並びが合った質問 form[idx] と、その並びが始まる選択肢 offset（0 始まり）。
type hit struct{ idx, offset int }

// narrow は並びが合った質問を、選択肢の上の質問文・下の次の質問か Submit・上の閉じた質問の行で絞る。
// 画面から読めない・form のどの質問とも合わない手がかりは使わない。
func narrow(q inlineQuestion, form []agent.FormQuestion, hits []hit) []hit {
	keep := func(ok func(idx int) bool) {
		hits = slices.DeleteFunc(hits, func(h hit) bool { return !ok(h.idx) })
	}
	if open := openByHead(shownHead(q), q.card.Inline.HeadCut, form, hits); len(open) > 0 {
		keep(func(i int) bool { return slices.Contains(open, i) })
	}
	// 候補が 1 つで、閉じた行がその候補自身の質問文で始まるなら、記録に無い欄（質問文と同じ語で始まる文字入力欄）の
	// 見出しかもしれないので手がかりにしない。
	clue := func(found []int) []int {
		if len(hits) == 1 && slices.Contains(found, hits[0].idx) {
			return nil
		}
		return found
	}
	if next := clue(foldedAs(q.next, q.nextCut, form)); len(next) > 0 {
		keep(func(i int) bool { return slices.Contains(next, i+1) })
	} else if q.last {
		keep(func(i int) bool { return i == len(form)-1 })
	}
	if prev := clue(foldedAs(q.prev, false, form)); len(prev) > 0 {
		keep(func(i int) bool { return slices.Contains(prev, i-1) })
	}
	return hits
}

// shownHead は選択肢の並びより上の行のうち、質問文として読める分（空白を除く）。前の選択肢の続きの行（q.above）は数えない。
func shownHead(q inlineQuestion) string { return strings.TrimSuffix(squash(q.head), squash(q.above)) }

// contradicts は、画面の質問文が form[idx] ではなく別の質問の文に読めるか。選択肢が記録と違う画面（disabled の選択肢が
// 出ないなど）では、開いていない質問だけの並びが合うことがある。
func contradicts(q inlineQuestion, form []agent.FormQuestion, idx int) bool {
	shown := shownHead(q)
	if shown == "" {
		return false
	}
	own := squash(form[idx].Question)
	if own != "" && strings.Contains(shown, own) { // own を含むもっと長い質問文（の終わり）が映っていれば、開いているのはそちら
		return slices.ContainsFunc(form, func(f agent.FormQuestion) bool {
			want := squash(f.Question)
			return len(want) > len(own) && (strings.Contains(want, own) && strings.Contains(shown, want) ||
				len(shown) > len(own) && strings.HasSuffix(want, shown))
		})
	}
	if strings.HasSuffix(own, shown) {
		return false
	}
	return slices.ContainsFunc(form, func(f agent.FormQuestion) bool {
		want := squash(f.Question)
		return want != "" && (strings.Contains(shown, want) || strings.HasSuffix(want, shown))
	})
}

// openByHead は hits のうち、選択肢の上の質問文 shown（shownHead）に質問文の全文がある質問（複数あれば長いもの）を返す。
// 無ければ、質問文の途中から映っているとみて、shown で終わる質問を返す。
// shown の上が隠れているかもしれない（cut）ときは、短い質問文が長い質問文の終わりと同じことがあるので、両方を返す。
func openByHead(shown string, cut bool, form []agent.FormQuestion, hits []hit) []int {
	if shown == "" {
		return nil
	}
	var full, tail []int
	longest := 0
	for _, h := range hits {
		want := squash(form[h.idx].Question)
		switch {
		case want == "":
		case strings.Contains(shown, want):
			full = append(full, h.idx)
			longest = max(longest, len(want))
		case strings.HasSuffix(want, shown):
			tail = append(tail, h.idx)
		}
	}
	full = slices.DeleteFunc(full, func(i int) bool { return len(squash(form[i].Question)) < longest })
	if len(full) > 0 && !cut {
		return full
	}
	return append(full, tail...)
}

// foldedAs は閉じた質問の行 text が表す form の質問（行の先頭に当たる質問文のうち最も長いもの）を返す。
// cut なら行の続きが画面の外にあるかもしれないので、text で始まる質問も含める。
func foldedAs(text string, cut bool, form []agent.FormQuestion) []int {
	shown := squash(text)
	if shown == "" {
		return nil
	}
	var full, partial []int
	longest := 0
	for i, f := range form {
		want := squash(f.Question)
		switch {
		case want == "":
		case strings.HasPrefix(shown, want):
			full = append(full, i)
			longest = max(longest, len(want))
		case cut && strings.HasPrefix(want, shown):
			partial = append(partial, i)
		}
	}
	full = slices.DeleteFunc(full, func(i int) bool { return len(squash(form[i].Question)) < longest })
	return append(full, partial...)
}
