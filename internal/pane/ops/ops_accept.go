package ops

import (
	"context"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/panememo"
	"github.com/ousiassllc/swarm-console/internal/pane/ops/screencheck"
)

// delivery は指示を貼って Enter を送った結果。
type delivery struct {
	sent     bool // 1 文字でも入力欄へ送った
	pasted   bool // 本文の全部を貼り終えた
	accepted bool // 受理を確かめた（画面か、会話の記録）
	unknown  bool // Enter は送ったが、受理したかどうかを確かめきれなかった（失敗ではない。Issue #258）
	// notDelivered は unknown のうち、待ちの終わりに idle で、送れていない根拠があること（会話の記録に無い・Enter のあとずっと画面が読めて作業中にならなかった・入力欄に残っている）。
	notDelivered bool
	state        agent.State // unknown のとき、待ちの終わりに読んだ状態
}

// pasteAndAccept は Paste → 1 秒 → （貼り付けの確認メニューが開いていれば閉じる）→ Enter → 受理待ち。prior は送る前の状態、pid はエージェントの pid（0 は未確認）。
// 受理 = working になった、または会話の記録にユーザーの指示として入った（画面が遅れる・止まる・すぐ終わる番でも読める）。
// すでに working・stalled だったペインは、画面で見るときは、貼った本文の末尾が画面から消えたことも条件にする。
// Enter が効かないことがある（起動直後の omp は入力を受けても送信を受け付けず、負荷が高いと長引く。Issue #101）。
// Enter から enterRetryStep たっても画面が idle と読めるとき（working になっていない = 送信されていない）は Enter を送り直す。
// 貼り付けの確認メニューが遅れて開いていたら、Enter の代わりに閉じるキーを送る。
// 画面が読めない（unknown）ときや working・stalled のままのときは送り直さない（作業中のエージェントに余計な Enter を送らない）。
// 送り直した Enter が空の入力欄に届いても何も起きない。
// キーの送信に失敗しても（高負荷の時間切れは、届いていることもある）期限まで受理を待ち、idle なら送り直す。最後まで受理されず idle のときだけ、その失敗を返す。
// メニューを閉じる待ちと受理待ちは 1 つの期限（固定の 1 秒のあと window）を分け合う（NFR-PERF-4: 決着は 1 秒 + window 以内）。
// window は acceptWindow が決める。
// Enter を送り直したら、回数と最初の Enter からの経過時間をログに残す（依頼文は出さない）。
// slash が true で、エージェントが SlashTyper（claude）なら、text の 1 行目が /スキル名 のとき、その 1 行を貼らずに打ち、残りを貼る（Issue #213。dispatch だけ）。
// 貼り付けに成功した後は、クライアントの切断・キャンセルで途中にならないよう ctx から切り離して Enter まで送る
// （入力欄に半端な本文を残さない。NFR-AVL-7）。
func (o *Operator) pasteAndAccept(ctx context.Context, id string, ad agent.Adapter, pid int, text string, prior agent.State, window time.Duration, slash bool) (d delivery, err error) {
	since := o.deps.Clock.Now()
	o.drafts.Put(id, panememo.Draft{Text: text, Since: since})
	if d.sent, err = o.input(ctx, id, ad, text, slash); err != nil {
		return d, pane.TmuxError(err)
	}
	d.sent, d.pasted = true, true
	ctx = context.WithoutCancel(ctx)
	if err := o.sleep(ctx, fixedWait); err != nil {
		return d, err
	}
	window = o.acceptWindow(ctx, window)
	deadline := o.deps.Clock.Now().Add(window)
	if closed, err := o.closePasteMenu(ctx, id, ad, deadline); err != nil || !closed {
		return d, err
	}
	firstEnter := o.deps.Clock.Now()
	lastEnter, lastProbe := firstEnter, firstEnter
	keyErr := o.sendKeys(ctx, id, "Enter")
	wasWorking := prior == agent.StateWorking || prior == agent.StateStalled
	resends, seen := 0, false
	blind := false // Enter のあと、画面が読めない間があった（その間に受理して終えたかもしれない）
	d.accepted, err = o.waitFor(ctx, max(deadline.Sub(o.deps.Clock.Now()), 0), pollStep, func(ctx context.Context) bool {
		st, rd := o.look(ctx, id, ad)
		blind = blind || st == agent.StateUnknown
		if st == agent.StateWorking && (!wasWorking || o.landed(ad, rd, text, firstEnter)) {
			seen = true
			return true
		}
		now := o.deps.Clock.Now()
		if now.Sub(lastProbe) >= enterRetryStep {
			lastProbe = now
			if found, _ := o.recorded(ctx, id, ad, pid, text, since); found {
				return true
			}
		}
		if st == agent.StateIdle && now.Sub(lastEnter) >= enterRetryStep {
			lastEnter = now
			resends++
			o.deps.Logger.Info("Enter を送り直しました", "pane", id, "attempt", resends, "elapsed", now.Sub(firstEnter), "state", st)
			key := "Enter"
			if pm, ok := ad.(agent.PasteMenu); ok && pm.PasteMenuOpen(agent.NewScreen(rd.Lines)) {
				key = pm.PasteMenuClose().Name
			}
			keyErr = o.sendKeys(ctx, id, key)
		}
		return false
	})
	if err != nil {
		return d, err
	}
	if seen {
		o.deps.Unaccepted.Clear(id)
	} else {
		// 画面で working を見ていない指示は、記録で受理を確かめたときも覚える。画面が idle のまま止まっていても、作業していることがある
		// （Issue #113。外すと作業中のペインが空きに見え、次の指示を二重に送る）。画面が working に戻れば Registry が外す。
		o.deps.Unaccepted.Mark(id, firstEnter)
	}
	if !d.accepted {
		var gap bool
		d.state, gap = o.settledState(ctx, id) // 覚えたあとに読むので、ログに作業の跡があれば idle にならない
		var readable bool
		d.accepted, readable = o.recorded(ctx, id, ad, pid, text, since)
		d.unknown = !d.accepted
		d.notDelivered = d.unknown && d.state == agent.StateIdle && (readable || (!blind && !gap) || o.leftInInput(ctx, id, ad, text))
	}
	if resends > 0 {
		o.logResendOutcome(id, resends, o.deps.Clock.Now().Sub(firstEnter), d.accepted, keyErr != nil)
	}
	if d.accepted {
		o.drafts.Forget(id)
		return d, nil
	}
	if d.notDelivered {
		return d, keyErr
	}
	return d, nil
}

