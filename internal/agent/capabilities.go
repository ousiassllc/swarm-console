package agent

import (
	"time"
)

// PasteMenu は、大きな貼り付けの直後に確認メニューを開くエージェントのアダプタが、Adapter に加えて実装する（omp。Issue #99）。
// メニューが開いている間に送った Enter はメニューの選択になり、依頼の送信にならない。
type PasteMenu interface {
	// PasteMenuOpen は画面が貼り付けの確認メニューを出しているか。
	PasteMenuOpen(s Screen) bool
	// PasteMenuClose はメニューを閉じるキー。貼った本文を 1 文字も変えずに入力欄へ載せる選択肢（omp は Esc の「Paste inline」）にする。
	PasteMenuClose() Key
}

// InputReader は、画面の入力欄に載っている文字を読めるアダプタが、Adapter に加えて実装する（omp・claude・codex。Issue #258）。
// 送ったはずの指示が入力欄に残っている（送れていない）ことを、画面で確かめるのに使う。
type InputReader interface {
	// InputText は画面の入力欄の文字（行は空白でつなぐ。薄い字の案内文も混ざる）と、貼り付けの印があるか。入力欄が読めなければ空と false。
	InputText(s Screen) (text string, pasted bool)
}

// SlashTyper は、大きな貼り付けを `<pasted_content>` のような塊にまとめ、先頭の `/スキル名` をスラッシュコマンドとして展開しなくなるエージェントのアダプタが、
// Adapter に加えて実装する（claude。Issue #213）。dispatch の指示文の 1 行目（/スキル名 引数…）は貼らずに入力として打ち、残りだけを貼る。
// 打った 1 行目が先頭に残るので、貼った本文はそのスキルへの依頼（引数）として渡る。
type SlashTyper interface {
	// TypesLeadingSlash は常に true（実装しているだけで有効になる印）。
	TypesLeadingSlash() bool
}

// Submitter は、選択肢を選んだあとに回答の確定（Submit）の Enter がもう 1 回要る質問フォームを出すエージェントのアダプタが、
// Adapter に加えて実装する（omp v19。Issue #111）。
type Submitter interface {
	// SubmitFocused は質問カードのカーソルが Submit の行にあるか。ここで Enter を送ると回答が確定する。
	SubmitFocused(s Screen) bool
}

// WorkProbe は、画面が作業中を映さなくなっても、エージェント自身が書くログから作業の跡を読めるアダプタが、Adapter に加えて実装する（omp。Issue #113）。
// omp は負荷が高いと画面の描き直しが止まり、作業中でも起動画面のまま idle と読めることがある。
type WorkProbe interface {
	// LastWork は pid のプロセスのログで、since 以降にあった作業（モデルの呼び出し）の最後の時刻。
	// 起動時の取得や定期の更新など、作業ではない行は数えない。ログが無い・読めない・作業の行が無いときは ok=false。
	LastWork(pid int, since time.Time) (at time.Time, ok bool)
}

// TurnProbe は、エージェントが会話の記録（omp はセッションの jsonl）をファイルに書くアダプタが、WorkProbe に加えて実装する（omp。Issue #118）。
// 長いコマンド（学習・CI 待ちなど）の実行中はモデルの呼び出しの行がログに出ないので、記録の末尾が「作業の番の途中」かで作業中かを確かめる。
type TurnProbe interface {
	// Turn は pid のプロセスの会話の記録の、since 以降の最後のやり取りの時刻 last と、その番がまだ終わっていないか inTurn を返す。
	// 番の途中は、ユーザーの指示・ツールの呼び出し（結果を待っている）・ツールの結果（次のモデルの応答を待っている）。最終の応答（ツールの呼び出しを伴わない）や中断で終わっていれば inTurn=false。
	// 記録が無い・読めない・since 以降のやり取りが無いときは ok=false。
	Turn(pid int, since time.Time) (last time.Time, inTurn, ok bool)
}

// JobProbe は、画面にバックグラウンドのジョブ（長く動く別のコマンドなど）の実行中が出るエージェントのアダプタが、Adapter に加えて実装する（omp。Issue #177 の自動クローズ）。
// ジョブが動いている間にペインを閉じるとジョブごと止まるので、あるなら閉じない。
type JobProbe interface {
	// BackgroundJobs は画面が、バックグラウンドのジョブが動いている（待っている）ことを出しているか。
	BackgroundJobs(s Screen) bool
}

// WaitProbe は、画面にサブエージェントなどの完了を待つ行が出るエージェントのアダプタが、Adapter に加えて実装する（omp。Issue #218）。
// 待っている間は画面が変わらないので、working のまま画面が変わらなくても stalled にしない。
type WaitProbe interface {
	// Waiting は画面の最後の本文の行が、完了を待つ行（omp の `▸ wait: Waiting for subagents`）か。
	Waiting(s Screen) bool
}

// Toggler は、複数選択（チェックボックス）の質問を出すエージェントのアダプタが、Adapter に加えて実装する（omp。Issue #111）。
// 複数選択では、カーソルを選択肢に合わせて Enter を送っても、その選択肢にはチェックが付かないことがあるので、先にチェックを付ける。
type Toggler interface {
	// ToggleKeys はカーソルが n 番にあるとき、n 番にチェックを付けるキー。すでにチェックされている・単一選択のカードは空。
	ToggleKeys(s Screen, n int) []Key
}

// Outcome は会話の記録の最後のやり取りの結末（OutcomeProbe）。
type Outcome string

