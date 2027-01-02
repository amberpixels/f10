// Package finish closes a task: it decides what landing means, lands the
// request, archives what the task leaves and cleans up its checkout, workspace
// and branch.
package finish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lore"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// Ref is the task a token names, its suffix, and for a bare call the
// branch checked out here, which picks it among suffixed siblings. The
// session's task is refused: nothing else would stand between it and a merge.
func Ref(ctx context.Context, t *target.Target, token string) (ref.Ref, string, string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		// Reference, not BranchReference: a bare finish under -C is refused,
		// and the refusal names the session's task to type
		r, err := t.Reference(ctx, "")
		if err != nil {
			return ref.Ref{}, "", "", err
		}

		if r.Origin == ref.OriginSession {
			return ref.Ref{}, "", "", fmt.Errorf(
				"the branch names no task: name it (%s)",
				nextaction.Finish.For(edition.From(ctx), r.Label()),
			)
		}

		return r, "", gitx.Out(ctx, t.Dir, "rev-parse", "--abbrev-ref", "HEAD"), nil
	}

	id, suffix := ref.SplitSuffix(token)
	r, err := t.Reference(ctx, id)

	return r, suffix, "", err
}

var errNotMerged = errors.New("its request has not merged on the host, and only merged work is finished here")

func Lease(ed edition.Edition, root, id string) (*drivestore.Lease, error) {
	lease, err := drivestore.Acquire(root, id, 0)
	if held := (drivestore.HeldError{}); errors.As(err, &held) {
		if held.Holder.Drive > 0 {
			return nil, fmt.Errorf("%w: "+ed.CLI()+" stop %s stops it, or let it finish", held, id)
		}

		return nil, fmt.Errorf("%w: wait for it to end", held)
	}

	return lease, err
}

// A ForeignPullError is a refusal: nothing changed, the choice is the user's.
type ForeignPullError struct {
	URL    string
	Author string
}

func (e ForeignPullError) Error() string {
	return fmt.Sprintf("%s was opened by %s: pass --merge to merge it, "+
		"or --local to clean up here and leave it open", e.URL, e.Author)
}

// A StaleTextError is a refusal: the open PR's head holds commits newer than
// its title and body, which a squash would write into history as they are.
// Nothing changed. Refreshing the PR, or --ignore-text, answers it.
type StaleTextError struct {
	URL    string
	Line   string // how far behind, as prtext words it
	Edited bool
}

func (e StaleTextError) Error() string {
	return fmt.Sprintf("%s: its description is %s: refresh its title and body first, "+
		"or pass --ignore-text to merge it as described", e.URL, e.Line)
}

// FinishInput is everything finish needs once the target is settled, so
// the flow can be tested without a checkout.
type FinishInput struct {
	Main   string                // the main checkout: host and git commands run here
	Root   string                // the shared storage root, for the pull's lease; "" takes none
	Driver *trackerdriver.Driver // nil without one
	Task   ref.Ref
	Change string // the lore change this merge closes; finish fills it from the task's series
	Suffix string
	Branch string // a bare call's own branch, "" to look it up by task and suffix
	Host   hostops.Host
	Method string // the merge method project.md declares, "" for none
	Traces bool   // traces: on; the squash or merge commit's body ends in the task's trailers
	// HostCloses: a merge's closing keyword closes the task (target.HostCloses)
	HostCloses bool
	// LoreStore feeds the report's lore line and the pre-merge check (nil reads
	// nothing); gate is lore_gate: warn notes a failing check, block refuses
	LoreStore *lore.Store
	Gate      string
	Cwd       string // where the command runs: inside the worktree is the self-close case
	Workspace string // the host workspace this process runs in, or ""
	Flags     Flags
	Storage   storage.Root // the same root as root, for task files: plans, findings, handoffs
	// Services says the project declares services, so a finish looks for a
	// server still listening from the worktree even when f10 started none
	Services bool
	// Title reads the task's title for a squash merged here, nil for none
	Title func(context.Context) (string, error)
	// Close is the riders the PR delivers, closed with the lead. Nil is no
	// --close answer yet, which asks unless the caller follows the PR body
	Close []string
	// Caller is who runs the finish, which decides what it may ask
	Caller Caller
	// NoLanding refuses a finish that would merge an open PR or land a branch
	// never pushed, with its reason and fix. Nil, the zero value, lets it land
	NoLanding error
	// ConfirmHead is the head a person was shown and confirmed. The landing is
	// pinned to it, and a head whose checks still run is refused, never waited on
	ConfirmHead string
	// peek, when set, makes the decision a preview. Choices and checks then
	// come back as data, and nothing after the decision runs
	peek *peeked
	// Sweep runs the janitor before the workspace closes, since a self-close
	// ends the process; nil for none
	Sweep func(context.Context)
	// Outcome, when set, takes what the finish did, for a caller that does
	// not read the report
	Outcome *Finished
	// Progress names each action as it starts, for drive's record; nil for none
	Progress func(string)
	// Phase takes the name of each part of the finish as it begins, a Phase
	// constant. A nil one takes none
	Phase func(string)
	// Handoff takes the lines a merge prints under its report, for drive's report; nil for none
	Handoff func([]string)
	// Deferred takes a deferred pull's note, for drive's report; nil for none
	Deferred func(string)
	// Parent is the task's parent, the zero Ref for none. A nil func is a
	// tracker with no parent link, as ErrNoParentLink is. A batch started
	// from the parent binds it to that parent
	Parent func(context.Context, ref.Ref) (ref.Ref, error)
	// Done is the tasks a batch already finished, which count as closed while
	// the host's closing keyword may not have fired yet
	Done []string
	// Subtasks is every subtask, closed ones kept, for a parent with no branch;
	// nil, like ErrNoParentLink, is a tracker with no parent link
	Subtasks func(context.Context, ref.Ref) ([]stack.ChildRow, error)
	// CloseTransient closes and archives a transient task, nil for none
	CloseTransient func(context.Context, ref.Ref) error
	// Move writes a status moment on a task, such as finished on a parent
	// its subtasks delivered. False means the tracker has no word for the
	// moment. It is nil where the tracker takes no status
	Move func(context.Context, ref.Ref, taskstatus.Moment) (bool, error)
	// Closed reports the tracker stating the task closed. A nil func reads as open.
	Closed func(context.Context, ref.Ref) (bool, error)
	// Open reports the tracker stating the task open, which is not the reverse
	// of Closed: a driver states neither. A nil func states nothing
	Open func(context.Context, ref.Ref) (bool, error)
	// Body reads a task's text, for the boxes a parent still has to tick. A
	// nil func has none to read
	Body func(context.Context, ref.Ref) (string, error)
	// Comment posts on a task on the tracker, nil for none
	Comment func(context.Context, ref.Ref, string) error
	// Other is the task a duplicate or superseded won't-do names
	Other ref.Ref
}

