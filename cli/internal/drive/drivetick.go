package drive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// Drive runs the flow; nothing is created or prompted before the graph
// passed validation.
func Drive(ctx context.Context, w io.Writer, in *DriveInput) (err error) {
	in.Out, in.leases = w, map[string]*drivestore.Lease{}
	in.resolveProfiles()

	tasks, notes, err := in.resolveTasks(ctx)
	if err != nil {
		return err
	}

	order, graphNotes, err := in.graph(ctx, tasks)
	if err != nil {
		return err
	}

	notes = append(notes, graphNotes...)

	if err := in.openRecord(tasks); err != nil {
		return err
	}

	if err := in.recordLaunch(); err != nil {
		notes = append(notes, "the batch was not recorded as this session's launch: "+err.Error())
	}

	// runs after releaseAll: an answer claimed while this drive still held
	// its lease is seen here, or by its claimer once the lease is free
	defer func() {
		if !in.resumeAnswered(tasks) && !in.resumeAskedBack() {
			return
		}

		// the exit code is the daemon's cue, so a failure is said here
		if _, coded := errors.AsType[cli.ExitCoder](err); err != nil && !coded {
			fmt.Fprintln(w, in.edition().CLI()+":", err)
		}

		err = cli.Exit("", daemon.ExitResume)
	}()
	defer in.releaseAll()

	if err := in.takeAnswers(tasks); err != nil {
		return err
	}

	in.takeInbox(tasks)

	if in.Rec != nil {
		fmt.Fprintf(w, "batch %d\n", in.Rec.Number)
		onlyFollows(w, in.edition())
		in.savePending(nil)

		// the daemon running this drive learns its number here
		if path := os.Getenv(daemon.NumberFileEnv); path != "" {
			//nolint:gosec // the path the daemon itself set for this child
			if err := os.WriteFile(path, []byte(strconv.Itoa(in.Rec.Number)+"\n"), 0o600); err != nil {
				fmt.Fprintf(w, "  telling the daemon the batch's number: %v\n", err)
			}
		}
	}

	in.LoadLinks(ctx, tasks)

	runs := make([]*DriveRun, 0, len(order))
	byID := map[string]*DriveRun{}

	for _, i := range order {
		r := in.newRun(tasks[i])
		if r.Task.finished {
			in.end(ctx, r, driveResult{Row: drivectl.RowAlreadyFinished})
		}

		runs = append(runs, r)

		for _, id := range r.Task.Ref.Members() {
			if _, seen := byID[id]; !seen {
				byID[id] = r
			}
		}
	}

	// a base outside the list was refused unless started or finished, and leaves Base nil
	for _, r := range runs {
		r.Base = byID[r.Task.Base]

		for _, id := range r.Task.Join {
			if b := byID[id]; b != nil {
				r.Join = append(r.Join, b)
			}
		}
	}

	in.Runs = runs

	// every task this drive may act on is its own before anything opens,
	// so a second drive cannot start one this one is waiting to run
	for _, r := range runs {
		if r.End != nil {
			continue
		}

		if why, ok := in.lease(r); !ok {
			in.end(ctx, r, driveResult{Row: why, Code: ui.ExitHalted, Drives: true})
		}
	}

	if err := in.startRunnable(ctx, runs, nil); err != nil {
		return err
	}

	defer in.leaveRuns(context.WithoutCancel(ctx), runs)

	// a resume written in the last tick is read before the batch leaves
	for !stopping(runs) || in.takeBackNow(runs) {
		if err := in.Sleep(ctx, in.Args.Every); err != nil {
			return err
		}

		if in.Draining.Load() {
			fmt.Fprintf(w, "batch %d drained for an upgrade; the new daemon resumes it\n", in.number())

			return cli.Exit("", daemon.ExitDrained)
		}

		in.refreshRecord()

		if in.Rec != nil && in.Rec.Cancelled != nil {
			for _, r := range runs {
				if r.End == nil {
					in.end(ctx, r, driveResult{Row: rowCancelled, Code: ui.ExitHalted, Drives: true})
				}
			}

			break
		}

		in.takeBack(runs)
		in.retryPull(ctx)

		// the same start can be typed again while this batch runs
		for _, r := range runs {
			if r.opened() && r.End == nil {
				in.joinNow(ctx, r)
			}
		}

		view, err := in.lookAll(ctx)
		if err != nil {
			return err
		}

		in.Tick, in.Wss = view, view.Wss
		wss := view.Wss

		for _, r := range runs {
			if !r.active() {
				continue
			}

			if err := in.onTask(ctx, r, in.poll(ctx, r)); err != nil {
				return fmt.Errorf("%s: %w", r.Task.Ref.ID, err)
			}
		}

		if err := in.markMoved(ctx, runs, wss); err != nil {
			return err
		}

		if err := in.startRunnable(ctx, runs, wss); err != nil {
			return err
		}
	}

	// a task read for the first time during the drive is in the ledger now
	in.LoadLinks(ctx, tasks)

	return in.Report(runs, append(notes, in.inboxNotes...))
}