// settleWindow は受理待ちの終わりに状態を読めなかったとき、読めるまで取り直す上限（1 回の失敗で不明と決めない。Issue #258）。
const settleWindow = 3 * time.Second

// settledState は id の状態。読めなければ settleWindow まで取り直す。gap は読めない回があったか。
func (o *Operator) settledState(ctx context.Context, id string) (st agent.State, gap bool) {
	_, _ = o.waitFor(ctx, settleWindow, refreshStep, func(ctx context.Context) bool {
		st = o.stateOf(ctx, id)
		gap = gap || st == agent.StateUnknown
		return st != agent.StateUnknown
	})
	return st, gap
}

// recorded は、会話の記録に since 以降のユーザーの指示として text があるか（found）と、記録を読めて「無い」ことも根拠にできるか（readable）（agent.ReactionProbe。omp）。
// 画面の描き直しが遅れる・止まる高負荷でも、受理したことを読める。pid が 0（shell から起動した直後）はスナップショットを取り直して探す。
func (o *Operator) recorded(ctx context.Context, id string, ad agent.Adapter, pid int, text string, since time.Time) (found, readable bool) {
	rp, ok := ad.(agent.ReactionProbe)
	if !ok || !screencheck.Distinctive(text) {
		return false, false
	}
	if pid == 0 {
		if snap, err := o.reg.Refresh(ctx); err == nil {
			if p, ok := snap.Find(id); ok {
				pid = p.AgentPID
			}
		}
	}
	if pid == 0 {
		return false, false
	}
	basis := rp.Reaction(pid, since, text).Basis
	found = basis == agent.BasisUserMessage || basis == agent.BasisUserMessageNoAns
	return found, basis != agent.BasisRecordUnreadable && basis != agent.BasisUnsupported
}

// input は text を入力欄へ載せる（Enter は送らない）。sent は 1 文字でも入力欄へ送ったか。
// 通常は 1 回の bracketed paste。slash のとき（pasteAndAccept）は、claude が長い貼り付けを塊にまとめて先頭の /スキル名 を展開しないので、
// 1 行目（/スキル名 引数…）を send-keys -l で打ち、そのあとに続く本文（改行から後ろ）を貼る。1 行目しか無い短い指示は、これまでどおり貼る。
// 打ったあとの貼り付けが失敗したときは、1 行目が入力欄に残る（sent は true）。
func (o *Operator) input(ctx context.Context, id string, ad agent.Adapter, text string, slash bool) (sent bool, err error) {
	if _, ok := ad.(agent.SlashTyper); ok && slash {
		if first, rest, ok := screencheck.SplitSlashCommand(text); ok {
			if err := o.deps.Tmux.SendLiteral(ctx, id, first+" "); err != nil {
				return false, err
			}
			return true, o.deps.Tmux.Paste(ctx, id, rest)
		}
	}
	return false, o.deps.Tmux.Paste(ctx, id, text)
}

