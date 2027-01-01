package ops

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/render"
	"github.com/ousiassllc/swarm-console/internal/tasknote"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

type dispatchArgs struct {
	Session    *string                    `json:"session"`
	Pane       *string                    `json:"pane"`
	Agent      *string                    `json:"agent"`
	Cwd        *string                    `json:"cwd"`
	Title      *string                    `json:"title"`
	Command    *string                    `json:"command"`
	Task       *string                    `json:"task"`
	Profile    *string                    `json:"profile"`
	ExtraRules []string                   `json:"extra_rules"`
	Note       map[string]json.RawMessage `json:"note"`
	// Model・Thinking は shell のペインを起動するときの指定。nil（省略・null）は旗を付けない。
	Model    *string `json:"model"`
	Thinking *string `json:"thinking"`
}

type dispatchJSON struct {
	OK        bool   `json:"ok"`
	State     string `json:"state"`
	Accepted  *bool  `json:"accepted"` // 受理を確かめきれなかったとき null
	Started   bool   `json:"started"`
	Sent      string `json:"sent"`
	NoteSaved bool   `json:"note_saved"`
	// 以下は model・thinking を指定して shell から起動したときだけ出す。
	Model        string `json:"model,omitempty"`
	Thinking     string `json:"thinking,omitempty"`
	StartCommand string `json:"start_command,omitempty"`
}

func (e *env) dispatchTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "dispatch",
		Description: descDispatch,
		Scope:       toolkit.ScopeOps,
		Schema: toolkit.Object([]string{"pane", "agent", "task", "profile"}, toolkit.Props{
			"pane":        toolkit.StrProp("shell または idle のペイン。" + toolkit.PanePropDesc),
			"session":     toolkit.SessionProp(),
			"agent":       toolkit.EnumProp("エージェント", agent.Builtin()...),
			"cwd":         toolkit.StrProp("作業フォルダの絶対パス（shell のとき必須。idle では無視）"),
			"title":       toolkit.StrProp("タイトル（shell のとき必須。80 字まで、制御文字なし）"),
			"command":     toolkit.StrProp("1 行目のスラッシュコマンド（改行・制御文字不可）"),
			"task":        toolkit.StrProp("やることの本文"),
			"profile":     toolkit.StrProp("profiles.toml のプロファイル名。マージを頼むときだけ merge（共通の条件を付けない）。merge 以外で command が /merge-closeout だと merge_profile_required。pr-flow-merge は指定できない（invalid_args。dispatch_task の pr-flow が選ぶ）"),
			"extra_rules": toolkit.StrArrayProp("追加の条件（各 1 行）"),
			"note":        toolkit.ObjectProp("一緒に保存するメモ（note_set の set と同じ項目）"),
			"model":       toolkit.StrProp(modelPropDesc + "。shell のペインを起動するときだけ。idle などの起動済みペインに付けると start_options_not_applicable"),
			"thinking":    toolkit.StrProp(thinkingPropDesc + "。shell のペインを起動するときだけ"),
			// autoclose は持たない（手で流した dispatch のペインは自動クローズしない。渡されたら invalid_args。Issue #180 追加の決定 A）。
		}),
		Handler: e.dispatch,
	}
}

// dispatch は API 仕様 §5.6。何かを送る前に引数・指示文・メモ・cwd をすべて検証し、
// 1 つでも落ちたら何も送らず何も保存しない。メモは送信後（受理の成否によらず）に保存する（P-23）。
func (e *env) dispatch(ctx context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	// 手動の dispatch を呼べるクライアントは [ops] manual_dispatch_clients で限る（Issue #180 追加の決定 B。ボットは dispatch_task）。
	if !e.Cfg.Ops.ManualDispatchAllowed(c.Name) {
		return toolkit.Result{}, apperr.New(apperr.ManualDispatchForbidden, "use", "dispatch_task")
	}
	var a dispatchArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	in, err := e.checkDispatchArgs(&a)
	if err != nil {
		return toolkit.Result{}, err
	}
	ref, err := e.ResolvePane(ctx, c, a.Session, a.Pane)
	if err != nil {
		return toolkit.Result{}, err
	}
	in.Pos = ref.Pos
	text, err := render.Dispatch(in)
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	if err := e.Safety.CheckText(text); err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	opts, err := agent.NewStartOptions(*a.Agent, a.Model, a.Thinking)
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	args := pane.DispatchArgs{Agent: *a.Agent, Text: text, Start: opts}
	if args.Cwd, args.Title, err = e.dispatchTarget(ctx, ref, &a); err != nil {
		return toolkit.Result{}, err
	}
	// 予約中（dispatch_task の starting）・作業中のペインは、dispatch_task と共通のロックで断る（Issue #177）。
	release, err := e.Queue.Guard(ctx, ref)
	if err != nil {
		return toolkit.Result{}, err
	}
	args.BeforePaste = func() { e.Queue.BeforeDispatch(ref) } // 前の作業の置いた通知は、検証が通って貼る直前に出す
	res, err := e.Ops.Dispatch(ctx, ref, args)
	if err == nil && (res.Accepted || res.Unknown) {
		// 受理された（確かめきれないものを含む）ら、そのペインの前の依頼の自動クローズの対象を外す（手で流した作業は対象にしない）。
		// 予約を解く前に記録し、そのあいだに dispatch_task が同じペインを取る隙間を作らない。
		e.Queue.AcceptDispatch(ref)
	}
	release()
	if err != nil {
		return toolkit.Result{}, apperr.As(err)
	}
	out := dispatchJSON{OK: res.OK, State: string(res.State), Accepted: acceptedValue(res.Accepted, res.Unknown), Started: res.Started}
	if res.Accepted || res.Unknown {
		e.markAccepted(ctx, ref.ID, notes.AcceptedViaManual)
	}
	// 送信が行われたのは、指示文を実際に貼ったとき（Ops が事実で埋める）。
	// shell で起動に失敗したときは何も送っていない（指示文もメモも残さない）。
	if res.Sent {
		out.Sent, out.NoteSaved = text, e.saveNote(ctx, ref.ID, tasknote.WithStart(a.Note, opts))
		e.setNotify(ctx, ref.ID, "") // 手で流した作業は依頼につながらない。前の依頼の通知先を残さず、完了通知はデフォルトの送り先へ（Issue #195）
	}
	if res.StartCommand != "" {
		out.Model, out.Thinking, out.StartCommand = opts.Model, opts.Thinking, res.StartCommand
	}
	return toolkit.MarshalResult(out)
}