// LoadLinks reads the urls of the drive's tasks and their bases; a drive
// the daemon runs writes to a log, so it links nothing.
func (in *DriveInput) LoadLinks(ctx context.Context, tasks []DriveTask) {
	if in.links == nil {
		in.links = render.LinksFor(in.Out, false)
		if in.links.On {
			in.project = target.ProjectOf(ctx, in.Main)
		}
	}

	ids := make([]string, 0, 2*len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.Ref.Members()...)
		ids = append(ids, t.bases()...)
	}

	in.links.Load(ctx, in.project, ids...)
}

// id is a task id as the drive prints it for people.
func (in *DriveInput) id(id string) string {
	return in.links.ID(in.project, id)
}

// resolveProfiles resolves each named profile once over the layers (the
// run-wide flag, then a task's own, each as the map's default, the map's own
// under "") and says what it corrected or fell back on before anything opens.
func (in *DriveInput) resolveProfiles() {
	in.profiles = map[string]agentctl.Profile{}

	base := in.Layers.With(in.Args.Agent, runplan.AgentFlagOrigin)

	for _, raw := range append([]string{""}, in.Args.Profiles...) {
		if _, done := in.profiles[raw]; done {
			continue
		}

		r := base.With(raw, "<id>:"+raw).ProfileFor(facts.AgentKeyDefault, "")
		in.profiles[raw] = r.Profile

		for _, line := range r.Lines(in.Settings) {
			fmt.Fprintln(in.Out, line)
		}
	}
}

// profileFor is the resolved profile of the task listed at i: its own,
// else the run-wide one over the map's default. A range's tasks have no
// index of their own, i < 0.
func (in *DriveInput) profileFor(i int) agentctl.Profile {
	if i >= 0 && i < len(in.Args.Profiles) && in.Args.Profiles[i] != "" {
		return in.profiles[in.Args.Profiles[i]]
	}

	return in.profiles[""]
}

// typedProfile is the :profile typed on the token listed at i, "" for none
// and for a range's tasks.
func (in *DriveInput) typedProfile(i int) string {
	if i >= 0 && i < len(in.Args.Profiles) {
		return in.Args.Profiles[i]
	}

	return ""
}

// profileFlagged says the command line chose the task's profile, so a
// rerun does not keep the one its branch recorded.
func (in *DriveInput) profileFlagged(i int) bool {
	return in.Args.Agent != "" || i >= 0 && i < len(in.Args.Profiles) && in.Args.Profiles[i] != ""
}

// stopping reports whether the drive ends: no task is active, or one asks
// and every active task is held on a base. An ask does not stop the rest,
// so a guard stop elsewhere still gets its catchup while the ask waits.
func stopping(runs []*DriveRun) bool {
	asked, active, moving := false, false, false

	for _, r := range runs {
		asked = asked || r.End != nil && r.End.Code == ui.ExitAsk
		active = active || r.active()
		moving = moving || r.active() && (r.Phase != atParked && r.Phase != atWaiting || r.handing)
	}

	return !active || asked && !moving
}