// A Caller is who runs a finish. Each kind settles what the old per-caller
// switches did, so a finish reads the same rule wherever it runs.
type Caller int

const (
	CallerInteractive Caller = iota // f10 finish: asks, and waits on pending checks
	CallerRemote                    // the API: as interactive, and the client closes its own workspace
	CallerBatch                     // a drive: asks nothing, and holds a pending head itself
	CallerWatcher                   // the watcher: merged requests only
	CallerJanitor                   // the janitor: closes the parents a batch left open, lands nothing
)

// interactiveChecksWait is how long a pending head may hold a merge a person
// waits on. It is a var so a test shortens it.
var interactiveChecksWait = ChecksBudget

// mergedOnly: the watcher never merges.
func (c Caller) mergedOnly() bool { return c == CallerWatcher }

// followBody takes the riders the PR body closes, for a caller with no one to ask.
func (c Caller) followBody() bool { return c == CallerBatch || c == CallerWatcher }

// asksParent: a person is asked, before anything lands, to close a delivered
// parent. A batch and the watcher have nobody to ask and close it.
func (c Caller) asksParent() bool { return c == CallerInteractive || c == CallerRemote }

// asksText: only a person is asked about a description the head moved past.
// A flow that pushes after its last pr entry would otherwise halt its batch
// every time, so a batch notes it in the report instead.
func (c Caller) asksText() bool { return c == CallerInteractive || c == CallerRemote }

// refuseEmpty: for a drive, a branch never pushed that adds nothing means the
// agent produced nothing, so the task halts for a person.
func (c Caller) refuseEmpty() bool { return c == CallerBatch }

// deferSelfClose leaves the caller's own workspace open and names it in the
// outcome, since closing it from the daemon would end the client before it
// printed the report.
func (c Caller) deferSelfClose() bool { return c == CallerRemote }

// by names the caller in its task_finished row; a drive's stays "", as its
// rows always were.
func (c Caller) by() string {
	switch c {
	case CallerBatch:
		return ""
	case CallerWatcher:
		return "watch"
	case CallerJanitor:
		return "janitor"
	case CallerInteractive, CallerRemote:
	}

	return "finish"
}

// checksWait is how long a pending head may hold the merge. A drive holds
// the task itself, so for it the head is refused at once.
func (c Caller) checksWait() time.Duration {
	if c == CallerBatch {
		return 0
	}

	return interactiveChecksWait
}

// Flags are the caller's choices; everything else finish derives.
type Flags struct {
	Yes       bool // close the workspace finish runs in, after the report
	Merge     bool // merge the PR even when someone else opened it
	LeaveOpen bool // --local: leave the PR open and clean up only what is here
	Keep      bool // a spike's experiment is committed onto a kept/ branch, not discarded
	// Discard drops a branch never pushed whose task the tracker closed,
	// landing nothing
	Discard bool
	// WontDo closes the task without landing it, for its reason. The open PR
	// closes with a comment, the tracker closes the task and the checkout
	// goes. Only a person asks for it
	WontDo WontDo
	// IgnoreChecks merges past red or pending checks; --yes never implies it,
	// since automated finishes pass --yes
	IgnoreChecks bool
	// IgnoreText merges an open PR whose head holds commits newer than its
	// title and body. --yes never implies it either
	IgnoreText bool
	// IgnoreSignOffs lands work a person has not accepted yet. Only a
	// person passes it: a drive holds the task until the sign-off is given
	IgnoreSignOffs bool
	// CloseParent and KeepParent answer whether finishing a parent's last open
	// subtask closes the parent too
	CloseParent, KeepParent bool
}

