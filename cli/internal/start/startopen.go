package start

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// StartInput is everything start needs once the target is settled, so
// the flow can be tested without a checkout.
type StartInput struct {
	Main     string                // the main checkout: worktrees are its siblings
	Driver   *trackerdriver.Driver // nil without one
	Task     ref.Ref
	Suffix   string
	Mode     string
	Flow     runplan.ShipFlow                      // the flow ship runs; zero for default
	FlowKept bool                                  // drive records the flow and the pace itself, keeping what the branch has
	Driven   bool                                  // a drive runs the agent, so its hooks are marked (daemon.DrivenEnv)
	Pace     string                                // the --pace typed, recorded on the branch; "" records none
	After    string                                // task id whose branch is the base and whose plan is the contract, or ""
	Base     string                                // branch whose ref is the base, or ""
	Storage  storage.Root                          // the storage root every checkout shares
	TasksDir string                                // the files tracker's task dir, granted beside the task files; "" for none
	Title    func(context.Context) (string, error) // the task's title, for the default branch's slug; nil when nothing answers
	Notes    []string                              // notes settled before the flow, printed beneath the report
	// Profile is what the agent starts on, resolved; profileFlagged says a
	// flag chose it, which wins over the profile the branch recorded
	Profile        agentctl.Profile
	ProfileFlagged bool
	Progress       io.Writer       // where a wait in progress is reported, or nil for nowhere
	Pick           *hostops.Pickup // the PR picked up, or nil for a task started by its id
	Note           string          // the user's words after the id, for the agent before it waits, or ""
	// Discussion is what a discussion of a parent or of several tasks
	// covers, nil for any other start
	Discussion *launch.Discussion
	// Closed is the discussed tasks the tracker already closed, each with
	// what shipped it
	Closed []launch.Closed
	// Started moves a task to its started status. It is nil when the tracker
	// takes no status, or for a PR picked up, whose task someone else started
	Started func(ctx context.Context, task ref.Ref) error
	// Join puts the task in Now. It is set for a PR picked up alone, because
	// a discussion builds nothing and a batch says it of its own tasks
	Join func(ctx context.Context, task ref.Ref)
	// Landed reads the landed request a branch name was the head of. Nil
	// skips the check.
	Landed LandedLookup
	// Tracker says whether an --after base with no live branch is finished,
	// so its work is on the default branch already. A nil Info never asks.
	Tracker stack.Tracker
}

// Start runs the flow: the checkout and its agent, the prompt, the report.
// A workspace Herdr already showed keeps its agent, and nothing is
// prompted twice; one left with no agent gets its agent and its prompt.
func Start(ctx context.Context, w io.Writer, in StartInput) error {
	l, err := Launch(ctx, in)
	if err != nil {
		return err
	}

	return WriteLaunched(ctx, w, in, l)
}

// WriteLaunched is start's report on l.
func WriteLaunched(ctx context.Context, w io.Writer, in StartInput, l Launched) error {
	rows := []render.Fact{render.TaskFact(ctx, w, in.Main, l.Task.Label())}
	if in.Pick != nil {
		rows = append(rows, render.Fact{Label: "pr", Value: in.Pick.URL, URL: true})
	}

	rows = append(rows, render.Fact{Label: "branch", Value: l.Branch})
	if l.Dep != nil {
		rows = append(rows, render.Fact{Label: "after", Value: l.Dep.Task})
	}

	if l.Plan != "" {
		rows = append(rows, render.Fact{Label: "plan", Value: l.Plan, Path: true})
	}

	if l.Fresh && !l.Profile.IsDefault() {
		rows = append(rows, render.Fact{Label: "agent", Value: l.Profile.Short()})
	}

	return render.WriteReport(
		w,
		append(rows, render.Fact{Label: "path", Value: l.Path}, render.Fact{Label: "workspace", Value: l.Ws.ID}),
		l.Notes,
	)
}

// Launched is a started task: what OpenTask opened, and the agent that
// works on it.
type Launched struct {
	OpenedTask

	Agent string
}

