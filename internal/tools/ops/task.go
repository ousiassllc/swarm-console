package ops

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/session"
	"github.com/ousiassllc/swarm-console/internal/tasknote"
	"github.com/ousiassllc/swarm-console/internal/tools/ops/taskskill"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// taskJSON は dispatch_task の応答。順番待ちに入れたときは queue_id・state: waiting・position だけ。
// 空きペインへ流したときは、dispatch と同じ項目（state はペインの状態）に queue_id と pane を足す。
// 受理されなかった・送れなかったときは state: failed（queue_id は failed として残る）。
// Enter を送ったが受理を確かめきれなかったときは accepted: null（state はペインの状態。作業中なら受理と同じく扱い、画面が読めなければ starting のまま持って、読めたら確かめ直す。Issue #258）。
// ただし待ちの終わりに idle で会話の記録にも無ければ、受理されなかったものとして扱う（閉じて再送し、駄目なら failed）。
type taskJSON struct {
	OK        bool            `json:"ok"`
	QueueID   string          `json:"queue_id"`
	State     string          `json:"state"`
	Position  int             `json:"position,omitempty"`
	Pane      string          `json:"pane,omitempty"`
	Accepted  json.RawMessage `json:"accepted,omitempty"` // true・false・null（確かめきれない）
	Started   *bool           `json:"started,omitempty"`
	Sent      string          `json:"sent,omitempty"`
	NoteSaved *bool           `json:"note_saved,omitempty"`
	// 以下は shell から model・thinking を指定して起動したときだけ出す（dispatch と同じ）。
	Model        string `json:"model,omitempty"`
	Thinking     string `json:"thinking,omitempty"`
	StartCommand string `json:"start_command,omitempty"`
}

func (e *env) dispatchTaskTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "dispatch_task",
		Description: descDispatchTask,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"repo", "skill", "agent", "cwd"}, toolkit.Props{
			"session":    toolkit.SessionProp(),
			"repo":       toolkit.StrProp("リポジトリ（owner/name）"),
			"base":       toolkit.StrProp("ベースブランチ（任意。command に --base <base> として付く。merge-closeout・pr-flow・impl・resolve-conflicts には付けない（invalid_args））"),
			"skill":      toolkit.EnumProp("使うスキル（受け付ける名前の全部が enum に並ぶ。これ以外は invalid_args）。pr-merge・merge-chain は受け付けない。issue-sweep・refine-sweep は同じ repo では 1 本ずつ流す（先のスイープが作業中のあいだは順番待ちに残る）", taskskill.Names()...),
			"issues":     map[string]any{"type": "array", "description": "対応する Issue 番号の配列（merge-closeout・pr-batch・merge-sweep・pr-flow・impl・resolve-conflicts 以外。issue-sweep は 1 件以上。bug-fix-wt は comment に直す内容があれば省略できる。refine-sweep は省略＝リポジトリ全体）", "items": map[string]any{"type": "integer", "minimum": 1}},
			"prs":        map[string]any{"type": "array", "description": "PR 番号の配列（pr-batch・merge-sweep のとき必須。1〜20 個・重複なし）。pr-batch の command は /pr-batch #<pr>… に、comment の先頭に並べた --review <fix|ai>・--max-fix <N> と base の --base <base> が付く。merge-sweep の command は /merge-sweep #<pr>… に base の --base <base> が付く（複数の PR を 1 本の統合 PR にまとめる。ベースへはマージしない）", "items": map[string]any{"type": "integer", "minimum": 1}},
			"comment":    toolkit.StrProp("そのほかのコメント。そのまま末尾の追加条件（1 行ごとに 1 条件）になる。bug-fix-wt で issues を省略するときは直す内容を、impl は実装する内容をここに書く（必須。本文は command には入らない。impl は旗だけでは invalid_args）。先頭に並べた値なしのフラグ（--single-pr など。8 個まで）は command にも付く。resolve-conflicts は comment のフラグを command に写さない。pr-flow は 1 行目が旗 --fix・--post-comments・--merge（--head <sha> も可）だけでできているときだけ旗を command に写し、--merge があるときだけ通常マージを許す（旗のあとに文が続く 1 行目・2 行目以降は旗として読まない）。--base（--base=）はどこに書いても invalid_args（base 引数を使う）。wait の判定には使わない"),
			"agent":      toolkit.EnumProp("エージェント", agent.Builtin()...),
			"cwd":        toolkit.StrProp("作業フォルダの絶対パス（必須。リポジトリ直下。許可されたフォルダの下の既存ディレクトリ。worktree はサーバーでは作らない。idle のペインは、いまの作業フォルダがこれと同じときだけ使う）"),
			"title":      toolkit.StrProp("タイトル（80 字まで、制御文字なし）。省略すると {リポ名} {skill} {PR #n または #issues}"),
			"model":      toolkit.StrProp(modelPropDesc + "。omp は省略すると自身の既定設定（~/.omp/agent/config.yml）を使う"),
			"thinking":   toolkit.StrProp(thinkingPropDesc + "。omp は省略すると自身の既定設定（~/.omp/agent/config.yml）を使う"),
			"wait":       toolkit.BoolProp("空きペインが無いとき、true（既定）なら順番待ちに入れる。false ならすぐ no_free_pane（キューに残さない）"),
			"front":      toolkit.BoolProp(frontPropDesc),
			"plugin_dir": toolkit.StrProp(pluginDirPropDesc),
			"pr":         map[string]any{"type": "integer", "description": "PR 番号（merge-closeout・pr-flow・resolve-conflicts のとき必須。pr-flow・resolve-conflicts は PR 1 本だけ）", "minimum": 1},
			"head":       toolkit.StrProp("PR の head の 40 桁の完全 SHA（小文字。merge-closeout と、pr-flow の --merge のとき必須。pr-flow は --merge が無くても付ければ --head で渡す。短い SHA はエラー）"),
			"close":      toolkit.StrProp("close する Issue 番号（文字列だけ。例 \"#120 #121\"。merge-closeout のとき任意。省略・空文字は 1 件も close しない）"),
			"yes":        toolkit.BoolProp("true なら command に --yes を付ける（merge-closeout のとき任意）"),
			"autoclose":  toolkit.BoolProp(autoclosePropDesc),
			"notify_id":  toolkit.StrProp("完了通知の送り先（notify_add の id）。指すと、この依頼の通知（queue.started・queue.failed・pane.idle_report）はその送り先だけに届き、デフォルトの [webhook] には送らない。省略・null・空は、呼び出しのトークンに決めた通知先（サーバーの CLI の token add --notify-id・token set-notify）、それも無ければ [webhook]。指定した id がマスターに無ければ not_found（トークンの通知先がマスターから消えていたら断らず [webhook]）"),
			"note":       toolkit.ObjectProp(notePropDesc),
		}),
		Handler: e.dispatchTask,
	}
}

