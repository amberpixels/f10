package drive

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// KeepFlow prefers the flow a branch already records over the run's, since
// switching mid-run would rerun or skip entries ship already declared; one
// project.md no longer declares gives way to the run's, with a note.
func (in *DriveInput) KeepFlow(ctx context.Context, branch string) (runplan.ShipFlow, string, error) {
	recorded, err := branchmeta.Get(ctx, in.Main, branch, branchmeta.Flow)
	if err != nil {
		return runplan.ShipFlow{}, "", fmt.Errorf("reading the recorded flow: %w", err)
	}

	if recorded == in.Flow.Recorded() {
		return in.Flow, "", nil
	}

	// an area picks the flow in ship, so a branch with none stays without
	if recorded == "" && in.Flow.ByArea {
		return in.Flow, "", nil
	}

	// a recorded name is looked up as written: `default` is the default
	// flow, never the area's pick
	if recorded != "" && in.Resolve != nil {
		if fl, err := in.Resolve(recorded); err == nil {
			return fl, fmt.Sprintf("kept the %s flow its branch records; the run's %s does not apply to it",
				recorded, in.Flow.Label()), nil
		}
	}

	if !in.Flow.ByArea {
		if err := branchmeta.Set(ctx, in.Main, branch, branchmeta.Flow, in.Flow.Recorded()); err != nil {
			return runplan.ShipFlow{}, "", fmt.Errorf("recording the flow: %w", err)
		}
	}

	if recorded != "" {
		return in.Flow, fmt.Sprintf("its branch recorded the %s flow, which project.md no longer declares; running %s",
			recorded, in.Flow.Label()), nil
	}

	return in.Flow, "", nil
}