// checkDispatchArgs は、ペインを読む前にできる引数の検証（型・必須・プロファイル・1 行の項目・メモ）を行い、
// render.Dispatch の入力を返す。
func (e *env) checkDispatchArgs(a *dispatchArgs) (render.DispatchInput, error) {
	in := render.DispatchInput{
		Profiles: *e.Profiles, ReportDir: e.Cfg.ReportDir, ExtraRules: a.ExtraRules,
	}
	if _, err := toolkit.RequireStr(a.Pane, "pane"); err != nil {
		return in, err
	}
	if _, err := checkAgent(a.Agent); err != nil {
		return in, err
	}
	var err error
	if in.Task, err = toolkit.RequireStr(a.Task, "task"); err != nil {
		return in, err
	}
	if in.Profile, err = toolkit.RequireStr(a.Profile, "profile"); err != nil {
		return in, err
	}
	if _, ok := e.Profiles.Profiles[in.Profile]; !ok || in.Profile == config.PRFlowMergeProfile {
		return in, toolkit.InvalidArg("profile") // pr-flow-merge は dispatch_task の skill=pr-flow が --merge と正しい head で選ぶ profile。手で指定させない（Issue #224）
	}
	if a.Command != nil {
		if err := e.Safety.CheckLine(*a.Command, config.MaxTextRunes); err != nil {
			return in, toolkit.WithField(err, "command")
		}
		if in.Profile != config.MergeProfile && isMergeCommand(*a.Command) {
			return in, apperr.New(apperr.MergeProfileRequired, "field", "command")
		}
		in.Command = *a.Command
	}
	for _, r := range a.ExtraRules {
		if err := e.Safety.CheckLine(r, config.MaxTextRunes); err != nil {
			return in, toolkit.WithField(err, "extra_rules")
		}
	}
	if a.Note != nil {
		if err := notes.Check(a.Note, e.Detect); err != nil {
			return in, apperr.As(err)
		}
	}
	return in, nil
}

// mergeCommand はマージを頼むスラッシュコマンド（dotfiles 側の定義。Issue #175）。
const mergeCommand = "/merge-closeout"

// isMergeCommand は command を空白で区切ったトークンのどれかが /merge-closeout か。マージは profile=merge だけが頼める（自動では profile を切り替えない）。
// task・extra_rules の本文は見ない。
func isMergeCommand(command string) bool {
	return slices.Contains(strings.Fields(command), mergeCommand)
}

// dispatchTarget はペインの状態が shell のときだけ必要な cwd・title を検証して返す。
// idle のペインでは無視する。ほかの状態は Ops.Dispatch が invalid_state にする。
func (e *env) dispatchTarget(ctx context.Context, ref pane.Ref, a *dispatchArgs) (cwd, title string, err error) {
	snap, err := e.Registry.Current(ctx)
	if err != nil {
		return "", "", apperr.Wrap(apperr.Internal, err)
	}
	p, ok := snap.Find(ref.ID)
	if !ok || p.State != agent.StateShell {
		return "", "", nil
	}
	return e.checkStartTarget(a.Cwd, a.Title)
}

// markAccepted は受理したペインのメモに、投入の経路（accepted_via）を書く。失敗しても送信は済んでいるのでエラーにしない。
func (e *env) markAccepted(ctx context.Context, id, via string) {
	if err := e.Notes.MarkAccepted(ctx, id, via); err != nil {
		e.Logger.Warn("受理の経路（accepted_via）をメモに書けませんでした", "pane", id, "via", via, "code", toolkit.ErrorCode(err))
	}
}

// saveNote は送信後にメモを保存する。失敗しても送信は済んでいるのでエラーにせず false を返す。
func (e *env) saveNote(ctx context.Context, id string, note map[string]json.RawMessage) bool {
	if note == nil {
		return false
	}
	if _, err := e.Notes.Set(ctx, id, note); err != nil {
		e.Logger.Warn("dispatch 後のメモの保存に失敗しました", "pane", id, "code", toolkit.ErrorCode(err))
		return false
	}
	return true
}
