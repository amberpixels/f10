package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktree"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// A drive's record, under the storage root, is what a rerun of the same
// command picks up; its leases make a second drive, or `f10 finish`, skip or
// refuse a task it holds.

// healFinished settles a stopped drive's open rows whose task finished
// outside it, on screen always and on disk when the lease is free.
func healFinished(root string, rec *drivestore.Record, finished func(string) bool) {
	if finished == nil {
		return
	}

	hit := map[string]bool{}

	for i := range rec.Tasks {
		if t := &rec.Tasks[i]; !drivectl.RowDone(*t) && finished(t.ID) {
			hit[t.ID] = true
			drivectl.SetFinished(t)
		}
	}

	if len(hit) > 0 {
		_ = drivectl.MarkFinished(root, rec.Number, func(t drivestore.Task) bool { return hit[t.ID] })
	}
}

// recordArgs is the command line a record is matched on: the flags that only
// tune a drive dropped, since none of them names another drive.
func recordArgs(argv []string) []string {
	var out []string

	for i := 0; i < len(argv); i++ {
		tok := strings.TrimSpace(argv[i])
		name, _, inline := strings.Cut(tok, "=")

		if tok == "" {
			continue
		}

		if f, ok := drivectl.DriveFlagNamed(name); ok && f.Tunes {
			if f.Value != "" && !inline {
				i++
			}

			continue
		}

		out = append(out, tok)
	}

	return out
}

// edition is the batch's, cuts included: its record's, else this process's
// with no record.
func (in *DriveInput) edition() edition.Edition {
	if in.Rec == nil {
		return edition.Process()
	}

	return edition.Of(in.Rec.Edition).WithCuts(in.Rec.CutSkills, nil)
}

