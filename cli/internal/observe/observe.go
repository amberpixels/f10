// Package observe turns what a hook sees (a Bash command and its output, a
// file written) into typed facts about a run. It only recognises; observers
// act on them: the badge settles what the model would otherwise report.
package observe

import (
	"context"
	"time"

	"github.com/amberpixels/f10/cli/internal/transcript"
)

// Meta is what every observation carries: the session it happened in, the
// directory it ran from, and when the hook saw it.
type Meta struct {
	Session string    `json:"session"`
	Cwd     string    `json:"cwd,omitempty"`
	At      time.Time `json:"at"`
	// Named is a file a shell command named rather than one Write saved: the
	// command may only have read it, so the hook drops it unless the run wrote it
	Named bool `json:"-"`
}

func (m *Meta) meta() *Meta { return m }

// An Observation is one fact. The set is closed: only this package's types
// satisfy it, so an observer's type switch can be exhaustive.
type Observation interface {
	Kind() string
	meta() *Meta
}

// Stamp fills an observation's Meta, which the From* readers leave empty.
func Stamp(o Observation, session, cwd string, at time.Time) {
	m := o.meta()
	m.Session, m.Cwd, m.At = session, cwd, at
}

// MetaOf reads an observation's Meta.
func MetaOf(o Observation) Meta { return *o.meta() }

// PathOf is the artifact file an observation names, "" for one naming none.
func PathOf(o Observation) string {
	switch o := o.(type) {
	case *PlanWritten:
		return o.Path
	case *SpikeWritten:
		return o.Path
	case *FindingsWritten:
		return o.Path
	case *VerdictWritten:
		return o.Path
	}

	return ""
}

// An Observer receives observations, one at a time, in the order a hook saw
// them. An error is the observer's own; the hook carries on.
type Observer interface {
	Observe(ctx context.Context, o Observation) error
}

// IssueCreated is a tracker issue opened with `gh issue create` or
// `glab issue create`, seen by the url it printed, or with `f10 task create`,
// seen by the id it printed.
type IssueCreated struct {
	Meta

	Host string `json:"host"` // gh, glab or f10
	URL  string `json:"url,omitempty"`
	ID   string `json:"id,omitempty"`
}

// TaskRead is `f10 task read` printing a task, seen by its `# <id>:` line.
type TaskRead struct {
	Meta

	ID string `json:"id"`
	// Untitled is a read whose text names no id, as a driver's may: ID is
	// then the reference as typed, "" for the branch's task.
	Untitled bool `json:"untitled,omitempty"`
}

// PRCreated is a PR or MR opened with `gh pr create` or `glab mr create`.
type PRCreated struct {
	Meta

	Host string `json:"host"`
	URL  string `json:"url"`
}

// Committed is a `git commit` that made a commit, seen by its
// `[branch sha] subject` line, or by HEAD's reflog when the output was cut.
type Committed struct {
	Meta

	Branch  string `json:"branch"`
	SHA     string `json:"sha"` // abbreviated, as git printed it
	Subject string `json:"subject"`
}

// Pushed is a `git push` that moved at least one ref, seen by its ref lines,
// or by the remote-tracking ref when the push was quiet.
type Pushed struct {
	Meta

	Remote string   `json:"remote,omitempty"` // the `To <remote>` line
	Refs   []string `json:"refs"`             // each `src -> dst` as printed
	SHA    string   `json:"sha,omitempty"`    // what the first ref now names, if read
}

// StepStarted is `f10 project load` loading steps: ship loads each
// pipeline step right before it runs, so one step named is that step
// starting. No steps is a load for a pipeline with no step to name.
type StepStarted struct {
	Meta

	Steps []string `json:"steps"`
}

// PlanWritten is a plan file saved under the storage root's plans/.
type PlanWritten struct {
	Meta

	Path string `json:"path"`
	Task string `json:"task"`
}

// SpikeWritten is a spike report saved under the storage root's spikes/.
type SpikeWritten struct {
	Meta

	Path string `json:"path"`
	Task string `json:"task"`
}

