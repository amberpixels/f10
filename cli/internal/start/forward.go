package start

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// ForwardInput is everything forward needs once the target is settled, so
// the flow can be tested without a checkout.
type ForwardInput struct {
	Main     string                // the main checkout: worktrees are its siblings
	Here     string                // the checkout the caller answers for: a task here is not forwarded
	Driver   *trackerdriver.Driver // nil without one
	Task     ref.Ref
	Suffix   string
	Text     string        // what the agent is told, before the marker
	StateDir string        // where run state lives, for the note on where the text lands
	Ttl      time.Duration // how long a run counts as live
	Now      time.Time
	Since    time.Time // runs last updated before it are not read: the agent that wrote them is gone
}

// Forwarded is where a forward went: the workspace, the text as sent, and
// the notes: where the text lands and what the Enter check saw.
type Forwarded struct {
	Workspace string
	Sent      string
	Note      string
}

// ForwardReport hands the text on and reports where it went, as f10
// forward prints it.
func ForwardReport(ctx context.Context, w io.Writer, in ForwardInput) (Forwarded, error) {
	out, err := Forward(ctx, in)
	if err != nil {
		return out, err
	}

	return out, render.WriteReport(w, []render.Fact{
		render.TaskFact(ctx, w, in.Main, in.Task.ID),
		{Label: "workspace", Value: out.Workspace},
		{Label: "sent", Value: out.Sent},
	}, textx.AppendNote(nil, out.Note))
}

func (in ForwardInput) stall() StallCheck {
	return StallCheck{StateDir: in.StateDir, Ttl: in.Ttl, Now: in.Now, Since: in.Since}
}

// Forward hands text to the agent working on in.Task in another checkout.
// Every refusal comes before the one thing that leaves this process.
func Forward(ctx context.Context, in ForwardInput) (Forwarded, error) {
	name, path, err := stack.TaskCheckout(ctx, in.Main, in.Driver, in.Task, in.Suffix)
	if err != nil {
		return Forwarded{}, err
	}

	if reason := hereReason(in, name, path); reason != "" {
		return Forwarded{}, ui.Refuse(ui.ExitDeclined, "run the command in this session instead", "%s", reason)
	}

	if err := agents.RequireAgents(); err != nil {
		return Forwarded{}, err
	}

	wss, err := agents.Agents(in.Main).Workspaces(ctx)
	if err != nil {
		return Forwarded{}, err
	}

	ws := worktree.WorkspaceAt(wss, path)
	if ws == nil {
		return Forwarded{}, fmt.Errorf(
			"no %s workspace shows %s (branch %s): open it with %s",
			agents.Agents(in.Main).Name(),
			path,
			name,
			nextaction.Start.For(edition.From(ctx), in.Task.ID),
		)
	}

	agent := agentctl.AgentName(in.Task.ID, in.Suffix, path)

	// an agent at rest on a running run is why the user forwards, so it is
	// sent to, unless its screen shows a dialog the Enter would answer
	lands, stalled, err := landing(in.stall(), ws, path)
	if err != nil {
		return Forwarded{}, err
	}

	if stalled != "" {
		if err := forwardReady(ctx, in, ws, agent, path, stalled); err != nil {
			return Forwarded{}, err
		}
	}

	text := launch.Driven(in.Text)

	enter, err := launch.PromptChecked(ctx, path, in.Task.ID, in.Suffix, text)
	if errors.Is(err, launch.ErrDraftPending) {
		return Forwarded{}, fmt.Errorf("not sent to workspace %s: %w; send again once it is sent or cleared",
			cmp.Or(ws.Label, ws.ID), err)
	} else if err != nil {
		return Forwarded{}, err
	}

	note := strings.Join(textx.AppendNote(textx.AppendNote(nil, lands), enter), "\n")

	return Forwarded{Workspace: ws.ID, Sent: text, Note: note}, nil
}

// forwardReady refuses an agent with a dialog open, since the text's Enter
// would answer it. A recorded turn end sends unseen, so a later menu is missed.
// A dialog record is checked on screen, because Esc closes it with no hook.
func forwardReady(ctx context.Context, in ForwardInput, ws *agentctl.Workspace, agent, path, stalled string) error {
	wait, hooked, err := runningWait(in.stall(), path)
	if err != nil {
		return err
	}

	if hooked && wait.Reason == observe.WaitTurn {
		return nil
	}

	ready, err := launch.InputReady(ctx, path, in.Task.ID, in.Suffix)

	switch {
	case hooked && err != nil:
		return fmt.Errorf("agent %s in workspace %s is idle while its run says %s, %s may be open in its pane, "+
			"and its screen could not be read to rule it out: %w",
			agent, cmp.Or(ws.Label, ws.ID), stalled, dialogName(wait), err)
	case hooked && !ready:
		return fmt.Errorf("agent %s in workspace %s is idle while its run says %s, and its pane has %s open: "+
			"answer it in that pane", agent, cmp.Or(ws.Label, ws.ID), stalled, dialogName(wait))
	}

	if err != nil {
		return fmt.Errorf("agent %s in workspace %s is idle while its run says %s, and its screen could not be read "+
			"to rule out an open dialog: %w", agent, cmp.Or(ws.Label, ws.ID), stalled, err)
	}

	if !ready {
		return fmt.Errorf("agent %s in workspace %s is idle while its run says %s, and its pane shows no input box: "+
			"a dialog may be open there: answer it in that pane", agent, cmp.Or(ws.Label, ws.ID), stalled)
	}

	return nil
}

func hereReason(in ForwardInput, name, path string) string {
	switch {
	case name == "":
		return in.Task.ID + " has no branch here: run it in this session"
	case path == "":
		return fmt.Sprintf("branch %s is checked out nowhere: run it in this session", name)
	case gitx.SamePath(path, in.Here):
		return fmt.Sprintf("branch %s is checked out here: run it in this session", name)
	}

	return ""
}
