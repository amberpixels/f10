package launch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// PromptAgentAs prompts the task's agent in the worktree at path, falling
// back to the bare name an agent started before the path hash still answers
// to, and names the agent that took the text. A draft in the input box holds
// the prompt back with a DraftError, since Enter would submit both.
func PromptAgentAs(ctx context.Context, path, id, suffix, text string) (string, error) {
	agent := agents.Agents(path)

	return named(ctx, agent, path, id, suffix, true, func(name string) error {
		return promptClear(ctx, agent, name, text)
	})
}

// named runs try under each name the task's agent may answer to, and
// returns the last one tried: the hashed name, the bare one, then whatever
// adopt found for an agent the host left unnamed. send says try sends to
// the agent, which is when adopt may wait for it and rename it.
func named(
	ctx context.Context, b agentctl.Backend, path, id, suffix string, send bool, try func(name string) error,
) (string, error) {
	name := agentctl.AgentName(id, suffix, path)

	err := try(name)
	if errors.Is(err, agentctl.ErrAgentNotFound) {
		name = agentctl.BareAgentName(id, suffix)
		err = try(name)
	}

	if !errors.Is(err, agentctl.ErrAgentNotFound) {
		return name, err
	}

	target, err := adopt(ctx, b, path, agentctl.AgentName(id, suffix, path), send, err)
	if err != nil {
		return name, err
	}

	return target, try(target)
}

// adopt finds the one unnamed agent in the workspace on path, and returns
// what it answers to: a host can drop an agent's name when its blocked
// state is released. For a send it gives the agent name back, after sitting
// out the moment a release leaves the workspace listing no agent at all. A
// read gets the agent's slot and renames nothing. Anything else returns
// notFound, saying what it saw.
func adopt(ctx context.Context, b agentctl.Backend, path, name string, send bool, notFound error) (string, error) {
	l, lists := b.(agentctl.Lister)
	r, renames := b.(agentctl.Renamer)

	if !lists || !renames {
		return "", notFound
	}

	wss, err := b.Workspaces(ctx)
	if err != nil {
		return "", notFound
	}

	ws := worktree.WorkspaceAt(wss, path)
	if ws == nil {
		return "", notFound
	}

	var here []agentctl.AgentInfo

	inWorkspace := func(list []agentctl.AgentInfo) bool {
		here = here[:0]

		for _, a := range list {
			if a.Workspace == ws.ID {
				here = append(here, a)
			}
		}

		return len(here) > 0
	}

	if send {
		_, _, err = agents.Listed(ctx, l, inWorkspace)
	} else {
		var list []agentctl.AgentInfo

		list, err = l.Agents(ctx)
		inWorkspace(list)
	}

	if err != nil {
		return "", notFound
	}

	var unnamed, others []string

	for _, a := range here {
		if agents.Unnamed(a) {
			unnamed = append(unnamed, a.Slot)
		} else {
			others = append(others, a.Name)
		}
	}

	label := cmp.Or(ws.Label, ws.ID)

	switch {
	case len(unnamed) == 1 && !send:
		return unnamed[0], nil
	case len(unnamed) == 1:
		if err := r.RenameAgent(ctx, unnamed[0], name); err != nil {
			return "", fmt.Errorf("%w; naming the agent in %s %s: %w", notFound, unnamed[0], name, err)
		}

		return name, nil
	case len(unnamed) > 1:
		return "", fmt.Errorf("%w; workspace %s holds %d agents with no name (%s): name one %s",
			notFound, label, len(unnamed), strings.Join(unnamed, ", "), name)
	case len(others) > 0:
		return "", fmt.Errorf("%w; workspace %s holds only %s", notFound, label, strings.Join(others, ", "))
	}

	return "", fmt.Errorf("%w; workspace %s holds no agent", notFound, label)
}

func promptClear(ctx context.Context, agent agentctl.Backend, name, text string) error {
	if err := checkDraft(ctx, agent, name); err != nil {
		return err
	}

	return agent.Prompt(ctx, name, text)
}

// Prompt is what an agent that waits for a person is told: a discussion,
// or a picked-up PR, which is never shipped unread. A task run through its
// flow is prompted by its drive, one skill at a time.
func Prompt(
	ed edition.Edition,
	mode, id string,
	dep *Dependency,
	plan string,
	pick *hostops.Pickup,
	note string,
	closed ...Closed,
) string {
	switch {
	case pick != nil && mode == ModePlan:
		return Driven(nextaction.Plan.For(ed, id) + " continue PR " + pick.URL + ": its diff is the starting point")
	case pick != nil:
		return pickupPrompt(ed, id, plan, pick, note)
	}

	return discussPrompt(ed, id, dep, plan, note, closed)
}

// discussPrompt fetches the task and stops. It carries no driven marker:
// the user talks to this agent in its pane, and its questions belong there.
// `f10 task read` brings comments and images, so the prompt names neither.
func discussPrompt(ed edition.Edition, id string, dep *Dependency, plan, note string, closed []Closed) string {
	p := fmt.Sprintf("Run `"+ed.CLI()+" task read %s` and summarise what it asks in a few lines.", id)

	if plan != "" {
		p += " A plan for it is saved at " + plan + "; read it too."
	}

	if dep != nil {
		p += " For context: " + DependencyClause(id, dep) + "."
	}

	return p + closedClauses(ed, closed) + noteClause(note) + waitClause
}