// 結末の値。最終の応答（モデルが自分で終えた）だけが OutcomeDone。それ以外は、完了とは読まない。
const (
	// OutcomeRunning は番の途中（ユーザーの指示・ツールの呼び出し・ツールの結果が最後）。
	OutcomeRunning Outcome = "running"
	// OutcomeDone はモデルの最終の応答（stopReason=stop）で終わった。
	OutcomeDone Outcome = "done"
	// OutcomeAborted は中断で終わった。
	OutcomeAborted Outcome = "aborted"
	// OutcomeError は失敗で終わった。
	OutcomeError Outcome = "error"
	// OutcomeOther は上のどれでもない（長さの上限など、知らない stopReason）。
	OutcomeOther Outcome = "other"
)

// OutcomeProbe は、会話の記録の最後のやり取りが、正常な完了か・中断か・失敗かまで読めるアダプタが、TurnProbe に加えて実装する（omp。Issue #177 の自動クローズ）。
type OutcomeProbe interface {
	// Outcome は pid のプロセスの会話の記録の、since 以降の最後のやり取りの時刻 last と結末を返す。
	// 記録が無い・読めない・since 以降のやり取りが無いときは ok=false。
	Outcome(pid int, since time.Time) (last time.Time, outcome Outcome, ok bool)
}

// Reaction は、作業中のエージェントに送った指示への反応（Issue #120。decisions.md P-109）。
type Reaction string

// 反応の 3 値。判定はエージェント自身の会話の記録だけで行い、画面の文字は使わない。
const (
	// ReactionActed は、指示がユーザーの指示として会話に入り、そのあとエージェントが応答した。
	ReactionActed Reaction = "acted"
	// ReactionIgnored は、指示がユーザーの指示にならず、ツールの出力など別のものとして記録された（エージェントは外から紛れ込んだ文として扱う）。
	ReactionIgnored Reaction = "ignored"
	// ReactionUnverified は、記録から判断できなかった（記録が読めない・上限までに現れない・受け取ったが応答がまだ無い）。
	ReactionUnverified Reaction = "unverified"
)

// 反応の根拠（ReactionReading.Basis）。
const (
	BasisUserMessage      = "user_message"          // ユーザーの指示として記録され、そのあとの応答がある（acted）
	BasisToolOutput       = "tool_output"           // ツールの出力に混ざって記録された（ignored）
	BasisUserMessageNoAns = "user_message_no_reply" // ユーザーの指示として記録されたが、応答がまだ無い（unverified）
	BasisNotFound         = "not_found"             // 記録に現れなかった（unverified）
	BasisRecordUnreadable = "record_unreadable"     // 会話の記録を開けなかった（unverified）
	BasisUnsupported      = "unsupported"           // エージェントが会話の記録を読めない種類・pid が分からない（unverified）
)

// ReactionReading は 1 回の読み取りの結果。Final が true なら、待っても変わらない。
type ReactionReading struct {
	Reaction Reaction
	Basis    string
	Final    bool
}

// ReactionProbe は、会話の記録（omp はセッションの jsonl）に、送った指示がどう記録されたかを読めるアダプタが、Adapter に加えて実装する（omp。Issue #120）。
type ReactionProbe interface {
	// Reaction は pid のプロセスの会話の記録の、since 以降で、text（貼り付けた本文）がどう扱われたかを返す。
	Reaction(pid int, since time.Time, text string) ReactionReading
}

// NativeView は Native.NativeScreen が組み立てた画面と、画面からは読めない付帯情報。
type NativeView struct {
	Screen Screen
	// Form は質問カードが出ているときの、フォーム全体の質問（出ていなければ nil。1 問だけのフォームも 1 つ入る）。
	// 組み立てた画面には開いている 1 問目のカードだけが載り、選んだあとの遷移は見えない。
	Form []FormQuestion
	// AskID は質問カードが出ているときの、答え待ちの ask の呼び出しの ID（会話の記録の toolCall の id）。出ていなければ空。
	// 送ったあとに、この呼び出しの結果として記録された答えを AskAnswers で読むのに使う。
	AskID string
}

// AskForm は、答え待ちの質問フォームの全問を会話の記録から読めるアダプタが、Adapter に加えて実装する（omp。Issue #185）。
// 画面は開いている 1 問しか映さない（tern の画面は最初の 1 問だけ）が、記録には ask の呼び出しの全問が残っている。
type AskForm interface {
	// AskForm は pid のプロセスの会話の記録の、答え待ちの ask の全問（1 問だけのフォームも 1 つ返す）。答え待ちでない・読めないときは ok=false。
	AskForm(pid int) (qs []FormQuestion, ok bool)
}

// Native は、エージェントが tern の画面（TSP。Tern Surface Protocol）を出しているペインを読めるアダプタが、Adapter に加えて実装する（omp。Issue #121）。
// tern の画面のペインは、端末の画面（capture-pane）に何も描かれず、pane_title には最後の 1 フレーム（差分）だけが入る。
// 画面の文字で状態を読む判定は、会話の記録（omp はセッションの jsonl）から組み立てた「普通の画面と同じ形の画面」に対して動かす。
type Native interface {
	// NativeTitle は pane_title が tern の画面データ（omp は `tsp;` で始まる）か。
	NativeTitle(title string) bool
	// NativeScreen は pid のプロセスの会話の記録から、画面の最後 maxLines 行までを普通の画面と同じ形に組み立てる。
	// 記録が読めないときは ok=false。
	NativeScreen(pid int, maxLines int) (v NativeView, ok bool)
	// NativeDelivered は since 以降に、text が指示（ユーザーの発言）として記録されたか。
	// tern の画面には入力欄が描かれないので、貼った本文が入力欄から消えたことの代わりに、受理の確認に使う。
	NativeDelivered(pid int, text string, since time.Time) bool
}