// startRunnable walks runs in graph order, so a base released earlier in
// the same pass releases its dependents in it. Under the cap, tasks past it
// queue; wss is the tick's look, nil before the first.
func (in *DriveInput) startRunnable(
	ctx context.Context,
	runs []*DriveRun,
	wss []agentctl.Workspace,
) error {
	gate, err := in.openGate(ctx, runs, wss)
	if err != nil {
		return err
	}

	for _, r := range gate.Order(runs) {
		if r.opened() || r.End != nil {
			continue
		}

		if r.Base != nil && !in.released(ctx, r.Base) {
			continue
		}

		if len(r.Join) > 0 {
			if res := in.joinWait(r); res != nil {
				in.end(ctx, r, *res)

				continue
			}

			if r.joinWaits != "" {
				continue
			}
		}

		if !gate.Admit(in, r) {
			in.Queue(r)

			continue
		}

		in.unqueue(r)

		if err := in.onTask(ctx, r, in.open(ctx, r)); err != nil {
			return fmt.Errorf("%s: %w", r.Task.Ref.ID, err)
		}

		if r.End != nil {
			continue
		}

		if err := in.onTask(ctx, r, in.next(ctx, r)); err != nil {
			return fmt.Errorf("%s: %w", r.Task.Ref.ID, err)
		}
	}

	return nil
}

// released: a base lets its dependents start once through, or once it has
// code of its own, which only a commit or pr step makes with verify green.
// Under --plan its saved plan is enough, since the dependent's plan designs
// against that plan and a plan-only run writes no code.
func (in *DriveInput) released(ctx context.Context, b *DriveRun) bool {
	if b.through() || in.planReleased(b) {
		return true
	}

	if !b.opened() || b.End != nil {
		return false
	}

	def, err := stack.LocalDefault(ctx, in.Main)
	if err != nil {
		return false
	}

	return stack.BaseHasCode(ctx, in.Main, b.O.Branch, def)
}

// joinWait reads a join's bases before it opens: it opens once each has
// merged, or under --plan once each has a saved plan. It sets joinWaits to
// the bases still out, printing them when they change, and ends the join
// when a base ended without what it waits for, since nothing would follow.
// A base on an ask is still out: the batch resumes onto it once answered.
// planReleased decides both the release and the halt, as it does for a
// stack, so a base that halted after saving its plan still releases.
func (in *DriveInput) joinWait(r *DriveRun) *driveResult {
	var out []string

	for _, b := range r.Join {
		switch id := b.Task.Ref.ID; {
		case in.standing(b).Through(in.Args.PlanOnly):
		case b.End != nil && b.End.Code != ui.ExitAsk:
			return joinHalted(r, b, in.Args.PlanOnly)
		default:
			out = append(out, in.id(id))
		}
	}

	waits := textx.JoinAnd(out)
	if waits != "" && waits != r.joinWaits {
		fmt.Fprintf(in.Out, "%s: waiting %s\n", in.id(r.Task.Ref.ID), drivectl.JoinWaitPhrase(out, in.Args.PlanOnly))
	}

	r.joinWaits = waits

	return nil
}

// merged reports the base's code in the default branch, which a join
// branches from. This batch finished it, or it was finished before.
func merged(b *DriveRun) bool {
	return b.End != nil && (b.End.Row == drivectl.RowFinished || b.End.Row == drivectl.RowAlreadyFinished)
}