// openRecord folds the record's kept answers under the ones given now; a
// root of "" keeps no record.
func (in *DriveInput) openRecord(tasks []DriveTask) error {
	in.Parallel = cmp.Or(in.Args.Parallel, in.DefaultParallel)

	if in.Root == "" {
		return nil
	}

	// before the kept answers join the ones given now
	in.launched = in.Args.Resume == 0 && len(in.Args.Answers) == 0

	var err error

	switch {
	case in.Args.Resume > 0:
		in.Rec, err = drivestore.Read(in.Root, in.Args.Resume)
		if err == nil && in.Rec.Cancelled != nil {
			err = fmt.Errorf(
				"batch %d was stopped for good: run its "+edition.CLI()+" start line again to start a new one",
				in.Rec.Number,
			)
		}
	default:
		in.Rec, err = drivestore.Find(in.Root, recordArgs(in.Argv))
	}

	if err != nil {
		return err
	}

	fresh := in.Rec == nil
	if fresh {
		in.Rec = &drivestore.Record{
			Created:   in.Now(),
			Args:      recordArgs(in.Argv),
			Flow:      in.Args.Flow,
			Agent:     in.Args.Agent,
			Edition:   edition.Process().Name(),
			CutSkills: edition.Process().CutSkills(),
			Session:   in.Session,
			Parallel:  in.Parallel,
			PlanOnly:  in.Args.PlanOnly,
		}

		// the profile is the task's own as typed, and the bases are the settled ones
		for _, t := range tasks {
			in.Rec.Tasks = append(in.Rec.Tasks, drivestore.Task{
				ID: t.Ref.Label() + worktree.SuffixOf(t.Suffix), Agent: t.typedProfile, After: t.Base, Join: t.Join,
			})
		}

		if err := drivestore.Create(in.Root, in.Rec); err != nil {
			return err
		}
	}

	own, err := drivestore.Acquire(in.Root, drivestore.DriveKey(in.Rec.Number), in.Rec.Number)
	if held := (drivestore.HeldError{}); errors.As(err, &held) {
		return fmt.Errorf("batch %d is running (pid %d): "+edition.CLI()+" stop %s stops it", in.Rec.Number,
			held.Holder.PID, CommandID(in.Root, in.Rec))
	}

	if err != nil {
		return err
	}

	in.own = own

	// the daemon's batch has this from TuneAttach, when the line was typed
	if in.launched && !fresh && !in.DaemonRun {
		in.save(func(rec *drivestore.Record) { rec.Launched = in.Now() })
	}

	// a launch that reports to a pane makes it the batch's reporting pane.
	// A resume keeps the recorded one, because it starts from no pane
	if in.launched {
		if in.Pane != in.Rec.Pane {
			in.save(func(rec *drivestore.Record) { rec.Pane = in.Pane })
		}
	}

	// the mode is read at every take-up, so a changed setting applies from
	// the next resume
	if in.Reports != in.Rec.Reports {
		in.save(func(rec *drivestore.Record) { rec.Reports = in.Reports })
	}

	// a drive process serves this one batch, so it runs as the batch's
	// edition, whichever client resumed it
	edition.SetProcess(in.edition())

	// and reads and writes that edition's sessions and asks
	if in.Dirs != nil {
		in.StateDir, in.InboxDir = in.Dirs(in.edition())
	}

	// this process reads every task from its branch, so a resume asked of
	// the one before it is already served
	if slices.ContainsFunc(in.Rec.Tasks, func(t drivestore.Task) bool { return t.Resume }) {
		in.save(func(rec *drivestore.Record) {
			for i := range rec.Tasks {
				rec.Tasks[i].Resume = false
			}
		})
	}

	// a step under way was the last process's, which nobody works on now
	if slices.ContainsFunc(in.Rec.Tasks, func(t drivestore.Task) bool { return t.Work != nil }) {
		in.save(func(rec *drivestore.Record) {
			for i := range rec.Tasks {
				rec.Tasks[i].Work = nil
			}
		})
	}

	// a batch running again has not ended; a task's halt stays until the
	// batch sends that task something
	asks.ClearEndNotices(in.InboxDir, in.Root, in.Rec.Number)

	// the drive keeps the cap it started with, unless this run passes one
	in.Parallel = cmp.Or(in.Args.Parallel, in.Rec.Parallel, in.DefaultParallel)
	if in.Rec.Parallel != in.Parallel {
		in.save(func(rec *drivestore.Record) { rec.Parallel = in.Parallel })
	}

	// an answer kept from a run that stopped before taking it goes first,
	// and one given now for the same task replaces it
	kept := make([]string, 0, len(in.Rec.Answers))

	for _, key := range slices.Sorted(maps.Keys(in.Rec.Answers)) {
		text := in.Rec.Answers[key]
		if key == "" {
			if !slices.ContainsFunc(in.Args.Answers, func(a string) bool {
				_, _, keyed := keyedAnswer(a, tasks)

				return !keyed
			}) {
				kept = append(kept, text)
			}

			continue
		}

		if !slices.ContainsFunc(in.Args.Answers, func(a string) bool {
			id, _, keyed := keyedAnswer(a, tasks)

			return keyed && strings.EqualFold(id, key)
		}) {
			kept = append(kept, key+"="+text)
			in.keptAnswers = append(in.keptAnswers, key)
		}
	}

	in.Args.Answers = append(kept, in.Args.Answers...)

	return nil
}

// recordLaunch: a --resume (a drained drive, a drive resuming itself) and an
// --answer relayed from another session are nobody's launch.
func (in *DriveInput) recordLaunch() error {
	if !in.launched || in.Rec == nil {
		return nil
	}

	return state.AppendLaunch(in.StateDir, in.Session,
		state.Launch{Kind: state.LaunchDrive, Value: strconv.Itoa(in.Rec.Number)})
}

