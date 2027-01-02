package drive

import (
	"context"
	"io"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// DriveInput is one drive: what its command line and project settled, what
// it calls out to, and what the run changes as it goes.
type DriveInput struct {
	driveConfig
	driveDeps
	driveState
}

// Skills is what drive prompts r through, in order. A spike whose flow does
// not finish gets finish once it closes.
func (in *DriveInput) Skills(r *DriveRun) []string {
	skills := in.sequenceOf(r.Flow)
	if r.Finishes && !slices.Contains(skills, "finish") {
		skills = append(slices.Clip(skills), "finish")
	}

	return skills
}

// enter moves r to phase p and writes its standing to the record. An open
// task's halt from an earlier run of the batch goes here, since finish and its
// waits send no skill. One the cap still queues has not run again.
func (in *DriveInput) enter(r *DriveRun, p runPhase) {
	if r.Phase == p {
		return
	}

	r.Phase = p
	halted := false

	in.saveTask(r, func(t *drivestore.Task) {
		t.Phase, t.Queued = p.recorded(), r.queued()
		t.Opened = t.Opened || r.opened()
		if p != atWaiting {
			t.Checks = ""
		}

		if r.opened() && !r.queued() && t.Outcome != nil && t.Outcome.Code == ui.ExitHalted {
			t.Outcome, halted = nil, true
		}
	})

	if halted {
		asks.ClearTaskNotice(in.InboxDir, in.Root, in.Rec.Number, r.row())
	}
}

func (in *DriveInput) sequenceOf(fl runplan.ShipFlow) []string {
	// --plan plans every task and ships none, whatever the flow holds
	if in.Args.PlanOnly {
		return []string{"plan"}
	}

	if in.Sequence != nil {
		return in.Sequence(fl)
	}

	return DriveSkills(fl)
}

// driveConfig is what the command line, the project and the flow settle
// before the drive starts; nothing changes it after.
type driveConfig struct {
	Main string
	Root string // the storage root as a path for per-run state: the record, the leases, the asks; "" keeps none
	Args drivectl.DriveArgs
	Argv []string // the command line as given, for the resume command
	// Sequence is the skills a task on fl goes through; nil is DriveSkills,
	// read off the flow, and a test runs the machinery on any skill
	Sequence func(fl runplan.ShipFlow) []string
	Flow     runplan.ShipFlow                            // the flow typed, or default; a task's branch may record another
	Resolve  func(name string) (runplan.ShipFlow, error) // a declared flow by name, at the run's pace
	// Paced is a flow at another pace, for a branch that records one; nil
	// keeps the run's
	Paced    func(fl runplan.ShipFlow, pace string) (runplan.ShipFlow, error)
	Storage  storage.Root     // the same root, for task files: plans, findings, verdicts
	TasksDir string           // the files tracker's task dir an agent is granted; "" for none
	Settings string           // claude's settings file, which names the model a bad --model falls back to
	Layers   runplan.AgentMap // the user's and the project's agents map; nil for none
	StateDir string
	Session  string // the session that typed the command, inherited through the daemon's environment
	// Pane is the agent host pane that typed the command, "" outside one
	Pane string
	// Reports is the project's reports mode: status, notify or pane
	Reports string
	// Tell notifies the user of a halt no ledger row carries; nil sends none
	Tell func(ctx context.Context, ev asknotify.Event) error
	TTL  time.Duration
	// InboxDir is the inbox an ask goes to and answers come from; "" keeps none
	InboxDir string
	// Dirs names an edition's state dir and inbox. Once the record is read,
	// the batch's replace StateDir and InboxDir. Nil keeps both
	Dirs func(e edition.Edition) (stateDir, inboxDir string)
	// DaemonRun is a drive a daemon runs that restarts it: an answer that
	// came after it stopped looking ends it ExitResume for that restart
	DaemonRun bool
	// DefaultParallel is the cap on tasks running a skill at once with none given
	DefaultParallel int
	// Attempts is how many times in a row one action may fail with the task's
	// state unchanged before the drive halts it; 0 is attemptLimit
	Attempts int
	// WakeStep is how often a waiting drive looks for a write; 0 is wakeStep
	WakeStep time.Duration
}

// driveDeps is what the drive calls out to, which a test replaces.
type driveDeps struct {
	Driver  *trackerdriver.Driver
	Tracker stack.Tracker
	Title   func(ref.Ref) func(context.Context) (string, error)
	Started func(context.Context, ref.Ref) error // nil when tracker.status declares no started word
	Landed  start.LandedLookup                   // nil with no host, which keeps a new branch's name as given
	Finish  func(ctx context.Context, w io.Writer, req DriveFinish) error
	// SignOffsOwed reads the sign-offs still owed among the tasks named,
	// from the ledger when nil
	SignOffsOwed func(ctx context.Context, tasks []string) []finish.OwedSignOff
	// Checks reads the checks on branch's open request, with its url; ""
	// for a branch with none open. nil when the host cannot be reached
	Checks func(ctx context.Context, branch string) (forge.HeadChecks, string, error)
	Now    func() time.Time
	Sleep  func(context.Context, time.Duration) error
	// Record puts an event in the ledger, placed in dir; nil records nothing
	Record func(ctx context.Context, dir string, e ledger.Event)
	// StepTimes is how long the project's latest runs of a step took, newest
	// first. A nil one knows of none
	StepTimes func(ctx context.Context, step string) []time.Duration
	// Pull reads a branch's PR on the host when the drive reconciles a
	// task; nil, with no host, reads none
	Pull func(ctx context.Context, branch string) (forge.PR, error)
	// Catchup is the engine the drive catches a branch up through
	Catchup *stack.CatchupEngine
	Notify  func(context.Context, asks.Ask) error // tells the user of a new ask
	Out     io.Writer
}

// driveState is what the run changes as it goes.
type driveState struct {
	Answers  answerBook                  // --answer and the inbox's answers, until a task takes each
	profiles map[string]agentctl.Profile // each profile as typed, resolved over the layers; "" is the map's default

	Rec    *drivestore.Record           // this drive's record; nil with no root
	own    *drivestore.Lease            // the drive's own lease, held while it runs
	leases map[string]*drivestore.Lease // each task's, by key, held while the task is unended

	links      *render.TaskLinks // prints this drive's task ids for people
	project    string            // the name the links print task ids under, read once they load
	inboxNotes []string
	// keptAnswers are the tasks whose answer openRecord carried over from
	// the record, so a rerun's own --answer is never taken for a kept one
	keptAnswers []string
	PullLine    string // the last line retryPull printed, or a finish's deferred note
	RanFinish   bool   // a finish ran here, so this drive may pull main

	// Parallel caps the tasks running a skill at once, and twice it the
	// agents open; 0 caps nothing
	Parallel int
	Wss      []agentctl.Workspace // the last look's workspaces, for the cap's working check
	Tick     *tickView            // this tick's look; before the first, one with no workspaces

	Draining atomic.Bool // set by SIGUSR1: stop at the next tick, ending no task
	// Nudged receives the daemon's SIGUSR2, sent when one of this drive's
	// agents moved. A nil channel leaves waking to polling alone.
	Nudged   <-chan os.Signal
	launched bool // a session typed this drive: not a --resume, not an --answer relay
	Runs     []*DriveRun
}

// A DriveTask is one task of the list, as the validation pass found it.
type DriveTask struct {
	Ref     ref.Ref
	Suffix  string
	info    tasksource.TaskInfo
	profile agentctl.Profile // what the agent starts on, resolved
	flagged bool             // the command line chose it, over the branch's record
	Branch  string           // the task's local branch, or "" before it started
	// typedProfile is the task's :profile as typed, "" for none, which the record keeps
	typedProfile string
	// want is the bases the task asks for before its branch is read, as lead
	// ids, and source says who asked. graph settles them against the branch's
	// record into Base or Join, and nothing else sets those two.
	want   []string
	source baseSource
	// Base is the one base the drive waits for, "" for none or for a join.
	Base string
	// Join is a join's bases as ids, two or more. Each must merge before
	// the join branches from the default branch, and Base is then empty.
	Join     []string
	finished bool
	// Parent is the parent the task was expanded from, "" for a task listed
	// itself. Its finish takes the parent from here, with no lookup
	Parent string
}

// A driveResult is how one task ended: its row in the report, and when it
// stopped, the exit code and the lines beneath the report.
type driveResult struct {
	Row   string
	Code  int
	Lines []string
	// Skill and reason name a halt, for the ledger
	Skill  string
	Reason string
	// fromRun is a halt the run itself reported, already in the ledger
	fromRun bool
	// Drives is an end this drive gave the task, owned elsewhere or
	// cancelled, which says nothing about the task itself
	Drives bool
	// ask is the question a ui.ExitAsk end waits on, for the inbox, and
	// askAt when the run asked it, zero for the drive's own
	ask   string
	askAt time.Time
	// Attempts are the failures a halt on the attempt rule counted
	Attempts []attempt
	// Base is the base whose halt ended this task, "" for a halt of its own:
	// resuming that base brings this task back with it
	Base string
}

// A DriveRun is one task on its way through the drive: pending until its
// base has a commit, then active with one skill in flight or waiting at
// finish for its base, then ended with its row.
type DriveRun struct {
	turn
	catchupState

	Task DriveTask
	// inNow is the start this process last put the task in Now for
	inNow time.Time
	Base  *DriveRun // the listed base, or nil for none or one outside the list
	// Join is a join's listed bases. A base outside the list is finished.
	Join []*DriveRun
	// joinWaits names the join's bases not yet through, as last printed
	joinWaits string
	O         start.OpenedTask
	Phase     runPhase
	Flow      runplan.ShipFlow // the flow this task ships through: its branch's record, else the run's
	Finishes  bool             // drive ends the task with finish: the flow's finish entry, or a spike closes
	Pos       int              // the index in its skills of the skill in flight, or the next one
	End       *driveResult
	// backOn is the branch of a run taken back and not opened again yet,
	// so a batch that leaves it there still clears a hand-back mark
	backOn string
	// freshAt is when this drive opened the task to start its agent: run
	// state older than it was written by an agent that is gone, and is not read
	freshAt time.Time
	// parkedHead is the base's head when a ship parked itself, so only a
	// commit after it sends ship again, never the same empty base; waitHead
	// is the base head the last park read, so a base that committed before
	// the drive saw the stop is sent once, never looped
	parkedHead, WaitHead string
	// ParkedOrigin is set while a ship that stopped before pr waits for its
	// base's branch on origin, which the PR targets, not for its code
	ParkedOrigin bool
	// Outside is the base outside the batch a ship stopped for, kept from its
	// first read, since finish unsets the branch's record of it on merge
	Outside *waitBase
	// attempts are the failures in a row of the action in flight
	attempts []attempt
	// leftAttempts are the catchup turns in a row that left the tree unsettled
	leftAttempts []attempt
	// Job is the verify the drive runs after its own catchup, polled in
	// place of the agent while the phase is verifying
	Job *verifyJob
	// checks is the pending head finish holds for; nil once nothing waits on it
	// handing is set while the first skill waits for a discussion's turn to
	// end in the worktree handed to this task
	handing bool
	// handingWho is whose turn it waits on, as its line names it
	handingWho string
	// handedBack is set once the pane that handed the task back rests, and
	// cleared by the first send, which resumes where the branch stands
	handedBack bool
	// noStall lets the hand-back's first prompt past the stall refusal
	noStall bool
	checks  *checksHold
	// signWait holds finish until the sign-offs it names are given
	signWait *signHold
	// triaged is the red head and triage record a ci turn was last sent
	// for, so a triage that leaves both as they were halts
	triaged string
	// held is why the skill's prompt was held back (a draft in the agent's
	// input box), "" once it goes out: the next poll sends it again
	held string
	// resent says the skill went again after a turn that ended without its
	// report, kept until that prompt goes out, so a send it held still shows it
	resent string
	// rested is the turn's end this drive acted on while its agent still
	// showed as working. It outlives a send, since a catchup and its verify
	// run here before the next prompt
	rested *restMark
	// work is the step the drive has on record for it, nil for none, and
	// workTimed says its start is the step's own
	work      *drivestore.Work
	workTimed bool
	// shown is what its checkout's status line was last given, in the file
	// shownIn, for the path shownFor
	shown             state.WorkLine
	shownIn, shownFor string
	// stuck is the note that its agent shows as working long after its run
	// reported, "" for none
	stuck string
}

// checksHold is a head whose checks were still running, and when the drive
// first saw it so; a push starts a new hold, and with it a new budget.
// answer is the foreign-PR answer the held finish took: taking it removed it
// from the book, so the retries carry it here.
type checksHold struct {
	sha    string
	since  time.Time
	answer string
}

// A signHold is a finish held on sign-offs: the tasks still to be accepted
// and the line that names them with their people.
type signHold struct {
	tasks []string
	note  string
}

// row is r as its halt's notice names it: another attempt at the task has a
// suffix of its own.
func (r *DriveRun) row() string { return r.Task.Ref.ID + worktree.SuffixOf(r.Task.Suffix) }

func (r *DriveRun) opened() bool { return r.Phase != atPending && r.Phase != AtHeld }

// queued: the cap holds the task, opened or not.
func (r *DriveRun) queued() bool { return r.Phase == AtHeld || r.Phase == atQueued }

func (r *DriveRun) active() bool { return r.opened() && r.End == nil }

// current is run unless its agent is gone, as for a run a cancelled start
// left behind in a checkout this drive gave a new agent.
func (r *DriveRun) current(run *state.Run) *state.Run {
	if run == nil || run.Updated.Before(r.freshAt) {
		return nil
	}

	return run
}

// through reports a task done with for its dependents: finished, or its
// every skill run.
func (r *DriveRun) through() bool { return r.End != nil && r.End.Code == 0 }

// A turn is the skill in flight and what the poll has seen of it; each send
// starts a new one.
type turn struct {
	Skill  string // one of the task's skills, or catchup
	SentAt time.Time
	begun  bool
	// attached is set when the drive found the turn already running, so the
	// skill it reports, not the one the drive meant to send, says how it ended
	attached   bool
	attachedAt time.Time
	idleSince  time.Time
	// Typed is the send's text when it went through the agent's input box,
	// "" when it went on the command line, and typedTo the agent that took
	// it; enterRetried is set once the poll checked that box
	Typed        string
	typedTo      string
	enterRetried bool
	// retry marks a send after a failed attempt: it prompts whatever the run
	// says, and holds across sends until a prompt goes out
	retry bool
}

// catchupState is what the drive's catchups keep across turns.
type catchupState struct {
	// LastCatchup is the catchup this drive last sent for the task, kept on
	// the drive record: the push after it leases against its origin tip, and
	// a conflict after it counts by its fingerprint
	LastCatchup *drivestore.Catchup
	// catchupPlan is the base the drive's own catchup integrated, and
	// catchupLeft what git showed unsettled after the agent's last turn
	catchupPlan *stack.CatchupPlan
	catchupLeft string
	// toldCatchup is set once the line saying why the agent verifies was printed
	toldCatchup bool
	// Guarded is the guard's stop the drive read before its catchup, kept on
	// the drive record until ship is prompted again: the run file is the
	// agent's to write, so its stop kind alone cannot be trusted
	Guarded *drivestore.Guard
}

// runPhase is where an opened or held task stands between polls.
type runPhase int

// recorded is the phase as the drive record names it.
func (p runPhase) recorded() string {
	switch p {
	case atPending:
		return drivestore.PhasePending
	case AtHeld, atQueued:
		return drivestore.PhaseQueued
	case atRunning:
		return drivestore.PhaseRunning
	case atVerifying:
		return drivestore.PhaseVerifying
	case atRetrying:
		return drivestore.PhaseRetrying
	case atParked:
		return drivestore.PhaseParked
	case atWaiting:
		return drivestore.PhaseWaiting
	}

	return drivestore.PhasePending
}

const (
	atPending   runPhase = iota // not opened: its base has no commit, or it was never reached
	AtHeld                      // not opened: the cap holds it
	atRunning                   // a skill in flight, or about to be sent
	atQueued                    // opened, its next skill held by the cap
	atVerifying                 // the drive's own verify after a catchup runs, in job
	atRetrying                  // an attempt failed: the next poll sends the action again
	atParked                    // a skill waits for its base's code, or its branch on origin
	atWaiting                   // finish waits for its base to be through, or the head's checks
)

// DriveSkills reads the skills off the flow: plan when the flow leads with
// it, ship, then finish when the flow ends in it and the pace runs it.
func DriveSkills(fl runplan.ShipFlow) []string {
	var skills []string
	if fl.Plans() {
		skills = append(skills, "plan")
	}

	skills = append(skills, "ship")
	if fl.Finishes {
		skills = append(skills, "finish")
	}

	return skills
}
