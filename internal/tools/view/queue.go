package view

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/auth"
	"github.com/ousiassllc/swarm-console/internal/queue"
	"github.com/ousiassllc/swarm-console/internal/tools/toolkit"
)

// queueItemJSON は queue_list の 1 件。comment 全文は出さない（queue_get だけ）。
type queueItemJSON struct {
	QueueID  string `json:"queue_id"`
	Position int    `json:"position,omitempty"` // 順番（waiting・starting を作った順に 1 から。failed は付かない）
	QueuedAt string `json:"queued_at"`
	Repo     string `json:"repo"`
	Skill    string `json:"skill"`
	Issues   []int  `json:"issues,omitempty"`
	PR       int    `json:"pr,omitempty"`
	PRs      []int  `json:"prs,omitempty"` // pr-batch の PR 番号
	Head     string `json:"head,omitempty"`
	Title    string `json:"title"`
	State    string `json:"state"`
	// HeldBy は waiting のスイープ系の依頼を止めている、同じ repo の先のスイープ系の依頼の queue_id（止められていなければ付かない）。
	HeldBy string `json:"held_by,omitempty"`
	// Note は dispatch_task に note を渡した依頼だけ（受理したペインのメモに書く項目）。
	Note map[string]json.RawMessage `json:"note,omitempty"`
}

// acceptedItemJSON は note を渡して受理され、作業中の 1 件（queue_list の accepted）。受理後の記録にある項目だけを持つ。
type acceptedItemJSON struct {
	QueueID  string                     `json:"queue_id"`
	QueuedAt string                     `json:"queued_at"`
	Repo     string                     `json:"repo"`
	Skill    string                     `json:"skill"`
	Issues   []int                      `json:"issues,omitempty"`
	PR       int                        `json:"pr,omitempty"`
	PRs      []int                      `json:"prs,omitempty"`
	Head     string                     `json:"head,omitempty"`
	Title    string                     `json:"title"`
	State    string                     `json:"state"`
	Pane     string                     `json:"pane"`
	Note     map[string]json.RawMessage `json:"note"`
}

// acceptedGetJSON は queue_get の受理済みの 1 件。
type acceptedGetJSON struct {
	acceptedItemJSON
	Session string `json:"session"`
}

func acceptedOf(a *queue.Accepted) acceptedItemJSON {
	return acceptedItemJSON{
		QueueID: a.QueueID, QueuedAt: a.QueuedAt.Format(time.RFC3339), Repo: a.Repo, Skill: a.Skill,
		Issues: a.Issues, PR: a.PR, PRs: a.PRs, Head: a.Head, Title: a.Title, State: string(agent.StateWorking), Pane: a.Pane, Note: a.Note,
	}
}

func itemOf(l *queue.Listed) queueItemJSON {
	out := queueItemJSON{
		QueueID: l.ID, Position: l.Position, QueuedAt: l.QueuedAt.Format(time.RFC3339), Repo: l.Repo, Skill: l.Skill,
		Issues: l.Issues, PR: l.PR, PRs: l.PRs, Head: l.Head, Title: l.Title, State: string(l.State), HeldBy: l.HeldBy,
	}
	if l.NoteGiven {
		out.Note = l.Note
	}
	return out
}

type queueListJSON struct {
	Queue    []queueItemJSON    `json:"queue"`
	Accepted []acceptedItemJSON `json:"accepted,omitempty"`
}

func (e *env) queueListTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "queue_list",
		Description: descQueueList,
		Scope:       toolkit.ScopeReport,
		Schema:      toolkit.Object(nil, toolkit.Props{}),
		Handler:     e.queueList,
	}
}

func (e *env) queueList(_ context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	if err := toolkit.DecodeArgs(raw, &struct{}{}); err != nil {
		return toolkit.Result{}, err
	}
	out := queueListJSON{Queue: []queueItemJSON{}}
	listed, accepted := e.Queue.ListWithAccepted(e.SessionVisible(c))
	for _, l := range listed {
		out.Queue = append(out.Queue, itemOf(&l))
	}
	for _, a := range accepted {
		out.Accepted = append(out.Accepted, acceptedOf(&a))
	}
	return toolkit.MarshalResult(out)
}

// queueGetJSON は queue_get の 1 件。一覧の項目に、comment 全文と送る内容（command・task・agent・cwd・model・thinking）を足す。
type queueGetJSON struct {
	queueItemJSON
	Session  string `json:"session"`
	Base     string `json:"base,omitempty"`
	Comment  string `json:"comment,omitempty"`
	Agent    string `json:"agent"`
	Cwd      string `json:"cwd"`
	Model    string `json:"model,omitempty"`
	Thinking string `json:"thinking,omitempty"`
	Profile  string `json:"profile"`
	Command  string `json:"command,omitempty"`
	Task     string `json:"task"`
	Pane     string `json:"pane,omitempty"` // starting のとき予約中のペイン。failed は送ろうとしたペイン
	FailedAt string `json:"failed_at,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type queueGetArgs struct {
	QueueID *string `json:"queue_id"`
}

func (e *env) queueGetTool() toolkit.Tool {
	return toolkit.Tool{
		Name:        "queue_get",
		Description: descQueueGet,
		Scope:       toolkit.ScopeReport,
		Schema:      toolkit.Object([]string{"queue_id"}, toolkit.Props{"queue_id": toolkit.StrProp("dispatch_task が返した queue_id（q_ ＋ 32 桁の小文字 hex）")}),
		Handler:     e.queueGet,
	}
}

func (e *env) queueGet(_ context.Context, c auth.Client, raw json.RawMessage) (toolkit.Result, error) {
	var a queueGetArgs
	if err := toolkit.DecodeArgs(raw, &a); err != nil {
		return toolkit.Result{}, err
	}
	id, err := toolkit.RequireStr(a.QueueID, "queue_id")
	if err != nil {
		return toolkit.Result{}, err
	}
	if !queue.ValidID(id) {
		return toolkit.Result{}, toolkit.InvalidArg("queue_id")
	}
	// 依頼は entries → 受理済みの順にしか移らないので、この順で引けば取りこぼさない
	l, err := e.Queue.Get(id, e.SessionVisible(c))
	if err != nil {
		if a, ok := e.Queue.GetAccepted(id, e.SessionVisible(c)); ok {
			return toolkit.MarshalResult(acceptedGetJSON{acceptedItemJSON: acceptedOf(&a), Session: a.Session})
		}
		return toolkit.Result{}, err
	}
	out := queueGetJSON{
		queueItemJSON: itemOf(&l), Session: l.Session, Base: l.Base, Comment: l.Comment, Agent: l.Agent, Cwd: l.Cwd,
		Model: l.Model, Thinking: l.Thinking, Profile: l.Profile, Command: l.Command, Task: l.Task, Pane: l.PanePos, Reason: l.Reason,
	}
	if l.FailedAt != nil {
		out.FailedAt = l.FailedAt.Format(time.RFC3339)
	}
	return toolkit.MarshalResult(out)
}
