package agent

// AskAnswer は質問フォームの 1 問に、会話の記録で確定した答え。Picks は選んだ選択肢の番号（1 始まり、選択肢の順）、
// Custom は「その他」に打った文字があること（本文は持たない）。どちらも空なら、答えが無い・選択肢と結び付けられなかった。
type AskAnswer struct {
	Picks  []int
	Custom bool
}

// AskAnswers は、質問フォームに確定した答えを会話の記録から読めるアダプタが、Adapter に加えて実装する（omp。Issue #185）。
// tern の画面では、送ったキーが答えのとおりに効いたか（フォーカス・カーソル）が画面から読めないので、確定したあとに記録と照らし合わせる。
type AskAnswers interface {
	// AskAnswers は pid のプロセスの会話の記録で、callID の ask の結果に記録された答えを form の質問の順に返す（選択肢の番号は form のもの）。
	// 結果がまだ記録されていない・読めないときは ok=false。取り消されたなどで答えが無いときは ok=true で空。
	AskAnswers(pid int, callID string, form []FormQuestion) (answers []AskAnswer, ok bool)
}