// save applies change to the record. A failed write is a line, never a
// halt: the branch keeps the position, the record what it cannot.
func (in *DriveInput) save(change func(*drivestore.Record)) {
	if in.Rec == nil {
		return
	}

	rec, err := drivestore.Update(in.Root, in.Rec.Number, change)
	if err != nil {
		fmt.Fprintf(in.Out, "  recording batch %d: %v\n", in.Rec.Number, err)

		return
	}

	in.Rec = rec
}

func (in *DriveInput) saveTask(r *DriveRun, change func(*drivestore.Task)) {
	ids := rowNames(r.Task)

	in.save(func(rec *drivestore.Record) {
		for _, id := range ids {
			if t := rec.Task(id); t != nil {
				change(t)

				return
			}
		}
	})

	for _, id := range ids {
		if in.Rec == nil {
			break
		}

		if t := in.Rec.Task(id); t != nil {
			in.showWork(r, t)

			break
		}
	}
}

func (in *DriveInput) savePending(taken *drivestore.Answer) {
	in.save(func(rec *drivestore.Record) {
		rec.Answers, rec.AnswerAsks = in.Answers.Pending(), in.Answers.PendingAsks()

		if taken != nil {
			rec.Answered = append(rec.Answered, *taken)
		}
	})
}

func (in *DriveInput) took(id, skill, text string) {
	if in.Rec != nil {
		in.savePending(&drivestore.Answer{Task: id, Skill: skill, Text: text, At: in.Now()})
	}
}

// refreshRecord reads the drive's record again, for a cancel or a new cap
// written since; a failed read keeps the one it has.
func (in *DriveInput) refreshRecord() {
	if in.Rec == nil {
		return
	}

	rec, err := drivestore.Read(in.Root, in.Rec.Number)
	if err != nil {
		return
	}

	in.Rec = rec

	// a rerun attached to this live drive writes its new cap here
	if rec.Parallel > 0 {
		in.Parallel = rec.Parallel
	}
}

// leaseKey is a task's lease: its lead id, so two attempts at one task are
// one owner's.
func leaseKey(task DriveTask) string { return task.Ref.Head().ID }

// lease takes the task's lease, or shares one this drive already holds
// for another attempt at the same task. Held elsewhere, it says who holds it.
func (in *DriveInput) lease(r *DriveRun) (string, bool) {
	if in.Root == "" {
		return "", true
	}

	key := leaseKey(r.Task)
	if _, ok := in.leases[key]; ok {
		return "", true
	}

	l, err := drivestore.Acquire(in.Root, key, in.Rec.Number)
	if held := (drivestore.HeldError{}); errors.As(err, &held) {
		return "owned by " + held.Holder.String(), false
	}

	if err != nil {
		return err.Error(), false
	}

	in.leases[key] = l

	return "", true
}

// unlease releases the task's lease once no other run of this drive on the
// same task is still going.
func (in *DriveInput) unlease(r *DriveRun, runs []*DriveRun) {
	key := leaseKey(r.Task)

	l, ok := in.leases[key]
	if !ok {
		return
	}

	if slices.ContainsFunc(runs, func(o *DriveRun) bool {
		return o != r && o.End == nil && leaseKey(o.Task) == key
	}) {
		return
	}

	l.Release()
	delete(in.leases, key)
}

// releaseAll drops every lease the drive still holds, its own last.
func (in *DriveInput) releaseAll() {
	for key, l := range in.leases {
		l.Release()
		delete(in.leases, key)
	}

	in.own.Release()
}

func (in *DriveInput) number() int {
	if in.Rec == nil {
		return 0
	}

	return in.Rec.Number
}

func (in *DriveInput) resumeLine() string {
	if in.Rec != nil {
		return nextaction.Resume.For(in.edition(), CommandID(in.Root, in.Rec))
	}

	return resumeCommand(in.edition(), in.Argv)
}

// DrivesShown is how many records status --batches lists without --all,
// newest first.
const DrivesShown = 20