const waitClause = " Then stop and wait."

// WithMerged tells a discussion's agent the task's own PR already merged, so
// what it discusses is a follow-up to shipped work, not the task as written.
func WithMerged(prompt, url string) string {
	clause := " Its PR " + url + " already merged: say so in the summary, and treat this as a follow-up to that work."

	if rest, ok := strings.CutSuffix(prompt, waitClause); ok {
		return rest + clause + waitClause
	}

	return prompt + clause
}

// A Discussion is what a discussion of a parent or of several tasks
// covers; a lone task with no subtasks has none.
type Discussion struct {
	Tasks   []string // every id, the worktree's first
	Parents []string // the ids among them with subtasks
	Closed  []Closed // the ids among them the tracker closed
}

// DiscussionPrompt reads every task, shows how they relate and what the
// drive would propose, then waits. Its outcome is a start command, whose
// first group continues in this worktree.
func DiscussionPrompt(ed edition.Edition, d Discussion, note string) string {
	reads := make([]string, len(d.Tasks))
	for i, id := range d.Tasks {
		reads[i] = "`" + ed.CLI() + " task read " + id + "`"
	}

	var p strings.Builder

	p.WriteString("Run " + textx.JoinAnd(reads) + " and summarise what each asks in a few lines.")

	for _, id := range d.Parents {
		fmt.Fprintf(&p, " Run `"+ed.CLI()+" task children %s --plain` and show its subtask tree as printed: "+
			"each row marks what it waits on, a draft and a finished subtask.", id)
	}

	if len(d.Tasks) > 1 {
		p.WriteString(" Show how the tasks depend on each other, from their After: lines.")
	}

	p.WriteString(closedClauses(ed, d.Closed))

	// a start leaves a closed task out, so its proposal covers the open ones.
	// An edition that cut start has no proposal to show
	if open := d.open(); len(open) > 0 && !ed.CutsSkill("start") {
		fmt.Fprintf(&p, " Then run `"+ed.Skill("start")+" %s --propose`, which reads the tasks against the code, "+
			"and show its proposal as a starting point for how they ship: one PR, bundles, or some alone.",
			strings.Join(open, " "))

		p.WriteString(
			" The discussion ends in a start command, such as `" + ed.Skill("start") + " A+B C`: run it in this pane " +
				"only when the user says so, and its first group continues in this worktree.",
		)
	}

	return p.String() + noteClause(note) + " Then stop and wait."
}

// open is the discussion's tasks the tracker has not closed.
func (d Discussion) open() []string {
	var out []string

	for _, id := range d.Tasks {
		if !slices.ContainsFunc(d.Closed, func(c Closed) bool { return c.ID == id }) {
			out = append(out, id)
		}
	}

	return out
}

// pickupPrompt is discussPrompt for a picked-up PR: the task, the PR's
// state and its diff summarised, then the agent waits in its own pane.
func pickupPrompt(ed edition.Edition, id, plan string, pick *hostops.Pickup, note string) string {
	standing := "the PR's state (reviews, checks, open threads)"
	if pick.Landed() {
		standing = "that the PR is " + pick.State
	}

	p := fmt.Sprintf(
		"Run `"+ed.CLI()+" task read %s`, `"+ed.CLI()+" %s` and `"+ed.CLI()+" %s`, and summarise in a few lines what the task asks, "+
			"%s and what its diff does, opening any image the PR links.",
		id,
		pick.View,
		pick.Diff,
		standing,
	)

	if plan != "" {
		p += " A plan for it is saved at " + plan + "; read it too."
	}

	return p + noteClause(note) + " Then stop and wait."
}

// noteClause is the user's note as a sentence of the prompt, or "".
func noteClause(note string) string {
	if note == "" {
		return ""
	}

	return " Then, as the user asks: " + strings.TrimRight(note, ".") + "."
}

// JoinClause names a join's bases and their plans, for a plan that designs
// against all of them. A join branches from the default branch, which holds
// none of their code while they are only planned.
func JoinClause(id string, deps []Dependency) string {
	parts := make([]string, 0, len(deps))

	for _, d := range deps {
		if d.Planned {
			parts = append(parts, fmt.Sprintf("%s, whose plan is at %s", d.Task, d.Plan))
		} else {
			parts = append(parts, fmt.Sprintf("%s, whose plan is not written yet (expected at %s)", d.Task, d.Plan))
		}
	}

	return fmt.Sprintf("%s depends on %s", id, strings.Join(parts, ", and on "))
}

// DependencyClause names the base task and where its plan is. What to do
// with that (design against the plan, not this checkout, with no fallback
// for its absence) is the plan step's rule, so the prompt does not repeat it.
func DependencyClause(id string, dep *Dependency) string {
	switch {
	case dep.Planned:
		return fmt.Sprintf("%s depends on %s, whose plan is at %s", id, dep.Task, dep.Plan)
	case dep.Plan != "":
		return fmt.Sprintf("%s depends on %s, whose plan is not written yet (expected at %s)", id, dep.Task, dep.Plan)
	default:
		return fmt.Sprintf("%s depends on %s, whose plan is out of reach here", id, dep.Task)
	}
}