// logResendOutcome は Enter を送り直した操作の結末を 1 行残す。受理されたなら Info、されなかったなら Warn。
func (o *Operator) logResendOutcome(id string, resends int, elapsed time.Duration, accepted, failed bool) {
	switch {
	case accepted:
		o.deps.Logger.Info("Enter の送り直しで受理されました", "pane", id, "resends", resends, "elapsed", elapsed)
	case failed:
		o.deps.Logger.Warn("Enter の送り直しの途中で失敗しました", "pane", id, "resends", resends, "elapsed", elapsed)
	default:
		o.deps.Logger.Warn("Enter を送り直しても受理を確かめられませんでした", "pane", id, "resends", resends, "elapsed", elapsed)
	}
}

// acceptWindowAfterStart は dispatch が omp を起動した直後の、Enter の受理を待つ上限（Issue #103）。
// 画面に入力待ちが出てからも初期化が続き、高負荷だと accept_timeout より長引くことがあるため、
// 新しい設定は増やさず start_timeout まで延ばす（ただし accept_timeout より短くはしない）。
func (o *Operator) acceptWindowAfterStart() time.Duration {
	return max(o.deps.Cfg.AcceptTimeout, o.deps.Cfg.StartTimeout)
}

// acceptWindow は受理を待つ上限。ホストが高負荷（1 分の load average が CPU 数を超える）なら、起動直後と同じ長さまで延ばす
// （受理の表示もキーの処理も accept_timeout より遅れる。Issue #258）。
func (o *Operator) acceptWindow(ctx context.Context, base time.Duration) time.Duration {
	if snap, err := o.reg.Current(ctx); err == nil && snap.Host.CPUs > 0 && snap.Host.Load[0] > float64(snap.Host.CPUs) {
		return max(base, o.acceptWindowAfterStart())
	}
	return base
}

// closePasteMenu は、貼り付けの確認メニューが開いていれば閉じるキーを 1 回送り、閉じるまで deadline まで画面を取り直して待つ。
// 開いたまま Enter を送ると、メニューの選択になって依頼が送信されない（Issue #99）。
// メニューがなかった・閉じたら true。deadline までに閉じなければ false（Enter は送らない）。
// 閉じるキーはメニューが開いていると読めたときだけ送る（作業中のエージェントを Esc で中断しないため）。
// 画面が取れないときは開閉を判定できないので、取れるまで deadline まで待つ（高負荷の一時的な失敗で Enter を送らず終わらないように）。
// 最後まで取れなければ false。
func (o *Operator) closePasteMenu(ctx context.Context, id string, ad agent.Adapter, deadline time.Time) (bool, error) {
	pm, ok := ad.(agent.PasteMenu)
	if !ok {
		return true, nil
	}
	// open は (メニューが開いているか, 画面が読めたか)。
	open := func(ctx context.Context) (isOpen, known bool) {
		text, err := o.deps.Tmux.Capture(ctx, id, pane.CaptureLines)
		if err != nil {
			return false, false
		}
		return pm.PasteMenuOpen(agent.NewScreen(pane.SplitLines(text))), true
	}
	remaining := func() time.Duration { return max(deadline.Sub(o.deps.Clock.Now()), 0) }
	var isOpen bool
	known, err := o.waitFor(ctx, remaining(), pollStep, func(ctx context.Context) bool {
		var known bool
		isOpen, known = open(ctx)
		return known
	})
	if err != nil || !known || !isOpen {
		return known && !isOpen, err
	}
	if err := o.sendKeys(ctx, id, pm.PasteMenuClose().Name); err != nil {
		return false, err
	}
	return o.waitFor(ctx, remaining(), pollStep, func(ctx context.Context) bool {
		isOpen, known := open(ctx)
		return known && !isOpen
	})
}

// landed は、すでに作業中だったペインに貼った text が、入力欄から送信に移ったか。
// 普通の画面は、text の末尾が入力欄（画面の下側）から消えたこと。tern の画面は入力欄が見えないので、
// 会話の記録に since 以降の指示として text の末尾が書かれたことで確かめる（agent.Native）。
func (o *Operator) landed(ad agent.Adapter, rd pane.Reading, text string, since time.Time) bool {
	if rd.Native {
		nat, ok := ad.(agent.Native)
		return ok && nat.NativeDelivered(rd.PID, text, since)
	}
	return !screencheck.OnScreen(rd.Lines, text)
}