// Launch opens the task and prompts its agent when the open was fresh.
func Launch(ctx context.Context, in StartInput) (Launched, error) {
	o, err := OpenTask(ctx, in)
	if err != nil {
		return Launched{}, err
	}

	if in.Join != nil {
		in.Join(ctx, o.Task)
	}

	l := Launched{OpenedTask: o, Agent: agentctl.AgentName(in.Task.ID, in.Suffix, o.Path)}

	if o.Fresh {
		ed := edition.From(ctx)

		text := launch.Prompt(ed, in.Mode, o.Task.Label(), o.Dep, o.Plan, in.Pick, in.Note, in.Closed...)
		if in.Discussion != nil {
			text = launch.DiscussionPrompt(ed, *in.Discussion, in.Note)
		}

		if o.Merged != "" && in.Pick == nil {
			text = launch.WithMerged(text, o.Merged)
		}

		sent := time.Now()

		name, typed, err := o.Deliver(ctx, in.Task.ID, in.Suffix, text)
		if err != nil {
			return Launched{}, err
		}

		if name != "" {
			l.Agent = name
		}

		if typed {
			l.Notes = textx.AppendNote(
				l.Notes,
				launch.WatchEnter(ctx, agents.Agents(o.Path), o.Path, name, text, sent),
			)
		}

		l.Notes = append(l.Notes, MarkStarted(ctx, in.Started, o.Task)...)
	}

	return l, nil
}

// StartedMove moves a task to its started status, or is nil when its
// tracker takes no status write.
func StartedMove(t *target.Target) func(context.Context, ref.Ref) error {
	m := taskstatus.For(t)
	if !m.Enabled() {
		return nil
	}

	return func(ctx context.Context, task ref.Ref) error {
		_, err := m.Move(ctx, task, taskstatus.Started)

		return err
	}
}

// MarkStarted moves every member to its started status. The worktree is
// the result, so a failure is a note, never a refusal.
func MarkStarted(ctx context.Context, started func(context.Context, ref.Ref) error, task ref.Ref) []string {
	if started == nil {
		return nil
	}

	move := func(ctx context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) { return true, started(ctx, r) }
	_, left, errs := taskstatus.MoveAll(ctx, task.MemberRefs(), taskstatus.Started, move)

	var notes []string

	for _, m := range left {
		notes = append(notes, fmt.Sprintf("%s was not moved to its started status: %v", m.ID, errs[m.ID]))
	}

	return notes
}

// An OpenedTask is what OpenTask leaves behind; fresh says this call is to
// start the agent, which deliver does with its first prompt.
type OpenedTask struct {
	Task   ref.Ref // the task, with the riders its branch ships
	Branch string
	Path   string
	Ws     agentctl.Opened
	Dep    *launch.Dependency
	Plan   string // the task's plan the worktree reads, or "" when none was saved or no agent was started
	Fresh  bool
	// NewBranch says this start created the branch, so nothing rooted at
	// its path (a run state, a record) is a turn on it
	NewBranch bool
	// Merged is the url of the task's own PR, which merged before this
	// start numbered a new branch. It is "" when none did
	Merged string
	Notes  []string
	// Profile is what the agent was started on, when fresh; a report names
	// it when it is not the kind's default
	Profile agentctl.Profile
	// launch is the agent still to start, when fresh: it starts with the
	// first text deliver sends, so that text never goes through its input box
	launch *pendingLaunch
}

// Deliver sends text to the task's agent, starting it when its launch is
// pending: on its command line when the kind takes a first prompt, else
// typed right after. It names the agent that took the text, and typed says
// the text went through the input box, where its Enter can be lost.
func (o *OpenedTask) Deliver(ctx context.Context, id, suffix, text string) (string, bool, error) {
	l := o.launch
	if l == nil {
		name, err := launch.PromptAgentAs(ctx, o.Path, id, suffix, text)

		return name, true, err
	}

	argv, err := l.start(ctx, o.Path, o.Ws, text)
	if err != nil {
		return "", false, leftoverError(err, o, id, suffix)
	}

	o.launch = nil

	if argv {
		return l.agent, false, nil
	}

	return l.agent, true, promptStarted(ctx, agents.Agents(o.Path), l.agent, text)
}

// How long a prompt typed into an agent just started waits for it to take
// input, and how often it asks: herdr's own start timeout. Variables so
// tests need not wait.
var (
	ReadyDeadline = 30 * time.Second
	ReadyPoll     = 200 * time.Millisecond
)