// dispatchTask は Issue #177 の dispatch_task。引数・指示文・cwd をすべて検証してから Scheduler に渡す（送れない依頼を乗せない）。
// 空きがあれば予約して送り（送信はロックの外）、無ければ順番待ちに入れる。
func (e *env) dispatchTask(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a taskArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	sess, err := session.Pick(e.Allowed(c), e.Cfg.Sessions, a.Session)
	if err != nil {
		return toolkit.Result{}, err
	}
	entry, err := e.buildTaskEntry(&a, sess)
	if err != nil {
		return toolkit.Result{}, err
	}
	if entry.NotifyID, err = e.taskNotify(ctx, c, a.NotifyID); err != nil {
		return toolkit.Result{}, err
	}
	if _, err := e.renderEntry(&entry, "T1"); err != nil { // 指示文を組めること（8000 字・制御文字）を、キューに入れる前に確かめる
		return toolkit.Result{}, err
	}
	sub, err := e.Queue.Submit(ctx, entry, a.Wait == nil || *a.Wait)
	if err != nil {
		return toolkit.Result{}, err
	}
	if sub.Claim == nil {
		return toolkit.MarshalResult(taskJSON{OK: true, QueueID: sub.Entry.ID, State: string(queue.StateWaiting), Position: sub.Position})
	}
	var sent sentTask
	accepted, err := e.Queue.Run(ctx, *sub.Claim, func(ctx context.Context, cl queue.Claim) (bool, error) {
		var err error
		sent, err = e.sendTask(ctx, cl)
		return sent.outcome(err)
	}, queue.ClosePane(e.Ops))
	if err != nil {
		return toolkit.Result{}, withQueueID(err, sub.Entry.ID)
	}
	return toolkit.MarshalResult(sent.json(sub.Entry.ID, sub.Claim.Ref.Pos, accepted))
}

// withQueueID は err の details に queue_id を足す（failed になった依頼を後から queue_get で見られるように）。
func withQueueID(err error, id string) error {
	ae := apperr.As(err)
	if ae.Details == nil {
		ae.Details = map[string]any{}
	}
	ae.Details["queue_id"] = id
	return ae
}