// DriveList prints the records, newest first. finished reports a row's task
// finished outside its drive, again one that runs since its halt. A nil one
// checks nothing.
func DriveList(
	ctx context.Context,
	w io.Writer,
	links *render.TaskLinks,
	project, root string,
	all bool,
	finished func(row string) bool,
	again RunsAgain,
) error {
	recs, err := drivestore.List(root)
	if err != nil {
		return err
	}

	if len(recs) == 0 {
		fmt.Fprintln(w, "no batches recorded")

		return nil
	}

	more := 0
	if !all && len(recs) > DrivesShown {
		more, recs = len(recs)-DrivesShown, recs[:DrivesShown]
	}

	var ids []string
	for _, rec := range recs {
		for _, t := range rec.Tasks {
			ids = append(ids, t.ID)
		}
	}

	links.Load(ctx, project, ids...)

	for i, rec := range recs {
		if i > 0 {
			fmt.Fprintln(w)
		}

		holder, running := drivestore.Probe(root, drivestore.DriveKey(rec.Number))
		if !running {
			healFinished(root, rec, finished)
		}

		status := "stopped"

		switch {
		case rec.Cancelled != nil && running:
			status = "cancelled, stopping (pid " + strconv.Itoa(holder.PID) + ")"
		case rec.Cancelled != nil:
			status = "cancelled"
		case running && rec.Pane != "" && rec.Reports == facts.ReportsPane && !BatchFollowed(root, rec.Number):
			status = "running (pid " + strconv.Itoa(holder.PID) + "), reports to pane " + rec.Pane
		case running && rec.Pane != "" && !BatchFollowed(root, rec.Number):
			status = "running (pid " + strconv.Itoa(holder.PID) + "), shown on the status line"
		case running && !BatchFollowed(root, rec.Number):
			status = "running (pid " + strconv.Itoa(holder.PID) + "), not followed: " +
				nextaction.Follow.For(edition.Process(), "") + " follows it"
		case running:
			status = "running (pid " + strconv.Itoa(holder.PID) + ")"
		case rec.Done():
			status = "done"
		}

		fmt.Fprintf(w, "batch %d  %s  %s\n", rec.Number, rec.Created.Local().Format(time.DateTime), status)
		fmt.Fprintf(w, "  "+edition.CLI()+" start %s\n", strings.Join(rec.Args, " "))

		if at := rec.RestartedAt; at != nil {
			fmt.Fprintf(w, "  resumed after a daemon restart at %s\n", at.Local().Format(time.DateTime))
		}

		nodes := make([]tasktree.Node, len(rec.Tasks))
		for j, t := range rec.Tasks {
			id := links.ID(project, t.ID) + ":"

			standing := taskStanding(t, running, rec.Tasks, drivectl.JoinPlanned(drivectl.PlanOnly(rec), root))
			if rec.Cancelled == nil && again.again(t.ID, t.HaltedAt()) {
				standing = "running outside the batch: " +
					nextaction.Resume.For(edition.Of(rec.Edition), ref.TypedLead(t.ID)) + " takes it back in"
			}

			nodes[j] = tasktree.Node{Cells: []tasktree.Cell{
				{Text: t.ID + ":", Render: func(string) string { return id }},
				{Text: standing},
			}}
		}

		if err := (tasktree.Tree{Indent: "  ", Hang: true, Align: true}).Write(w, nodes); err != nil {
			return err
		}
	}

	if more > 0 {
		fmt.Fprintf(w, "\n%d older batches not shown: --all lists them\n", more)
	}

	return nil
}

// BatchFollowed reports whether a client follows batch n's live log: a
// start, a resume, status --follow or daemon logs -f.
func BatchFollowed(root string, n int) bool {
	return batchFollowedIn(daemon.RunDir(), root, n)
}

func batchFollowedIn(dir, root string, n int) bool {
	log := daemon.FindLog(dir, root, n)

	return log != "" && daemon.Followed(log)
}