// promptStarted types text into an agent this call just started. Its first
// seconds answer not ready and write nothing, so that answer alone is
// retried. A later prompt gets no such wait, because a not-ready agent then
// may have exited.
func promptStarted(ctx context.Context, b agentctl.Backend, name, text string) error {
	deadline := time.Now().Add(ReadyDeadline)

	for {
		err := b.Prompt(ctx, name, text)
		if err == nil || !errors.Is(err, agentctl.ErrAgentNotReady) || !time.Now().Before(deadline) {
			return err
		}

		timer := time.NewTimer(ReadyPoll)

		select {
		case <-ctx.Done():
			timer.Stop()

			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

// leftoverError names what a failed agent start left behind. Nothing is
// removed: a rerun finds the workspace with an idle shell and starts the
// agent there (needsAgent). The rerun keeps its flags, which choose the prompt.
func leftoverError(err error, o *OpenedTask, id, suffix string) error {
	return fmt.Errorf("%w\nthe worktree %s and workspace %s were left with no agent: "+
		"rerun the same "+edition.CLI()+" start for %s, with its flags, to start one there",
		err, o.Path, o.Ws.ID, ref.JoinSuffix(id, suffix))
}

// A pendingLaunch is an agent OpenTask decided to start.
type pendingLaunch struct {
	agent   string
	profile agentctl.Profile
	args    []string
	waiting func(waited, limit time.Duration)
}

// start starts the agent in ws, the workspace on path. It reports whether
// text went on its command line. If not, the caller types it (promptStarted).
func (l *pendingLaunch) start(ctx context.Context, path string, ws agentctl.Opened, text string) (bool, error) {
	// the prompt goes first: --add-dir takes every argument after it
	first, argv := l.profile.PromptArgs(text)

	args := slices.Concat(first, l.args)

	return argv, agents.Agents(path).StartAgent(ctx, ws, l.agent, l.profile.Kind, args, l.waiting)
}

// OpenTask runs everything start does short of starting and prompting the
// agent, which deliver does with the first text. Every lookup
// that can refuse runs before the first thing is created, the worktree;
// drive adopts main's plan too but prompts the agent itself, skill by skill.
func OpenTask(ctx context.Context, in StartInput) (OpenedTask, error) {
	settled, err := branchFor(ctx, in)
	if err != nil {
		return OpenedTask{}, err
	}

	name, base, dep, existing := settled.name, settled.base, settled.dep, settled.existing

	if in.Pick == nil {
		if in.Task, err = settleBundle(ctx, in.Main, in.Task, existing.Name); err != nil {
			return OpenedTask{}, err
		}
	}

	notes := slices.Clone(in.Notes)

	// the bare-id note explains a name this run gives; a branch that exists
	// keeps the name it has, whatever the title would have said
	switch {
	case existing.Name != "":
		name = existing.Name

		if base.ref != "" {
			notes = append(notes, ignoredBaseNote(base, dep, name))
			base = baseRef{}
		}
	case settled.slugNote != "":
		notes = append(notes, settled.slugNote)
	}

	if settled.numberedNote != "" {
		notes = append(notes, settled.numberedNote)
	}

	if settled.baseNote != "" {
		notes = append(notes, settled.baseNote)
	}

	notes = append(notes, ArchiveLeftover(in.Storage, settled.base.landed)...)

	path, notes, err := openWorktree(ctx, in, name, base, dep, existing, notes)
	if err != nil {
		return OpenedTask{}, err
	}

	if notes, err = recordBranchFacts(ctx, in, name, dep, existing, notes); err != nil {
		return OpenedTask{}, err
	}

	ws, wsNotes, err := agents.Agents(in.Main).Open(ctx, path, name)
	if err != nil {
		return OpenedTask{}, err
	}

	notes = append(notes, wsNotes...)

	o := OpenedTask{
		Task:      in.Task,
		Branch:    name,
		Path:      path,
		Ws:        ws,
		Dep:       dep,
		NewBranch: existing.Name == "",
		Merged:    settled.merged,
	}

	agent := agentctl.AgentName(in.Task.ID, in.Suffix, path)

	launched, note, err := needsAgent(ctx, path, ws)
	if err != nil {
		return OpenedTask{}, err
	}

	profile := in.Profile.Over(agentctl.Profile{})

	if launched {
		if profile, notes, err = prepareLaunch(ctx, in, &o, name, path, agent, ws, profile, notes); err != nil {
			return OpenedTask{}, err
		}
	}

	if note != "" {
		notes = append(notes, note)
	}

	if !launched && !profile.IsDefault() {
		notes = append(notes, "agent profile "+profile.Short()+" ignored: no agent was started")
	}

	o.Notes = notes

	return o, nil
}

// openWorktree reuses the branch's worktree or checks the branch out into a
// new one, made from base when the branch is new, and returns its path.
func openWorktree(
	ctx context.Context,
	in StartInput,
	name string,
	base baseRef,
	dep *launch.Dependency,
	existing stack.FoundBranch,
	notes []string,
) (string, []string, error) {
	wts, err := gitx.Worktrees(ctx, in.Main)
	if err != nil {
		return "", nil, err
	}

	if dep != nil {
		notes = append(notes, locatePlan(dep, in.Storage)...)
	}

	path := stack.WorktreeOf(wts, name)

	if in.Pick != nil && !in.Pick.Landed() && !existing.Remote {
		note, err := syncPickup(ctx, in.Main, name, path != "")
		if err != nil {
			return "", nil, err
		}

		notes = textx.AppendNote(notes, note)
	}

	switch {
	case path != "":
		notes = append(notes, "reused the existing worktree")
	case existing.Name != "":
		if existing.Remote {
			if err := gitx.TrackBranch(ctx, in.Main, name, false); err != nil {
				return "", nil, err
			}

			notes = append(notes, "created "+name+" tracking origin/"+name)
		}

		if path, err = worktree.Checkout(ctx, in.Main, name, "", false); err != nil {
			return "", nil, err
		}
	default:
		// a base at the default branch's commit changes nothing, which is
		// otherwise indistinguishable from no base at all
		if n := sameAsDefaultNote(ctx, in.Main, base, dep); n != "" {
			notes = append(notes, n)
		}

		if path, err = worktree.Checkout(ctx, in.Main, name, base.ref, true); err != nil {
			return "", nil, err
		}
	}

	return path, notes, nil
}

// recordBranchFacts writes what the branch carries for later commands: its
// dependency, a picked-up PR's task and a bundle's riders.
func recordBranchFacts(
	ctx context.Context,
	in StartInput,
	name string,
	dep *launch.Dependency,
	existing stack.FoundBranch,
	notes []string,
) ([]string, error) {
	// the dependency is recorded once the branch exists, made or found: a
	// branch started without --after can still be stacked by a second start
	if dep != nil {
		if err := recordDependency(ctx, in.Main, name, dep); err != nil {
			return nil, err
		}
	}

	// a transient's branch carries no id in its name, so only the link finds it
	if in.Pick != nil || in.Task.Transient() {
		if err := branchmeta.Set(ctx, in.Main, name, branchmeta.Task, in.Task.ID); err != nil {
			return nil, fmt.Errorf("linking %s to %s: %w", name, in.Task.ID, err)
		}
	}

	if in.Pick != nil && in.Pick.Landed() {
		notes = append(notes, landedNotes(ctx, in, name, existing.Name == "")...)
	}

	if len(in.Task.Riders()) > 0 {
		if err := recordBundle(ctx, in.Main, name, in.Task); err != nil {
			return nil, err
		}
	}

	if in.Mode == launch.ModeDiscuss {
		if err := branchmeta.Set(ctx, in.Main, name, branchmeta.Discuss, discussed(in)); err != nil {
			return nil, fmt.Errorf("marking %s as a discussion: %w", name, err)
		}
	}

	return notes, nil
}

// prepareLaunch readies the launch a fresh workspace gets, for start to run,
// and records the flow, pace and profile on the branch; it returns the
// profile it settled on.
func prepareLaunch(
	ctx context.Context,
	in StartInput,
	o *OpenedTask,
	name, path, agent string,
	ws agentctl.Opened,
	profile agentctl.Profile,
	notes []string,
) (agentctl.Profile, []string, error) {
	// the agent reads the plan in place: only a prompted agent is told of it
	o.Plan = planIf(in.Storage.Plan(in.Task.ID))

	if err := makeStorageDirs(in.Storage, in.TasksDir); err != nil {
		return profile, nil, err
	}

	// a rerun keeps the profile the branch records, unless a flag chose one
	if !in.ProfileFlagged {
		recorded, err := runplan.RecordedProfile(ctx, in.Main, name)
		if err != nil {
			return profile, nil, err
		}

		if !recorded.IsDefault() {
			profile = recorded
		}
	}

	o.launch = &pendingLaunch{
		agent:   agent,
		profile: profile,
		args:    LaunchArgs(profile, in.Storage, path, in.Driven, in.TasksDir),
		waiting: shellWait(in.Progress, ws.Slot),
	}
	o.Fresh = true
	o.Profile = profile

	// the flow is the branch's fact from here on: status lists its gates,
	// and a rerun of drive keeps it
	if !in.FlowKept && in.Flow.Recorded() != "" {
		if err := branchmeta.Set(ctx, in.Main, name, branchmeta.Flow, in.Flow.Recorded()); err != nil {
			notes = append(notes, "the flow was not recorded on the branch: "+err.Error())
		}
	}

	if !in.FlowKept && in.Pace != "" {
		if err := branchmeta.Set(ctx, in.Main, name, branchmeta.Pace, in.Pace); err != nil {
			notes = append(notes, "the pace was not recorded on the branch: "+err.Error())
		}
	}

	// the profile is the branch's fact from here on, for a rerun and a
	// reader of the branch (f10 board); a failed write loses nothing
	// the agent needs
	if !profile.IsDefault() {
		if err := branchmeta.Set(ctx, in.Main, name, branchmeta.Agent, profile.String()); err != nil {
			notes = append(notes, "the agent profile was not recorded on the branch: "+err.Error())
		}
	}

	return profile, notes, nil
}

// A settledBranch is what start knows before creating anything.
type settledBranch struct {
	name     string
	slugNote string
	base     baseRef
	dep      *launch.Dependency
	existing stack.FoundBranch
	// numberedNote says why the name is numbered: the plain one was a landed
	// request's head
	numberedNote string
	merged       string // that request's url when it merged
	baseNote     string // says the typed base is finished, so nothing is waited on
}

// branchFor settles the branch before anything is created. An open PR's
// branch and base are the PR's, so only whether it is local yet is open; a
// landed one gets the task's branch at the commit it landed as.
func branchFor(ctx context.Context, in StartInput) (settledBranch, error) {
	switch {
	case in.Pick != nil && in.Pick.Landed():
		return landedBranchFor(ctx, in)
	case in.Pick != nil:
		name := in.Pick.Branch
		local := stack.RefSHA(ctx, in.Main, "refs/heads/"+name) != ""

		return settledBranch{name: name, existing: stack.FoundBranch{Name: name, Remote: !local}}, nil
	}

	name, slugNote, err := stack.BranchName(ctx, in.Driver, in.Task, in.Suffix, in.Title)
	if err != nil {
		return settledBranch{}, err
	}

	if in.Task.Transient() && name == "" {
		return settledBranch{}, fmt.Errorf("%s has no title to name its branch by: %s", in.Task.ID, slugNote)
	}

	x, err := stack.LoadBranchIndex(ctx, in.Main)
	if err != nil {
		return settledBranch{}, err
	}

	// the task's own branch first: one that exists keeps its base, so a
	// typed base is read only for the dependency, or the line that it landed
	existing, err := x.Find(ctx, name, in.Task.ID, in.Suffix, stack.PolicyLocalOrOrigin)
	if err != nil {
		return settledBranch{}, err
	}

	base, dep, err := baseFor(ctx, in)

	var baseNote string

	switch {
	case err != nil && existing.Name != "":
		// the base matters only before the task branches: a resume or a
		// re-read batch must not fail on a base that moved on since
		base, dep = baseRef{}, nil
		baseNote = fmt.Sprintf("branch %s keeps its base: %v", existing.Name, err)
	case err != nil:
		return settledBranch{}, err
	case !base.finished:
	case existing.Name != "":
		baseNote = fmt.Sprintf("%s %s is finished, so branch %s keeps its base and waits on nothing",
			base.flag, in.After, existing.Name)
	default:
		baseNote = stack.FinishedBaseNote(base.flag, in.After)
	}

	if in.Task.Transient() && existing.Name == "" {
		name = stack.FreeName(ctx, in.Main, name)
	}

	av, err := avoidLanded(ctx, in, name, existing)
	if err != nil {
		return settledBranch{}, err
	}

	return settledBranch{
		name: av.name, slugNote: slugNote, numberedNote: av.note, merged: av.merged,
		base: base, dep: dep, existing: av.existing, baseNote: baseNote,
	}, nil
}

// landedBranchFor names a merged or closed PR's branch as a task start
// would, so worktree, workspace and agent name follow one rule. Only this
// checkout's branches count: origin's copy of the PR's branch is stale since
// it landed, and a branch the task has here is reused as it is. The base
// carries no sha: the landed commit at the default branch's tip is nothing
// to note.
func landedBranchFor(ctx context.Context, in StartInput) (settledBranch, error) {
	name, slugNote, err := stack.BranchName(ctx, in.Driver, in.Task, "", in.Title)
	if err != nil {
		return settledBranch{}, err
	}

	x, err := stack.LoadBranchIndex(ctx, in.Main)
	if err != nil {
		return settledBranch{}, err
	}

	existing, err := x.Find(ctx, name, in.Task.ID, "", stack.PolicyLocal)
	if err != nil {
		return settledBranch{}, err
	}

	return settledBranch{
		name:     name,
		slugNote: slugNote,
		base:     baseRef{ref: in.Pick.SHA, flag: in.Pick.URL + "'s landed commit"},
		existing: existing,
	}, nil
}

// landedNotes hands a branch this start made back from the watcher, as
// `f10 watch off` does: the PR landed before the branch existed, and a pass
// would report that as news every time. A branch the task already had keeps
// its watch, since its own work may still be live. A failed write is a note,
// since the worktree is the result.
func landedNotes(ctx context.Context, in StartInput, name string, created bool) []string {
	if !created {
		return []string{fmt.Sprintf("%s is %s: %s is reused at its own tip and stays watched",
			in.Pick.URL, in.Pick.State, name)}
	}

	var notes []string

	if err := branchmeta.Set(ctx, in.Main, name, branchmeta.Watch, "false"); err != nil {
		notes = append(notes, "the watcher was not told to leave "+name+" alone: "+err.Error())
	}

	return append(notes, fmt.Sprintf("%s is %s: %s is local only at %s, and the watcher leaves it alone "+
		"("+edition.From(ctx).CLI()+" watch on %s undoes that)", in.Pick.URL, in.Pick.State, name, gitx.ShortSHA(in.Pick.SHA), in.Task.ID))
}

// shellWait reports a wait for the pane's shell to finish starting, so a
// slow rc file reads as progress rather than a hang. A nil w reports nothing.
func shellWait(w io.Writer, pane string) func(waited, limit time.Duration) {
	if w == nil {
		return nil
	}

	return func(waited, limit time.Duration) {
		fmt.Fprintf(w, "waiting for the shell in pane %s to finish starting: %.1fs of %s\n",
			pane, waited.Seconds(), limit)
	}
}

// needsAgent decides whether the workspace gets an agent in its root pane:
// one Herdr already showed keeps its agent whatever its name, and with none
// (a start that failed on a busy pane) only an idle shell gets one.
func needsAgent(ctx context.Context, dir string, ws agentctl.Opened) (bool, string, error) {
	if !ws.AlreadyOpen {
		return true, "", nil
	}

	occ, err := agents.Agents(dir).Occupancy(ctx, ws)
	if err != nil {
		return false, "", err
	}

	switch occ {
	case agentctl.AgentPresent:
		return false, "workspace already open: its agent left as it was, nothing prompted", nil
	case agentctl.Busy:
		return false, fmt.Sprintf("workspace already open with no agent, and pane %s runs something "+
			"other than an idle shell: left alone, nothing prompted", ws.Slot), nil
	case agentctl.Free:
	}

	return true, "workspace already open with no agent: started one in its idle shell", nil
}
