package ops

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/notes"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/ops/taskflag"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// dispatch_task の model・thinking の既定（omp のとき。Issue #177 決定事項 13）。
const (
	defaultTaskModel    = "anthropic/claude-sonnet-5-5"
	defaultTaskThinking = "high"
)

// 組み込みの profile 名（profiles.toml の必須の 3 つと、組み込みの merge）。
const (
	profileSweep       = "sweep"
	profileFix         = "fix"
	profileInvestigate = "investigate"
)

var (
	repoRE  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100}$`)
	baseRE  = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,99}$`)
	headRE  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	closeRE = regexp.MustCompile(`^#[0-9]+(?: +#[0-9]+)*$`)
)

const maxTaskIssues = 20

type taskArgs struct {
	Session  *string `json:"session"`
	Repo     *string `json:"repo"`
	Base     *string `json:"base"`
	Skill    *string `json:"skill"`
	Issues   []int   `json:"issues"`
	Comment  *string `json:"comment"`
	Agent    *string `json:"agent"`
	Cwd      *string `json:"cwd"`
	Title    *string `json:"title"`
	Model    *string `json:"model"`
	Thinking *string `json:"thinking"`
	Wait     *bool   `json:"wait"`
	PR       *int    `json:"pr"`
	Head     *string `json:"head"`
	Close    *string `json:"close"`
	Yes      *bool   `json:"yes"`
	// PRs は pr-batch の PR 番号（Issue #202。1〜20 個・重複なし）。
	PRs []int `json:"prs"`
	// Front は true なら順番待ちの先頭へ入れる（Issue #201。既定 false）。
	Front *bool `json:"front"`
	// PluginDir は Claude Code の plugin のフォルダの絶対パス（Issue #203。agent が claude のときだけ）。
	PluginDir *string `json:"plugin_dir"`
	// NotifyID は完了通知の送り先（notify_add の id）。省略・null・空はデフォルトの送り先（[webhook]）。Issue #195。
	NotifyID *string `json:"notify_id"`
	// AutoClose は完了したペインを自動で閉じるか（Issue #180 仕様 5）。省略・null は true。
	AutoClose *bool `json:"autoclose"`
}

// buildTaskEntry は dispatch_task の引数を全部検証し、キューに入れる依頼を組み立てる（送れない依頼を乗せない）。
// command・task・note・extra_rules は送り先のペインに依らない部分まで確定させる。ID・時刻・状態・ペインは Scheduler が付ける。
func (e *env) buildTaskEntry(a *taskArgs, session string) (queue.Entry, error) {
	var en queue.Entry
	en.Session = session
	en.NoAutoClose = a.AutoClose != nil && !*a.AutoClose
	var err error
	if en.Repo, err = toolkit.RequireStr(a.Repo, "repo"); err != nil {
		return en, err
	}
	if !repoRE.MatchString(en.Repo) {
		return en, toolkit.InvalidArg("repo")
	}
	if en.Skill, err = toolkit.RequireStr(a.Skill, "skill"); err != nil {
		return en, err
	}
	if en.Profile, err = profileForSkill(en.Skill); err != nil {
		return en, err
	}
	if _, ok := e.Profiles.Profiles[en.Profile]; !ok {
		return en, toolkit.InvalidArg("skill")
	}
	if en.Agent, err = checkAgent(a.Agent); err != nil {
		return en, err
	}
	if en.Base, err = optionalBase(a.Base); err != nil {
		return en, err
	}
	if taskflag.HasBase(deref(a.Comment)) {
		return en, toolkit.InvalidArg("comment")
	}
	en.Front = a.Front != nil && *a.Front
	slash, err := e.slashCommand(a, &en)
	if err != nil {
		return en, err
	}
	switch en.Skill {
	case skillMergeCloseout:
		err = e.buildMerge(a, &en, slash)
	case skillPRBatch:
		err = e.buildPRBatch(a, &en, slash)
	default:
		err = e.buildIssues(a, &en, slash)
	}
	if err != nil {
		return en, err
	}
	if err := e.checkTaskText(a, &en); err != nil {
		return en, err
	}
	return en, e.finishTaskEntry(a, &en)
}

func optionalBase(p *string) (string, error) {
	if p == nil || *p == "" {
		return "", nil
	}
	if !baseRE.MatchString(*p) {
		return "", toolkit.InvalidArg("base")
	}
	return *p, nil
}

// slashCommand は command の 1 行目のスキル名（/<skill>）を返す。plugin_dir があれば /<plugin.json の name>:<skill>（Issue #203）で、
// plugin_dir を検証して en.PluginDir（解決後の実パス）に入れる。plugin_dir は agent が claude のときだけ（ほかは invalid_args）。
// skill の検証と profile の対応は素の名前のまま（plugin の名前は command にだけ入る）。
func (e *env) slashCommand(a *taskArgs, en *queue.Entry) (string, error) {
	if a.PluginDir == nil {
		return "/" + en.Skill, nil
	}
	if en.Agent != "claude" {
		return "", toolkit.InvalidArg("plugin_dir")
	}
	dir, name, err := e.Safety.CheckPluginDir(*a.PluginDir)
	if err != nil {
		return "", apperr.As(err)
	}
	en.PluginDir = dir
	return "/" + name + ":" + en.Skill, nil
}

