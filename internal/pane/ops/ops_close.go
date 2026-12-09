package ops

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
)

// 閉じる手順の名前（API 仕様 §5.2 の steps）。
const (
	stepCD    = "cd ~"
	stepClear = "clear"
	stepTitle = "title"
)

// promptSuffixes はシェルのプロンプトらしい行の末尾。❮ は tide（fish）の vi モード記号で、
// key bindings の設定によっては通常の入力待ちでもこの記号になる。
var promptSuffixes = []string{"$", "#", "%", ">", "❯", "❮", "➜", "»"}

// Close はエージェントを終了してシェルを片付け、画面を確かめる。idle・shell のみ（P-19）。
// 終了コマンドのあとは、ペインが shell に戻るまで待ってから cd ~ 以降を送る。closeWindow までに戻らなければ
// cd ~ 以降を送らず exit_timeout を返す（エージェントへ cd ~ を入力しない。FR-O5）。
// 最後の画面の確認も closeWindow まで待つ（高負荷で遅れても、閉じたなら ok: true で返す。Issue #187）。
// 確かめられたときだけメモを履歴へ、最終報告を archive/ へ移す。
func (o *Operator) Close(ctx context.Context, ref pane.Ref) (pane.CloseResult, error) {
	unlock, p, err := o.begin(ctx, ref, true)
	if err != nil {
		return pane.CloseResult{}, err
	}
	defer unlock()
	if err := allow(p, agent.StateIdle, agent.StateShell); err != nil {
		return pane.CloseResult{}, err
	}
	res := pane.CloseResult{Steps: []string{}}
	if p.State == agent.StateIdle {
		o.closed.forget(p.ID) // エージェントが動いている。前に閉じたときの印は、このエージェントのメモのものではない
		ad, err := o.adapterFor(p)
		if err != nil {
			return res, err
		}
		exit := ad.ExitCommand()
		if err := o.typeLine(ctx, p.ID, exit); err != nil {
			return res, err
		}
		res.Steps = append(res.Steps, exit)
		if err := o.waitShell(ctx, p); err != nil {
			return res, err
		}
	}
	var clean bool
	for attempt := 0; attempt < closeAttempts && !clean; attempt++ {
		// 2 回目は 1 回目で片付かなかったときのやり直し。steps には 1 回目の手順だけ載せる。
		note := func(s string) {
			if attempt == 0 {
				res.Steps = append(res.Steps, s)
			}
		}
		if err := o.clearInput(ctx, p.ID); err != nil {
			return res, err
		}
		for _, s := range []string{stepCD, stepClear} {
			if err := o.typeLine(ctx, p.ID, s); err != nil {
				return res, err
			}
			note(s)
		}
		if attempt == 0 {
			if err := o.deps.Tmux.SetTitle(ctx, p.ID, ""); err != nil {
				return res, pane.TmuxError(err)
			}
			note(stepTitle)
		}
		var err error
		clean, err = o.waitFor(ctx, o.closeWindow(), pollStep, func(ctx context.Context) bool {
			text, err := o.deps.Tmux.Capture(ctx, p.ID, pane.CaptureLines)
			return err == nil && o.promptOnly(pane.SplitLines(text))
		})
		if err != nil {
			return res, err
		}
	}
	res.State = o.stateOf(ctx, p.ID)
	if !clean {
		return res, nil
	}
	res.OK = true
	o.archiveClosed(ctx, p, ref.ReportArchive, &res)
	return res, nil
}

// closeWindow は pane_close が、終了コマンドのあとに shell へ戻るのと、片付けたあとの画面が「プロンプトだけ」になるのを、
// それぞれ待つ上限。高負荷（load average 20〜30）では 10 秒を超えて遅れ、時間切れを返したあとでペインが閉じて
// メモが残った（Issue #187）。新しい設定は増やさず、accept_timeout と start_timeout の長いほう（既定 30 秒）にする（P-102 と同じ考え方。P-135）。
func (o *Operator) closeWindow() time.Duration {
	return max(o.deps.Cfg.AcceptTimeout, o.deps.Cfg.StartTimeout)
}

// waitShell は終了コマンドを送ったペインが shell に戻るまで、スナップショットを取り直して待つ。
// closeWindow までに戻らなければ apperr.ExitTimeout（details.state は最後に見た状態）。
func (o *Operator) waitShell(ctx context.Context, p pane.PaneState) error {
	last := p.State
	back, err := o.waitFor(ctx, o.closeWindow(), refreshStep, func(ctx context.Context) bool {
		last = o.stateOf(ctx, p.ID)
		return last == agent.StateShell
	})
	if err != nil {
		return err
	}
	if !back {
		return apperr.New(apperr.ExitTimeout, "pane", p.Pos, "state", string(last))
	}
	return nil
}

// closeAttempts は cd ~ と clear で入力欄を片付ける回数の上限（1 回やり直す。Issue #193）。
const closeAttempts = 2

// clearInput はシェルの入力欄を空にする（C-c → C-u。1 回の send-keys）。tern の応答（tsp;e;…）などが入力欄に残っていると、
// 続けて送る cd ~ と clear がそれにくっついて cd ~clear になる（Issue #193）。送ったあと 1 秒待つ。
func (o *Operator) clearInput(ctx context.Context, id string) error {
	if err := o.sendKeys(ctx, id, "C-c", "C-u"); err != nil {
		return err
	}
	return o.sleep(ctx, fixedWait)
}