// InputFor fills what comes from the task and the project's settings,
// so the command, the drive and the watcher all take the same ones; each
// caller then sets only its own fields.
func InputFor(t *target.Target, main string, h hostops.Host, task ref.Ref) FinishInput {
	task = task.Head()
	tr := stack.TrackerFor(t)

	return FinishInput{
		Main:       main,
		Root:       t.Layout.StorageRoot.Path(),
		Driver:     t.Driver(),
		Task:       task,
		Host:       h.In(main),
		Method:     t.Effective.MergeMethod,
		Traces:     t.Effective.Traces,
		HostCloses: hostCloses(t),
		LoreStore:  &lore.Store{Root: t.LoreRoot()},
		Gate:       t.Effective.LoreGate,
		Storage:    t.Layout.StorageRoot,
		Services:   len(t.Effective.Services) > 0,
		Title:      worktree.TitleLookup(t, task.Number),
		Parent:     tr.Parent,
		Subtasks:   tr.AllChildren,
		Closed:     closedFor(t),
		Open:       openFor(t),
		Body: func(ctx context.Context, task ref.Ref) (string, error) {
			info, err := tr.Info(ctx, task)

			return info.Body, err
		},
		Move: moveFor(t),
		CloseTransient: func(_ context.Context, r ref.Ref) error {
			return tasksource.CloseTransient(t, r)
		},
		Comment: func(ctx context.Context, r ref.Ref, body string) error {
			_, err := tasksource.TasksFor(t).Comment(ctx, io.Discard, r, body)

			return err
		},
	}
}

// hostCloses is target.HostCloses, false with no origin remote: a commit
// landed here never reaches a host, so it closes nothing.
func hostCloses(t *target.Target) bool { return t.HostCloses() && !t.Probes.LocalOnly() }

// closedFor reads the tracker's own state of the task. A driver states none.
func closedFor(t *target.Target) func(context.Context, ref.Ref) (bool, error) {
	return func(ctx context.Context, task ref.Ref) (bool, error) {
		info, err := stack.TrackerFor(t).Info(ctx, task)

		return info.Stated && info.Closed, err
	}
}

// openFor is closedFor's counterpart: only a tracker that states a task's
// state can say that it is open.
func openFor(t *target.Target) func(context.Context, ref.Ref) (bool, error) {
	return func(ctx context.Context, task ref.Ref) (bool, error) {
		info, err := stack.TrackerFor(t).Info(ctx, task)

		return info.Stated && !info.Closed, err
	}
}

// moveFor writes moments through the tracker's status adapter, nil where
// the tracker takes none.
func moveFor(t *target.Target) func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) {
	if m := taskstatus.For(t); m.Enabled() {
		return m.Move
	}

	return nil
}

// ProcessPlace is this process's directory and workspace, for finish's
// self-close check.
func ProcessPlace() (string, string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", fmt.Errorf("getwd: %w", err)
	}

	return cwd, agenthost.Here().Workspace, nil
}

// Finished is what a finish did: the task, the PR it merged or left, the
// merge commit, and what it removed.
type Finished struct {
	Task            string
	PR              string
	Commit          string
	RemovedWorktree bool
	RemovedBranch   bool
	ClosedWorkspace bool
	// Notes are the lines the report printed beneath its facts, for a caller
	// that reports in its own words (the watcher)
	Notes []string
	// CloseWorkspace is the caller's own workspace a deferred self-close
	// leaves to the caller, "" for none. FocusWorkspace is where a user
	// watching it lands
	CloseWorkspace, FocusWorkspace string
	// Parent is a parent whose subtasks are all done, left open, "" for none
	Parent string
	// ParentsClosed are the parents an unattended finish closed, lowest first.
	// ParentsHeld is a line per parent it left open though every subtask is
	// closed, with what holds it
	ParentsClosed, ParentsHeld []string
}

// FinishedEvent is a finish's task_finished row; by names who ran it, ""
// for the drive.
func FinishedEvent(id, by string, at time.Time) ledger.Event {
	return finishedEvent(id, by, "", false, at)
}

// finishedEvent is FinishedEvent with a won't-do's reason, "" for none, and
// the mark of a landing that leaves the task open.
func finishedEvent(id, by string, wontDo WontDo, part bool, at time.Time) ledger.Event {
	e := ledger.MustEvent(ledger.TaskFinished, &ledger.TaskFinishedPayload{
		Args: []string{id}, By: by, WontDo: string(wontDo), Part: part,
	})
	e.At, e.Task, e.Source = at, id, ledger.Observed

	return e
}