// checkTaskText は command と comment の各行を検証して extra_rules にする。
// command は /<skill>（plugin_dir があれば /<name>:<skill>。merge-closeout のとき /merge-closeout）から組むので、merge 以外の command に /merge-closeout が入ることはない。
func (e *env) checkTaskText(a *taskArgs, en *queue.Entry) error {
	if err := e.Safety.CheckLine(en.Command, config.MaxTextRunes); err != nil {
		return toolkit.WithField(err, "command")
	}
	if a.Comment == nil {
		return nil
	}
	en.Comment = *a.Comment
	for _, line := range strings.Split(en.Comment, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := e.Safety.CheckLine(line, config.MaxTextRunes); err != nil {
			return toolkit.WithField(err, "comment")
		}
		en.ExtraRules = append(en.ExtraRules, line)
	}
	return nil
}

// finishTaskEntry は title・cwd・model・thinking・メモを検証して埋める。
func (e *env) finishTaskEntry(a *taskArgs, en *queue.Entry) error {
	title := deref(a.Title)
	if a.Title == nil {
		title = defaultTaskTitle(en)
	}
	if title == "" || utf8.RuneCountInString(title) > config.MaxTitleRunes || e.Safety.CheckLine(title, config.MaxTitleRunes) != nil {
		return toolkit.InvalidArg("title")
	}
	en.Title = title
	cwd, err := toolkit.RequireStr(a.Cwd, "cwd")
	if err != nil {
		return err
	}
	if en.Cwd, err = e.Safety.CheckCWD(cwd); err != nil {
		return apperr.As(err)
	}
	if err := taskStartOptions(a, en); err != nil {
		return err
	}
	items := make([]string, 0, len(en.Issues)+len(en.PRs)+1)
	for _, n := range en.Issues {
		items = append(items, "#"+strconv.Itoa(n))
	}
	if en.PR != 0 {
		items = append(items, "PR #"+strconv.Itoa(en.PR))
	}
	for _, n := range en.PRs {
		items = append(items, "PR #"+strconv.Itoa(n))
	}
	repo, _ := json.Marshal(en.Repo) // string は失敗しない
	itemsJSON, _ := json.Marshal(items)
	en.Note = map[string]json.RawMessage{"repo": repo, "items": itemsJSON}
	if err := notes.Check(en.Note, e.Detect); err != nil {
		return apperr.As(err)
	}
	return nil
}

// defaultTaskTitle は {リポ名} {skill} {PR #n または #issues}。title の上限（config.MaxTitleRunes 字）に収まらなければ、
// 入らない後ろの Issue を「他 N 件」にまとめる。それでも収まらない（リポ名が長い）ときは上限で切る（渡していない title で断らない）。
func defaultTaskTitle(en *queue.Entry) string {
	_, name, _ := strings.Cut(en.Repo, "/")
	parts := []string{name, en.Skill}
	if en.PR != 0 {
		parts = append(parts, "PR #"+strconv.Itoa(en.PR))
	}
	head := len(parts)
	for _, n := range en.Issues {
		parts = append(parts, "#"+strconv.Itoa(n))
	}
	for _, n := range en.PRs {
		parts = append(parts, "PR #"+strconv.Itoa(n))
	}
	for k := len(parts); k >= head; k-- {
		title := strings.Join(parts[:k], " ")
		if k < len(parts) {
			title += " 他 " + strconv.Itoa(len(parts)-k) + " 件"
		}
		if utf8.RuneCountInString(title) <= config.MaxTitleRunes {
			return title
		}
	}
	r := []rune(strings.Join(parts[:head], " "))
	return strings.TrimSpace(string(r[:min(len(r), config.MaxTitleRunes)]))
}

// taskStartOptions は model・thinking を検証して en に入れる。omp のときだけ省略時の既定（anthropic/claude-sonnet-5-5・high）を使う
// （claude・codex には omp のモデル名も thinking（codex は不可）も合わないので、指定された分だけ渡す）。
func taskStartOptions(a *taskArgs, en *queue.Entry) error {
	model, thinking := a.Model, a.Thinking
	if en.Agent == "omp" {
		if model == nil {
			m := defaultTaskModel
			model = &m
		}
		if thinking == nil {
			t := defaultTaskThinking
			thinking = &t
		}
	}
	opts, err := agent.NewStartOptions(en.Agent, model, thinking)
	if err != nil {
		return apperr.As(err)
	}
	en.Model, en.Thinking = opts.Model, opts.Thinking
	return nil
}