// typeLine は「文字列 → 1 秒 → Enter → 1 秒」を送る。文字列を送った後は、ctx がキャンセルされても
// Enter まで（と最後の 1 秒）送りきる（入力行に半端な文字列を残さない。NFR-AVL-7）。
func (o *Operator) typeLine(ctx context.Context, id, text string) error {
	if err := o.deps.Tmux.SendLiteral(ctx, id, text); err != nil {
		return pane.TmuxError(err)
	}
	ctx = context.WithoutCancel(ctx)
	if err := o.sleep(ctx, fixedWait); err != nil {
		return err
	}
	if err := o.sendKeys(ctx, id, "Enter"); err != nil {
		return err
	}
	return o.sleep(ctx, fixedWait)
}

// archiveClosed は確認できたペインのメモと最終報告を履歴・archive/ へ移す。失敗は結果を変えずログに残す。
// 現行メモが無くても、同じペインのメモを前の pane_close がこの閉じた状態のうちに移していれば（呼び直し・同時の 2 本目）、note_archived は true。
// reportArchive が空でなければ、最終報告はその控え（自動クローズが置いたもの）の場所へ移す（新しい archive/ ファイルは足さない。Issue #182）。
func (o *Operator) archiveClosed(ctx context.Context, p pane.PaneState, reportArchive string, res *pane.CloseResult) {
	now := o.deps.Clock.Now()
	meta := notes.ArchiveMeta{PaneID: p.ID, Pos: p.Pos, Agent: p.Agent, Title: p.Title, At: now}
	moved, err := o.deps.Notes.Archive(context.WithoutCancel(ctx), meta, notes.ClosedByPaneClose)
	start := o.serverStart(ctx)
	switch {
	case err != nil:
		o.deps.Logger.Warn("メモを履歴へ移せませんでした", "pane", p.ID, "err", err)
	case moved:
		o.closed.mark(p.ID, start)
		res.NoteArchived = true
	default:
		res.NoteArchived = start != "" && o.closed.archived(p.ID, start)
	}
	moveReport := func() (bool, error) { return pane.ArchiveReport(o.deps.FS, o.deps.Cfg.ReportDir, p.Pos, now) }
	if reportArchive != "" {
		moveReport = func() (bool, error) {
			return pane.ArchiveReportTo(o.deps.FS, o.deps.Cfg.ReportDir, p.Pos, reportArchive)
		}
	}
	if _, err := moveReport(); err != nil {
		o.deps.Logger.Warn("最終報告を archive へ移せませんでした", "pane", p.ID, "err", err)
	}
}

// maxPromptLines は枠付きプロンプトとして認める最大の行数（fish・starship の 2〜3 行）。
const maxPromptLines = 3

// promptOnly は画面が「エージェントが消え、シェルのプロンプトだけ」か。
// 非空行が 1 行以下で、あるならプロンプトらしい行（~ を含むか、$ # % > などで終わる）。
// 複数行は、枠付きプロンプト（framedPrompt）だけ認める。
func (o *Operator) promptOnly(lines []string) bool {
	var nonBlank []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			nonBlank = append(nonBlank, t)
		}
	}
	if len(nonBlank) > 1 && !framedPrompt(nonBlank) {
		return false
	}
	scr := agent.NewScreen(lines)
	for _, ad := range o.deps.Adapters {
		if ad != nil && ad.MatchScreen(scr) {
			return false
		}
	}
	if len(nonBlank) == 0 {
		return true
	}
	if len(nonBlank) > 1 {
		return true
	}
	l := nonBlank[0]
	if strings.Contains(l, "~") {
		return true
	}
	for _, s := range promptSuffixes {
		if strings.HasSuffix(l, s) {
			return true
		}
	}
	return false
}

// framedPrompt は非空行（前後の空白は除去済み）が、1 つの枠付きプロンプトか。
// 先頭行が上枠（╭┌╔┏）で始まり ~ を含み、末尾行が下枠（╰└╚┗）で始まって promptSuffixes のどれかで終わる。
// 間の行は無いか、縦線（│├┃║）だけ。枠の中に出力があれば片付いていない。
// tide の右の枠（tide_right_prompt_frame_enabled）のように、先頭行が ╮┐╗┓、末尾行が ╯┘╝┛ で終わって
// 右端まで閉じていてもよい（両方そろったときだけ）。末尾行は閉じ括り（水平線・空白・╯┘╝┛）を除いた
// 残りがプロンプトの記号で終わること。出力や入力が残っていれば記号で終わらず、片付いていない。
func framedPrompt(nonBlank []string) bool {
	n := len(nonBlank)
	first, last := nonBlank[0], nonBlank[n-1]
	if n > maxPromptLines || !startsWithAny(first, "╭┌╔┏") || !startsWithAny(last, "╰└╚┗") || !strings.Contains(first, "~") {
		return false
	}
	closed := endsWithAny(first, "╮┐╗┓")
	if closed != endsWithAny(last, "╯┘╝┛") {
		return false
	}
	if closed {
		last = strings.TrimRight(strings.TrimRight(last, "╯┘╝┛"), " ─━═")
	}
	if !slices.ContainsFunc(promptSuffixes, func(s string) bool { return strings.HasSuffix(last, s) }) {
		return false
	}
	for _, l := range nonBlank[1 : n-1] {
		if strings.Trim(l, "│├┃║ ") != "" {
			return false
		}
	}
	return true
}

// endsWithAny は s が set のどれかの文字で終わるか。
func endsWithAny(s, set string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r != utf8.RuneError && strings.ContainsRune(set, r)
}

// startsWithAny は s が set のどれかの文字で始まるか。
func startsWithAny(s, set string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r != utf8.RuneError && strings.ContainsRune(set, r)
}