// joinHalted ends a join, before it opened, whose base ended short of what
// the join waits for. That is a halt, an end at a PR nothing here will
// merge, or under --plan an end with no saved plan.
func joinHalted(r, b *DriveRun, planOnly bool) *driveResult {
	id, base := r.Task.Ref.ID, b.Task.Ref.ID

	reason := fmt.Sprintf("base %s ended (%s) without merging", base, b.End.Row)

	// only a base that halted can come back: one that ended at a PR stays ended
	onBase := ""
	if b.End.Code == ui.ExitHalted {
		onBase = base
	}

	switch {
	case planOnly:
		reason = fmt.Sprintf("base %s ended (%s) without a saved plan", base, b.End.Row)
	case b.End.Code != 0:
		reason = fmt.Sprintf("base %s halted", base)
	}

	return &driveResult{
		Row:    "halted: " + reason,
		Code:   ui.ExitHalted,
		Lines:  []string{fmt.Sprintf("%s halted before it started: %s", id, reason)},
		Reason: reason,
		Base:   onBase,
	}
}

// standing is a listed base as the one rule over a join's bases reads it.
func (in *DriveInput) standing(b *DriveRun) drivectl.BaseStanding {
	return drivectl.BaseStanding{
		Finished: merged(b), Listed: true, Opened: b.opened(),
		Planned: in.Storage.BundlePlans(b.Task.Ref.Members()).Planned(),
	}
}

// planReleased: under --plan, an opened base with a saved plan, ended or
// not. It must be opened, since the cap's order can reach a dependent before
// its base, and a dependent opened first finds no base branch to stack on.
// Finished is left out, because a stack is released on a merge elsewhere.
func (in *DriveInput) planReleased(b *DriveRun) bool {
	s := in.standing(b)
	s.Finished = false

	return in.Args.PlanOnly && s.Through(true)
}

// markMoved marks a running dependent whose base branch moved past it, read
// while the base agent is not mid-turn, so its next boundary catches up; a
// catchup in flight clears the mark itself, and a finished base is landed's.
func (in *DriveInput) markMoved(ctx context.Context, runs []*DriveRun, wss []agentctl.Workspace) error {
	for _, r := range runs {
		b := r.Base
		// a parked ship's own guard brings the base in when it resumes, and
		// so does one the cap queued after parking; an attached turn may be
		// a catchup, which a mark mid-turn would halt
		if !r.active() || r.Phase == atParked || r.queued() || r.Skill == "catchup" || r.attached || b == nil ||
			!b.opened() {
			continue
		}

		if b.End == nil {
			if ws := worktree.WorkspaceByID(wss, b.O.Ws.ID); ws == nil || ws.Status == agentctl.StatusWorking {
				continue
			}
		}

		// the base's local branch, pushed or not, by stack's UnpushedBase
		// rule; a read git cannot answer skips the task for this poll, since
		// a wrong "moved" would send a catchup
		head, err := gitx.Ref(ctx, in.Main, "refs/heads/"+b.O.Branch)
		if err != nil {
			fmt.Fprintf(in.Out, "%s: skipped this poll, reading %s: %v\n", in.id(r.Task.Ref.ID), b.O.Branch, err)

			continue
		}

		if head == "" {
			continue
		}

		if has, err := gitx.IsAncestor(ctx, in.Main, head, "refs/heads/"+r.O.Branch); has || err != nil {
			if err != nil {
				fmt.Fprintf(in.Out, "%s: skipped this poll, reading %s: %v\n", in.id(r.Task.Ref.ID), r.O.Branch, err)
			}

			continue
		}

		marked, err := branchmeta.Get(ctx, in.Main, r.O.Branch, branchmeta.Moved)
		if err != nil {
			fmt.Fprintf(in.Out, "%s: skipped this poll, reading %s: %v\n",
				in.id(r.Task.Ref.ID), branchmeta.Moved.For(r.O.Branch), err)

			continue
		}

		if marked == head {
			continue
		}

		if err := branchmeta.Set(ctx, in.Main, r.O.Branch, branchmeta.Moved, head); err != nil {
			return fmt.Errorf("%s: marking %s moved: %w", r.Task.Ref.ID, b.O.Branch, err)
		}

		fmt.Fprintf(in.Out, "%s: base %s moved, catching up before the next skill\n", in.id(r.Task.Ref.ID), b.O.Branch)
	}

	return nil
}