// RowFinishedFor checks a record's row, an id as typed, by FinishedTask. Drive,
// status and the board share that rule, so a stated open issue is never
// finished. A row that names no task, or a git error, reads as unfinished,
// because a wrong yes hides a halt.
func RowFinishedFor(ctx context.Context, t *target.Target) func(string) bool {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	tr := stack.TrackerFor(t)
	seen := map[string]bool{} // a task several records list is checked once

	return func(row string) bool {
		id, _ := ref.SplitSuffix(row)
		if done, ok := seen[id]; ok {
			return done
		}

		seen[id] = false

		r, err := t.Reference(ctx, id)
		if err != nil {
			return false
		}

		head := r.Head()
		seen[id] = finishedLazily(tr.Storage, head.ID,
			func() (bool, error) { return stack.HasTaskBranch(ctx, main, head.ID) },
			func() tasksource.TaskInfo {
				info, _ := tr.Info(ctx, head) // an unread tracker leaves the archive to decide

				return info
			})

		return seen[id]
	}
}

// finishedLazily is FinishedTask with its reads made lazily: the tracker is
// asked only when no branch or live plan already decides.
func finishedLazily(root storage.Root, id string, branched func() (bool, error), info func() tasksource.TaskInfo) bool {
	if b, err := branched(); err != nil || b {
		return false
	}

	var ti tasksource.TaskInfo
	if !root.PlanLive(id) {
		ti = info()
	}

	return stack.FinishedTask(ti, root, id, false)
}

// taskStanding is a task's row in a batch listing. planned is JoinPlanned's.
func taskStanding(t drivestore.Task, running bool, tasks []drivestore.Task, planned func(string) bool) string {
	d, doing := t.Doing()

	switch waits := drivectl.JoinWaits(t, tasks, planned); {
	case t.Outcome != nil:
		return t.Outcome.Row
	case len(waits) > 0 && t.Skill == "" && (t.Phase == "" || t.Phase == drivestore.PhasePending):
		return "waiting " + drivectl.JoinWaitPhrase(waits, planned != nil)
	case running && t.Stuck != "":
		return strings.TrimSpace(skillWord(t.Skill) + " stuck: " + t.Stuck)
	case running && doing:
		return d.SlowLine(time.Now())
	case running && t.Resent != "" && t.Skill != "":
		return skillWord(t.Skill) + " " + t.Resent
	case running && t.Skill == "ci":
		return "triaging checks"
	case running && t.Skill == "catchup":
		return skillWord(t.Skill)
	case running && t.Skill != "":
		return "running " + t.Skill
	case t.Skill != "":
		return "stopped at " + skillWord(t.Skill)
	}

	return "not reached"
}

// skillWord is a skill as a listing names it. A catchup is a step of f10's
// own, so a person reads what it does.
func skillWord(skill string) string {
	if skill == "catchup" {
		return "catching up with its base"
	}

	return skill
}

// DriveCancel marks drive n cancelled: a live drive stops prompting at its
// next poll; worktrees, branches and agents stay as they are.
func DriveCancel(w io.Writer, root string, n int, now time.Time) error {
	rec, err := drivestore.Update(root, n, func(r *drivestore.Record) {
		if r.Cancelled == nil {
			r.Cancelled = &now
		}
	})
	if err != nil {
		return err
	}

	ids := make([]string, 0, len(rec.Tasks))
	for _, t := range rec.Tasks {
		ids = append(ids, t.ID)
	}

	if holder, running := drivestore.Probe(root, drivestore.DriveKey(n)); running {
		fmt.Fprintf(w, "batch %d stopped (%s): pid %d stops at its next poll, after any finish it is running\n",
			rec.Number, strings.Join(ids, ", "), holder.PID)

		return nil
	}

	fmt.Fprintf(w, "batch %d stopped (%s): it was not running\n", rec.Number, strings.Join(ids, ", "))

	return nil
}
