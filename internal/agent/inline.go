package agent

import (
	"regexp"
	"slices"
)

// InlineCard は omp の html フォーム（質問が同じ枠に並び、選択肢の下に Submit がある画面。Issue #242）の、開いている質問の情報。
// この形では「その他」の行がそのまま入力欄で、別の入力欄は開かない。
type InlineCard struct {
	Multi    bool  // 開いている質問が複数選択
	Selected []int // 開いている質問で、いま選ばれている・チェックされている選択肢の番号（画面に映っている分。最初から選ばれているものを含む）
	// CustomFilled は「その他」の行に文字が入っていること。CustomChosen はそれが答えになっていること。
	CustomFilled bool
	CustomChosen bool
	// HeadCut は開いている質問の上がスクロールで隠れていて、質問文が途中から映っているかもしれないこと。
	HeadCut bool
	// Fields は Submit までの欄の数（枠の見出しの `N of M answered` の M。見出しに無ければ 1）。
	Fields int
	// Partial は開いている質問の選択肢の一部がスクロールで隠れていること（Selected は映っている分だけ）。
	Partial bool
	// Folded は閉じている質問の行（画面に映っている分だけ）。
	Folded []FoldedQuestion
	// Scrolled はカードの中身が枠に収まらずスクロールしていること。カーソルの行が画面の外にあるかもしれない（Issue #246）。
	Scrolled bool
	// Offscreen は開いている質問の選択肢が画面の外にあって読めないこと（OffscreenReader の返すカードだけ）。
	Offscreen bool
	// Tail は、カーソルのある選択肢の 1 行目が画面の外にあって、続きの行だけが映っていること（Issue #257）。
	// このとき Cursor は続きの文から決めたものなので、1 行目まで戻して確かめるまでは Enter・Space を送らない。
	Tail bool
}

// FormSubmit は、omp の html フォームのカーソルが Submit の行にある（開いている質問が無い）画面を見分けるアダプタが、Adapter に加えて実装する。
// この段からは Shift+Tab で前の質問へ戻れる（Issue #257）。
type FormSubmit interface {
	FormSubmitFocused(s Screen) bool
}

// OffscreenReader は、質問カードの中身がスクロールして ParseCard が読めない画面を見分けるアダプタが、Adapter に加えて実装する（omp。Issue #246）。
type OffscreenReader interface {
	// OffscreenCard は、質問カードが出ているのに開いている質問の選択肢が画面の外にあって読めないときだけ ok=true。
	// 返すカードは Cursor=0・Inline.Offscreen=true。開いている質問が会話の記録だけで決まる（1 問のフォーム）ときは、
	// 質問文と選択肢を記録から入れる。決まらなければ Question は空で Options は無い。
	OffscreenCard(s Screen) (Card, bool)
}

// FoldedQuestion は閉じている質問の行。Text は見出しの行と字下げの続き行をつないだもので、後ろに入力欄の行が混ざることがある。
type FoldedQuestion struct {
	Text     string
	Answered bool
}

// FormBinder は、画面の開いている質問を会話の記録の全問と突き合わせて読めるアダプタが、Adapter に加えて実装する（omp。Issue #242）。
type FormBinder interface {
	// BindForm は ParseCard・ToggleKeys が form と突き合わせて読むアダプタを返す。
	BindForm(form []FormQuestion) Adapter
}

var (
	markedRE  = regexp.MustCompile(`(?i)[（(][^（()）]*(?:おすすめ|推奨|recommended)[^（()）]*[）)]`)
	negatedRE = regexp.MustCompile(`(?i)非推奨|非おすすめ|ない|ません|\bnot\b`)
)

// MarkedRecommended は選択肢の文言が、かっこ書きでおすすめ（`（おすすめ）`・`（…推奨）` など）を示しているか。
// 否定の書き方（`（非推奨）`・`(not recommended)`・`（おすすめしない）`）は数えない。
func MarkedRecommended(label string) bool {
	return slices.ContainsFunc(markedRE.FindAllString(label, -1), func(m string) bool { return !negatedRE.MatchString(m) })
}