// markBehind marks a pushed branch whose pull request's target moved past it,
// at the boundary before its next skill, so the open PR never sits behind; a
// listed base still in flight is markMoved's, and finish has readyToMerge.
func (in *DriveInput) markBehind(ctx context.Context, r *DriveRun) error {
	id, branch := r.Task.Ref.ID, r.O.Branch

	if r.Base != nil && !r.Base.through() {
		return nil
	}

	skip := func(what string, err error) error {
		fmt.Fprintf(in.Out, "%s: skipped the target check, %s: %v\n", in.id(id), what, err)

		return nil
	}

	pushed, err := gitx.Ref(ctx, in.Main, "refs/remotes/origin/"+branch)
	if err != nil {
		return skip("reading origin/"+branch, err)
	}

	if pushed == "" {
		return nil
	}

	if err := in.view().fetch.Fetch(ctx, in.Main); err != nil {
		return skip("fetching origin", err)
	}

	aim, err := in.prTarget(ctx, r)
	if err != nil {
		return skip("reading what "+branch+" targets", err)
	}

	// a base gone from everywhere is nobody's aim until finish releases the dependent
	if aim.SHA == "" {
		return nil
	}

	key, err := in.mark(ctx, r)
	if err != nil {
		return skip("reading the marks on "+branch, err)
	}

	if key != "" {
		return nil
	}

	has, err := gitx.IsAncestor(ctx, in.Main, aim.SHA, "refs/heads/"+branch)
	if err != nil {
		return skip("reading "+branch, err)
	}

	if has {
		return nil
	}

	// a PR retargeted by hand: a catchup with git's base would carry another
	// branch's commits into it, so a base that cannot be read marks nothing
	if in.Pull != nil {
		pr, err := in.Pull(ctx, branch)
		if err != nil && !errors.Is(err, forge.ErrNotFound) {
			return skip("reading the PR of "+branch, err)
		}

		if err == nil && pr.Status == forge.Open {
			st, err := stack.ReadTarget(ctx, in.Main, aim, pr.Base, "", "")
			if err != nil {
				return skip("reading what "+pr.URL+" targets", err)
			}

			if st.Retargeted {
				return fmt.Errorf("%s targets %s, not %s, which %s was started on: retarget it back, "+
					"or catch it up by hand with "+nextaction.Catchup.For(edition.Process(), "")+" in %s", pr.URL, pr.Base,
					strings.TrimPrefix(aim.Name, "origin/"), branch, r.O.Path)
			}
		}
	}

	if err := branchmeta.Set(ctx, in.Main, branch, aim.Key, aim.Value); err != nil {
		return fmt.Errorf("marking %s behind %s: %w", branch, aim.Name, err)
	}

	fmt.Fprintf(in.Out, "%s: %s moved past %s, catching up before the next skill\n", in.id(id), aim.Name, branch)

	return nil
}

// savedGuard is the guard stop an earlier run of this drive kept for t.
func (in *DriveInput) savedGuard(t DriveTask) *drivestore.Guard {
	if rt := in.row(rowNames(t)); rt != nil && rt.Guard != nil {
		g := *rt.Guard

		return &g
	}

	return nil
}

// savedCatchup is the catchup record an earlier run of this drive kept for
// t, so a resumed drive leases its push as the first one would have.
func (in *DriveInput) savedCatchup(t DriveTask) *drivestore.Catchup {
	if rt := in.row(rowNames(t)); rt != nil && rt.Catchup != nil {
		c := *rt.Catchup

		return &c
	}

	return nil
}

// onlyFollows says, under the daemon, that whoever prints this only follows
// the batch, so stopping that shell or restarting the session loses no work.
func onlyFollows(w io.Writer, e edition.Edition) {
	if os.Getenv(daemon.NumberFileEnv) == "" {
		return
	}

	fmt.Fprintf(w, "this runs in the %s daemon and the shell printing it only follows: stopping that shell, "+
		"or restarting the session, leaves the batch running, and %s picks it up again\n",
		e.CLI(), nextaction.Follow.For(e, ""))
}