// FindingsWritten is a review's findings file saved under the storage root's
// reviews/<task>/.
type FindingsWritten struct {
	Meta

	Path  string `json:"path"`
	Task  string `json:"task"`
	Round string `json:"round"`
}

// VerdictWritten is a judge's verdict file saved under the storage root's
// verdicts/<key>/, key the task id or, for an idea, a slug.
type VerdictWritten struct {
	Meta

	Path string `json:"path"`
	Key  string `json:"key"`
	N    string `json:"n"`
}

func (*IssueCreated) Kind() string    { return "issue_created" }
func (*PRCreated) Kind() string       { return "pr_created" }
func (*TaskRead) Kind() string        { return "task_read" }
func (*Committed) Kind() string       { return "committed" }
func (*Pushed) Kind() string          { return "pushed" }
func (*StepStarted) Kind() string     { return "step_started" }
func (*PlanWritten) Kind() string     { return "plan_written" }
func (*SpikeWritten) Kind() string    { return "spike_written" }
func (*FindingsWritten) Kind() string { return "findings_written" }
func (*VerdictWritten) Kind() string  { return "verdict_written" }

// SkillStarted is an f10 skill starting: typed, which Claude Code expands,
// or called by the model through the Skill tool.
type SkillStarted struct {
	Meta
	RunContext

	Skill string `json:"skill"`
	Args  string `json:"args,omitempty"`
}

// RunContext is what a run ran on: the f10 binary, the model, and the agent
// kind and profile f10 started it with; empty where the hook could not tell.
type RunContext struct {
	F10Version    string `json:"f10_version,omitempty"`
	Model         string `json:"model,omitempty"`
	Agent         string `json:"agent,omitempty"`
	ProfileKind   string `json:"profile_kind,omitempty"`
	ProfileModel  string `json:"profile_model,omitempty"`
	ProfileEffort string `json:"profile_effort,omitempty"`
}

// TurnUsed is the tokens one turn spent in a session with a run, read from
// its transcript since the previous turn.
type TurnUsed struct {
	Meta

	Task  string           `json:"task,omitempty"`
	Usage transcript.Usage `json:"usage"`
}

// SessionStopped is a turn ending with a run in the session, at the phase,
// status and leaf its state held before the Stop backstop ran. Backstop says
// the backstop then promoted it to done.
type SessionStopped struct {
	Meta
	RunContext

	Task     string `json:"task,omitempty"`
	Phase    string `json:"phase"`
	Status   string `json:"status"`
	Leaf     string `json:"leaf,omitempty"`
	Backstop bool   `json:"backstop,omitempty"`
}

// PlanArchived is a plan moved into the storage root's plans/archive/, the
// plan step's way of superseding it.
type PlanArchived struct {
	Meta

	From string `json:"from"`
	To   string `json:"to"`
	Task string `json:"task"`
}

func (*SkillStarted) Kind() string   { return "skill_started" }
func (*SessionStopped) Kind() string { return "session_stopped" }
func (*PlanArchived) Kind() string   { return "plan_archived" }
func (*TurnUsed) Kind() string       { return "turn_used" }

// Wait reasons. WaitTurn is a turn that ended with no answer yet, and
// WaitFailed one that ended on an API error, which fires StopFailure in
// place of Stop. The other two are an open question and a permission dialog.
const (
	WaitTurn       = "turn"
	WaitFailed     = "failed"
	WaitQuestion   = "question"
	WaitPermission = "permission"
)

// TurnEnded reports a wait reason opened by a turn's end, normal or on an
// API error, as opposed to a dialog.
func TurnEnded(reason string) bool { return reason == WaitTurn || reason == WaitFailed }

// WaitStarted is a run starting to wait on the user. Tool names the tool a
// question or permission dialog belongs to.
type WaitStarted struct {
	Meta

	Reason string `json:"reason"`
	Tool   string `json:"tool,omitempty"`
}

// WaitEnded is that wait over, By the hook event that ended it.
type WaitEnded struct {
	Meta

	Reason string `json:"reason"`
	Tool   string `json:"tool,omitempty"`
	By     string `json:"by"`
}

func (*WaitStarted) Kind() string { return "wait_started" }
func (*WaitEnded) Kind() string   { return "wait_ended" }