// renderEntry は en の指示文を pos のペイン向けに組み立てて検証する（既存の dispatch と同じ render.Dispatch・CheckText）。
func (e *env) renderEntry(en *queue.Entry, pos string) (string, error) {
	text, err := render.Dispatch(render.DispatchInput{
		Command: en.Command, Task: en.Task, Profile: en.Profile, ExtraRules: en.ExtraRules,
		Profiles: *e.Profiles, ReportDir: e.Cfg.ReportDir, Pos: pos,
	})
	if err != nil {
		return "", apperr.As(err)
	}
	if err := e.Safety.CheckText(text); err != nil {
		return "", apperr.As(err)
	}
	return text, nil
}

// TaskSender は順番待ちの自動消化（autorun.Runner）が使う、予約済みの 1 件を送る処理。dispatch_task の直接の送信と同じ sendTask を使う。
func TaskSender(e *toolkit.Env) queue.SendFunc {
	h := &env{e}
	return func(ctx context.Context, cl queue.Claim) (bool, error) {
		sent, err := h.sendTask(ctx, cl)
		return sent.outcome(err)
	}
}

// sentTask は 1 回送った結果。
type sentTask struct {
	res       pane.DispatchResult
	text      string
	noteSaved bool
	opts      agent.StartOptions
}

// sendTask は予約済みの 1 件を、既存の dispatch と同じ経路（Ops.Dispatch）で送る。ロックは持たない。
// shell のペインへは cwd・title・model・thinking・plugin_dir で起動してから送り、idle のペインへはそのまま送る
// （起動済みのペインに起動時の指定は効かないので、idle には model・thinking・plugin_dir を渡さない。plugin_dir のある依頼が idle を使えるのは同じ plugin_dir で起動したペインだけ）。
// メモは送信後に保存する（P-23。既存の dispatch と同じ）。
func (e *env) sendTask(ctx context.Context, cl queue.Claim) (sentTask, error) {
	var out sentTask
	en := &cl.Entry
	text, err := e.renderEntry(en, cl.Ref.Pos)
	if err != nil {
		return out, err
	}
	out.text = text
	args := pane.DispatchArgs{
		Agent: en.Agent, Text: text, Cwd: en.Cwd, Title: en.Title,
		DiscardUndelivered: en.Resends >= queue.MaxResends, // 再送の回。送れなければ入力欄に残さない
		Confirm:            cl.Confirm,
	}
	if cl.PaneState == agent.StateShell && !cl.Confirm {
		args.Start = agent.StartOptions{Model: en.Model, Thinking: en.Thinking}
		if en.PluginDir != "" { // 順番待ちのあいだに差し替わっていないこと（受付のときと同じ検証）を、起動の直前にもう一度確かめ、解決し直した実パスで起動する
			if args.Start.PluginDir, _, err = e.Safety.CheckPluginDir(en.PluginDir); err != nil {
				return out, apperr.As(err)
			}
		}
	}
	out.opts = args.Start
	if out.res, err = e.Ops.Dispatch(ctx, cl.Ref, args); err != nil {
		return out, apperr.As(err)
	}
	if out.res.Sent {
		out.noteSaved = e.saveNote(ctx, cl.Ref.ID, tasknote.WithStart(en.Note, args.Start))
		e.setNotify(ctx, cl.Ref.ID, en.NotifyID)
	}
	if out.res.Unconfirmed() {
		e.Logger.Warn("受理を確かめきれませんでした。失敗とは扱いません", "queue_id", en.ID, "pane", cl.Ref.Pos)
	}
	if out.res.Proceeds() {
		e.markAccepted(ctx, cl.Ref.ID, notes.AcceptedViaTask)
	}
	return out, nil
}

// outcome は sendTask の結果を queue.SendFunc の返り値にする。画面が読めず決められないものは ErrUnconfirmed（あとで確かめ直す）。
func (s *sentTask) outcome(err error) (bool, error) {
	if err == nil && s.res.Undecided() {
		err = queue.ErrUnconfirmed
	}
	return s.res.Proceeds(), err
}

func (s *sentTask) json(id, pos string, accepted bool) taskJSON {
	state := string(s.res.State)
	if !accepted {
		state = string(queue.StateFailed)
	}
	value := json.RawMessage("null")
	if !s.res.Unconfirmed() {
		value = strconv.AppendBool(nil, accepted)
	}
	out := taskJSON{OK: s.res.OK, QueueID: id, State: state, Pane: pos, Accepted: value, Started: &s.res.Started}
	if s.res.Sent {
		out.Sent, out.NoteSaved = s.text, &s.noteSaved
	}
	if s.res.StartCommand != "" {
		out.Model, out.Thinking, out.StartCommand = s.opts.Model, s.opts.Thinking, s.res.StartCommand
	}
	return out
}