func (in *DriveInput) open(ctx context.Context, r *DriveRun) error {
	task := r.Task

	// a base the branch records is not passed again, because a second record
	// would move its tip. A body's base is read again for its notes, and a
	// finished one leaves none. A join branches from the default branch.
	after, note := task.Base, ""

	var landed stack.Verdict

	switch task.source {
	case baseBranch:
		after = ""
	case baseBody:
		var err error
		if after, note, landed, err = stack.BodyAfter(ctx, in.Tracker, in.Main, task.Ref, task.info.Body); err != nil {
			return err
		}
	case baseNone, baseLine, baseFlag:
	}

	var title func(context.Context) (string, error)
	if in.Title != nil {
		title = in.Title(task.Ref)
	}

	o, err := start.OpenTask(ctx, start.StartInput{
		Main:           in.Main,
		Driver:         in.Driver,
		Task:           task.Ref,
		Suffix:         task.Suffix,
		After:          after,
		Base:           in.Args.Base,
		Storage:        in.Storage,
		TasksDir:       in.TasksDir,
		Title:          title,
		Profile:        task.profile,
		ProfileFlagged: task.flagged,
		Progress:       in.Out,
		FlowKept:       true,
		Driven:         true,
		Landed:         in.Landed,
		Tracker:        in.Tracker,
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(
		in.Out,
		"%s: branch %s at %s, workspace %s%s\n",
		in.id(task.Ref.ID),
		o.Branch,
		o.Path,
		o.Ws.ID,
		onProfile(o),
	)

	if o.Fresh {
		o.Notes = append(o.Notes, start.MarkStarted(ctx, in.Started, o.Task)...)
	}

	// a branch records one shape: a join's bases, or the base it is stacked on
	switch {
	case len(task.Join) > 0 && task.source != baseBranch:
		if err := branchmeta.Set(ctx, in.Main, o.Branch, branchmeta.Join, strings.Join(task.Join, " ")); err != nil {
			return fmt.Errorf("recording the bases: %w", err)
		}
	case task.source == baseFlag:
		// --after or --base restacked it, which ends a join it recorded
		if err := branchmeta.UnsetIfSet(ctx, in.Main, o.Branch, branchmeta.Join); err != nil {
			return fmt.Errorf("clearing the recorded bases: %w", err)
		}
	}

	fl, flowNote, err := in.KeepFlow(ctx, o.Branch)
	if err != nil {
		return err
	}

	if flowNote != "" {
		o.Notes = append(o.Notes, flowNote)
	}

	fl, paceNote, err := in.keepPace(ctx, o.Branch, fl)
	if err != nil {
		return err
	}

	if paceNote != "" {
		o.Notes = append(o.Notes, paceNote)
	}

	// --plan stops at plan, so what the flow says about finish does not apply
	switch {
	case in.Args.PlanOnly:
	case fl.Mixed:
		o.Notes = append(o.Notes, "no finish: only some of the flows flow_by_area can pick end in finish")
	case fl.NoFinish:
		o.Notes = append(
			o.Notes,
			"no finish: the flow has no finish entry, so the batch stops at ship; add finish to the flow to merge",
		)
	}

	fl, stackNote := outsideStack(r, o, fl, in.Args.PlanOnly)
	if stackNote != "" {
		o.Notes = append(o.Notes, stackNote)
	}

	// status reads the finish record as drive finishing the branch. A rerun
	// whose flow or pace runs no finish takes it off.
	skills := in.sequenceOf(fl)

	finishes := slices.Contains(skills, "finish")
	if finishes {
		in.finishStep(ctx, o.Branch, branchmeta.FinishQueued, "")
	} else {
		_ = branchmeta.Unset(ctx, in.Main, o.Branch, branchmeta.Finish) // absent is fine
	}

	// drives before the skills were read off the flow stored them here
	_ = branchmeta.Unset(ctx, in.Main, o.Branch, branchmeta.Chain) // absent is fine

	notes := append(textx.AppendNote(o.Notes, note), start.ArchiveLeftover(in.Tracker.Storage, landed)...)
	for _, n := range notes {
		fmt.Fprintf(in.Out, "  %s\n", n)
	}

	planned := in.planned(task.Ref, o.Plan)

	pos, err := in.position(ctx, o, skills, planned)
	if err != nil {
		return err
	}

	if in.Args.PlanOnly && planned {
		fmt.Fprintf(
			in.Out,
			"  planned already: %s in its pane plans it again\n",
			nextaction.Plan.For(in.edition(), task.Ref.Head().ID),
		)
	}

	r.O, r.Pos, r.Flow, r.Finishes = o, pos, fl, finishes
	in.view().JustOpened(r)
	in.enter(r, atRunning)
	in.joinNow(ctx, r)

	if o.Fresh {
		r.freshAt = in.Now().Truncate(time.Second) // the state file keeps whole seconds
	}

	return nil
}

// joinNow puts an open task in Now, once per start somebody typed. Planning
// alone does not: nothing would take the task off again.
func (in *DriveInput) joinNow(ctx context.Context, r *DriveRun) {
	if in.Record == nil || in.Rec == nil || in.Args.PlanOnly {
		return
	}

	started := in.Rec.StartedAt()
	// a record that cannot be written must not bring a row a tick
	if !started.After(r.inNow) {
		return
	}

	r.inNow = started

	for _, id := range rowNames(r.Task) {
		if t := in.Rec.Task(id); t != nil {
			if !started.After(t.InNow) {
				return
			}

			break
		}
	}

	in.Record(ctx, in.Main, start.NowStarted(r.O.Task, started, in.Now(), in.Rec.Number))
	in.saveTask(r, func(t *drivestore.Task) { t.InNow = started })
}

// keepPace: a run's --pace wins and is recorded on the branch, since a
// rerun that slows down must be able to take finish off; with none typed,
// the branch's record wins over the project's default.
func (in *DriveInput) keepPace(
	ctx context.Context,
	branch string,
	fl runplan.ShipFlow,
) (runplan.ShipFlow, string, error) {
	recorded, err := runplan.RecordedPace(ctx, in.Main, branch)
	if err != nil {
		return runplan.ShipFlow{}, "", err
	}

	switch {
	case in.Args.Pace != "":
		if recorded != in.Args.Pace {
			if err := branchmeta.Set(ctx, in.Main, branch, branchmeta.Pace, in.Args.Pace); err != nil {
				return runplan.ShipFlow{}, "", fmt.Errorf("recording the pace: %w", err)
			}
		}

		return fl, "", nil
	case recorded == "" || recorded == fl.Pace || in.Paced == nil:
		return fl, "", nil
	}

	kept, err := in.Paced(fl, recorded)
	if err != nil {
		return fl, fmt.Sprintf("its branch records the %s pace, which does not resolve (%v); running %s",
			recorded, err, cmp.Or(fl.Pace, "no pace")), nil
	}

	return kept, fmt.Sprintf("kept the %s pace its branch records over %s", recorded, cmp.Or(fl.Pace, "no pace")), nil
}

// position: a skill drive recorded on the branch wins. Otherwise a task that
// is planned counts as plan done, so driven ship takes the plan rather than
// planning again. A hand-back counts the plan alone.
func (in *DriveInput) position(ctx context.Context, o start.OpenedTask, skills []string, planned bool) (int, error) {
	pos := 0

	if i := slices.Index(skills, "plan"); i >= 0 && planned {
		pos = i + 1
	}

	// a run state at a new branch's path is an earlier worktree's, one the
	// same name left behind
	if o.NewBranch {
		return pos, nil
	}

	// a task handed back runs another flow than the one its record and run
	// state saw done, so ship's place is read from the branch when it is sent
	handing, err := branchmeta.Get(ctx, in.Main, o.Branch, branchmeta.Handing)
	if err != nil || handing != "" {
		return pos, err
	}

	last, err := branchmeta.Get(ctx, in.Main, o.Branch, branchmeta.Drive)
	if err != nil {
		return 0, fmt.Errorf("reading where the batch left %s: %w", o.Branch, err)
	}

	if last != "" {
		if i := slices.Index(skills, last); i >= 0 {
			return i + 1, nil
		}
	}

	run, err := in.run(o.Path)
	if err != nil || run == nil {
		return pos, err
	}

	for _, phase := range []string{"plan", "ship"} {
		if s := run.Status(phase); s != "done" && s != "prior" {
			continue
		}

		if i := slices.Index(skills, phase); i >= 0 {
			pos = max(pos, i+1)
		}
	}

	return pos, nil
}

// next sends the task its next element. A branch marked landed or moved is
// caught up before any skill, finish included; finish waits for the base,
// and a branch that conflicts is marked landed and caught up first.
func (in *DriveInput) next(ctx context.Context, r *DriveRun) error {
	wasWaiting, held := r.Phase == atWaiting, r.holdsSlot()

	spike, err := in.spikeDone(ctx, r)
	if err != nil {
		return halt(r.Task.Ref.ID, "finish", err.Error())
	}

	if spike && !r.Finishes {
		in.closeAfterShip(ctx, r)
	}

	skills := in.Skills(r)
	if r.Pos >= len(skills) {
		return in.endAfterChecks(ctx, r, skills)
	}

	skill := skills[r.Pos]

	// a base that halted after saving its plan still leaves a plan-only
	// dependent the plan it designs against
	if b := r.Base; b != nil && b.End != nil && b.End.Code == ui.ExitHalted && !in.planReleased(b) {
		return endWith(baseHalted(r, skill))
	}

	gate := in.gateBase(ctx, r, skill)

	// a drive resumed onto a ship stopped before pr waits for origin, not code
	if skill == "ship" && gate != nil && r.Phase != atParked {
		if run, _ := in.run(r.O.Path); originWait(run) {
			r.ParkedOrigin = true
		}
	}

	if gate != nil && !in.baseReady(ctx, r, gate) {
		if r.Phase != atParked {
			fmt.Fprintf(in.Out, "%s %s: waiting on %s for %s\n",
				in.id(r.Task.Ref.ID), skill, in.id(gate.ID), r.waitsFor())
		}

		in.enter(r, atParked)

		return nil
	}

	if r.Phase == atParked {
		in.enter(r, atRunning)
	}

	r.parkedHead, r.ParkedOrigin = "", false

	if skill == "finish" && r.Base != nil && !r.Base.through() {
		if !wasWaiting {
			fmt.Fprintf(
				in.Out,
				"%s finish: waiting for %s to finish\n",
				in.id(r.Task.Ref.ID),
				in.id(r.Base.Task.Ref.ID),
			)
			in.finishStep(ctx, r.O.Branch, branchmeta.FinishQueued, "waiting for "+r.Base.Task.Ref.ID)
		}

		in.enter(r, atWaiting)

		return nil
	}

	// a finish still waiting stays waiting above, so the record never reads
	// running between two polls; one held on checks stays until finish says
	if wasWaiting && r.checks == nil && r.signWait == nil {
		in.enter(r, atRunning)
	}

	// finish runs here and sends no skill; anything else held back by the
	// cap retries each poll
	if skill != "finish" && !held && !in.slotFree(r) {
		in.Queue(r)

		return nil
	}

	in.unqueue(r)

	if waiting, err := in.discussionTurn(ctx, r); err != nil || waiting {
		if err != nil {
			return halt(r.Task.Ref.ID, skill, err.Error())
		}

		if !r.handing {
			r.handingWho = in.handingWho(ctx, r)
			fmt.Fprintf(in.Out, "%s %s: waiting for the %s turn to end\n", in.id(r.Task.Ref.ID), skill, r.handingWho)
		}

		r.handing = true
		in.begin(ctx, r, drivestore.Work{Step: drivestore.StepTurn, On: "the " + r.handingWho + " turn to end"})
		in.stuckBehind(r, skill)
		in.enter(r, atWaiting)

		return nil
	}

	r.handing = false
	in.unstick(r)

	if r.at(drivestore.StepTurn) {
		in.finishWork(ctx, r, workLeft)
	}

	// a spike merges nothing, so it needs no catchup and no clean merge
	if skill == "finish" && spike {
		return in.finishOrHold(ctx, r)
	}

	// finish tries the merge itself and catches up only a conflict, under
	// the progress rule, so a clean PR merges as it stands
	if skill != "finish" {
		if err := in.markBehind(ctx, r); err != nil {
			return halt(r.Task.Ref.ID, skill, err.Error())
		}
	}

	key, err := in.mark(ctx, r)
	if err == nil && skill == "finish" && key == "" {
		// a finish held on CI or a sign-off reads it again on each tick, and
		// still waits meanwhile
		if !r.at(drivestore.StepCI) && !r.at(drivestore.StepSignOff) {
			in.begin(ctx, r, drivestore.Work{Step: drivestore.StepReady})
		}

		if err := in.readyToMerge(ctx, r); err != nil {
			return err
		}

		key, err = in.mark(ctx, r)
	}

	if err != nil {
		return halt(r.Task.Ref.ID, skill, err.Error())
	}

	switch {
	case key != "":
		skill = "catchup"

		if _, err := in.refreshMoved(ctx, r); err != nil {
			return halt(r.Task.Ref.ID, skill, err.Error())
		}

		if err := in.recordCatchup(ctx, r, key); err != nil {
			return halt(r.Task.Ref.ID, skill, err.Error())
		}
	case skill == "finish":
		return in.finishOrHold(ctx, r)
	}

	return in.send(ctx, r, skill)
}

// spikeDone: a spike report on a branch never pushed closes without a merge;
// a pushed one finishes through its PR.
func (in *DriveInput) spikeDone(ctx context.Context, r *DriveRun) (bool, error) {
	i := slices.Index(in.Skills(r), "ship")
	if i < 0 || r.Pos <= i || finish.TaskSpike(r.O.Path, in.Storage, r.Task.Ref.ID) == "" {
		return false, nil
	}

	pushed, err := gitx.Ref(ctx, in.Main, "refs/remotes/origin/"+r.O.Branch)
	if err != nil {
		return false, fmt.Errorf("reading whether %s was pushed: %w", r.O.Branch, err)
	}

	return pushed == "", nil
}

// closeAfterShip has drive finish a spike its flow does not finish. A spike
// close merges nothing, and the flow's finish entry gates only merges. A
// spike left open keeps its dependents on an empty base. status reads the
// finish record.
func (in *DriveInput) closeAfterShip(ctx context.Context, r *DriveRun) {
	r.Finishes = true
	in.finishStep(ctx, r.O.Branch, branchmeta.FinishQueued, "")
}

// baseReady reports the base's code there for a skill: released, and
// for a ship that parked itself, moved past the head it found empty. A ship
// parked before pr needs the base's branch on origin instead, or the base done.
func (in *DriveInput) baseReady(ctx context.Context, r *DriveRun, b *waitBase) bool {
	through := in.baseThrough(ctx, r, b)
	if r.ParkedOrigin {
		return through || in.onOrigin(ctx, b)
	}

	if through {
		return true
	}

	if !in.baseReleased(ctx, b) {
		return false
	}

	if r.parkedHead == "" {
		return true
	}

	head, err := gitx.Ref(ctx, in.Main, b.ref())

	return err == nil && head != "" && head != r.parkedHead
}

// park holds a ship that stopped on a base without code until the base
// commits, wherever the base runs, or ends it when no base can be read. A
// base that committed between the ship's look and this read gets ship sent
// at once.
func (in *DriveInput) park(ctx context.Context, r *DriveRun, run *state.Run) error {
	b := in.waitBase(ctx, r, run)
	if b != nil && originWait(run) {
		return in.parkForOrigin(ctx, r, b)
	}

	if b == nil {
		return endWith(in.verdict(r.Task, r.Skill, run))
	}

	if in.baseThrough(ctx, r, b) {
		// an outside base can merge between the ship's look and this read: ship
		// goes again once, and a second stop on it ends the task
		if b.run != nil || r.WaitHead == "through" {
			return endWith(in.verdict(r.Task, r.Skill, run))
		}

		r.WaitHead = "through"

		return in.next(ctx, r)
	}

	head, why := in.baseHead(ctx, b)
	if why != "" {
		return halt(r.Task.Ref.ID, r.Skill, why)
	}

	if head != r.WaitHead && in.baseReleased(ctx, b) {
		r.WaitHead = head

		return in.next(ctx, r)
	}

	r.parkedHead, r.WaitHead = head, head
	in.enter(r, atParked)

	fmt.Fprintf(in.Out, "%s ship: waiting on %s for code\n", in.id(r.Task.Ref.ID), in.id(b.ID))

	return nil
}

// parkForOrigin holds a ship that stopped before pr on a base origin lacks
// until the base is pushed or done. A base already there gets ship sent at
// once; the same origin sha stopping it twice ends it, so the two never loop.
func (in *DriveInput) parkForOrigin(ctx context.Context, r *DriveRun, b *waitBase) error {
	r.ParkedOrigin = true

	// a base done is resent to once: a finish deleted its branch, so pr then
	// targets the default branch. A base that ended unpushed stops pr the same
	// way again, and nothing here will push it
	if in.baseThrough(ctx, r, b) {
		if r.WaitHead == "through" {
			where := "ended in this batch"
			if b.run == nil {
				where = "merged"
			}

			return halt(r.Task.Ref.ID, r.Skill,
				fmt.Sprintf("%s %s, yet its pr step still found %s not on origin", in.id(b.ID), where, b.Branch))
		}

		r.WaitHead = "through"

		return in.next(ctx, r)
	}

	sha, why := in.originHead(ctx, b)
	if why != "" {
		return halt(r.Task.Ref.ID, r.Skill, why)
	}

	if sha != "" {
		if r.WaitHead == "origin "+sha {
			why = fmt.Sprintf("its pr step found %s not on origin though origin/%s is at %s",
				b.Branch, b.Branch, sha)
			return halt(r.Task.Ref.ID, r.Skill, why)
		}

		r.WaitHead = "origin " + sha

		return in.next(ctx, r)
	}

	r.parkedHead = ""
	in.enter(r, atParked)

	fmt.Fprintf(in.Out, "%s ship: waiting on %s for origin\n", in.id(r.Task.Ref.ID), in.id(b.ID))

	return nil
}

// onOrigin reports b's branch on origin, read as f10 pr base --origin reads
// it: the base's own push from its worktree updates this shared ref.
func (in *DriveInput) onOrigin(ctx context.Context, b *waitBase) bool {
	sha, why := in.originHead(ctx, b)

	return why == "" && sha != ""
}

// originHead is origin's copy of b's branch, "" when origin lacks it, and why
// when git cannot say.
func (in *DriveInput) originHead(ctx context.Context, b *waitBase) (string, string) {
	sha, err := gitx.Ref(ctx, in.Main, "refs/remotes/origin/"+b.Branch)
	if err != nil {
		return "", "reading origin/" + b.Branch + ": " + err.Error()
	}

	return sha, ""
}

// originWait is a ship stopped before pr on a base origin lacks: a wait whose
// leaf is a pr entry, where the implement guard's wait is on the base's code.
func originWait(run *state.Run) bool {
	return run != nil && run.Wait != "" && state.Stopped(run.Ship) && flow.Parse(run.Leaf).Step == "pr"
}

// waitsFor names what a parked task waits on its base for.
func (r *DriveRun) waitsFor() string {
	if r.ParkedOrigin {
		return "origin"
	}

	return "code"
}

// baseHalted ends a dependent whose base halted after releasing it, at the
// boundary before skill: its work stays on its branch.
func baseHalted(r *DriveRun, skill string) driveResult {
	id, base := r.Task.Ref.ID, r.Base.Task.Ref.ID
	reason := fmt.Sprintf("base %s halted, its work stays on %s", base, r.O.Branch)

	return driveResult{
		Row:    "halted: base " + base + " halted",
		Code:   ui.ExitHalted,
		Lines:  []string{fmt.Sprintf("%s halted before %s: %s", id, skill, reason)},
		Skill:  skill,
		Reason: reason,
		Base:   base,
	}
}

// skillPrompt: plan is bare and ship names only a non-default flow, since
// driven mode takes every gap on its default and reuses a saved plan; every
// skill but plan and ship takes a bundle's lead, which finds the branch.
func skillPrompt(
	ed edition.Edition, skill, id string, dep *launch.Dependency, fl runplan.ShipFlow, finishing bool,
) string {
	var p string

	if skill != "plan" && skill != "ship" {
		id, _, _ = strings.Cut(id, ref.Separator)
	}

	switch skill {
	case "ship":
		p = ed.Skill("ship") + " " + fl.Word() + id
	case "catchup":
		p = nextaction.Catchup.For(ed, "") // it catches up the branch its session stands on, and takes no id
	default:
		p = ed.Skill(skill) + " " + id
	}

	if dep != nil && (skill == "plan" || skill == "ship") {
		p += " && " + launch.DependencyClause(id, dep)
	}

	if finishing && skill == "ship" {
		p += " && " + finishClause(ed)
	}

	return launch.Driven(p)
}

// finishClause tells a driven ship that drive finishes the task after it. The
// driven mode's prose names the edition there, so the clause does too.
func finishClause(ed edition.Edition) string {
	return ed.CLI() + " finishes it after ship and removes this worktree"
}

// onProfile is the open line's tail naming the profile a fresh agent
// started on, "" for the kind's default or an agent left as it was.
func onProfile(o start.OpenedTask) string {
	if !o.Fresh || o.Profile.IsDefault() {
		return ""
	}

	return " on " + o.Profile.Short()
}

// discussionTurn holds a handed-over task's first skill while the agent of
// the turn that handed it over works: a discussion's, or the task's own pane
// that ran f10 resume. A skill attached to that turn would read as a stop
// with no report. At rest, the mark goes, and a hand-back is noted.
func (in *DriveInput) discussionTurn(ctx context.Context, r *DriveRun) (bool, error) {
	var marked []branchmeta.Key

	for _, k := range []branchmeta.Key{branchmeta.Discuss, branchmeta.Handing} {
		v, err := branchmeta.Get(ctx, in.Main, r.O.Branch, k)
		if err != nil {
			return false, err
		}

		if v != "" {
			marked = append(marked, k)
		}
	}

	if len(marked) == 0 {
		return false, nil
	}

	ws, _, err := in.look(ctx, r)
	if err != nil {
		return false, err
	}

	if ws.Status == agentctl.StatusWorking {
		return true, nil
	}

	for _, k := range marked {
		if err := branchmeta.UnsetIfSet(ctx, in.Main, r.O.Branch, k); err != nil {
			return false, err
		}

		r.handedBack = r.handedBack || k == branchmeta.Handing
	}

	return false, nil
}

// dropHanding clears a hand-back mark the drive leaves before the pane
// rested. A later start would read the mark as its own hand-back, so it
// would skip the stall refusal and forget where the last batch left off.
func (in *DriveInput) dropHanding(ctx context.Context, r *DriveRun) {
	if branch := cmp.Or(r.O.Branch, r.backOn); branch != "" {
		_ = branchmeta.UnsetIfSet(ctx, in.Main, branch, branchmeta.Handing) // best effort on the way out
	}
}

// handingWho names whose turn a handed-over task waits on, for its line.
func (in *DriveInput) handingWho(ctx context.Context, r *DriveRun) string {
	if branchmeta.Out(ctx, in.Main, r.O.Branch, branchmeta.Handing) != "" {
		return "pane's own"
	}

	return "discussion's"
}

// outsideStack takes finish off a task stacked on a base the drive does not
// hold: finish refuses a PR stacked on an unmerged branch, and only a listed
// base parks it until that base lands, so the task ends at its PR.
func outsideStack(r *DriveRun, o start.OpenedTask, fl runplan.ShipFlow, planOnly bool) (runplan.ShipFlow, string) {
	if r.Base != nil || o.Dep == nil || !fl.Finishes || planOnly {
		return fl, ""
	}

	fl.Finishes = false

	return fl, fmt.Sprintf(
		"no finish: stacked on %s, which this batch does not hold; finish %s first, then %s",
		o.Dep.Task, o.Dep.Task, nextaction.Finish.For(edition.Process(), r.Task.Ref.ID),
	)
}
