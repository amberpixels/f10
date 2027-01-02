package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/buildinfo"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// WriteDaemonStatus prints what the daemon runs and watches.
func WriteDaemonStatus(ctx context.Context, w io.Writer, links *render.TaskLinks, rep daemon.Status) {
	fmt.Fprintf(w, "pid      %d\nversion  %s\nsince    %s\nbatches  %d\nwatching %d\n", rep.PID, rep.Version,
		rep.Started.Local().Format(time.DateTime), len(rep.Runs), len(rep.Watches))

	if r := rep.Refresh; r != nil {
		fmt.Fprintf(w, "%s\n", r)
	}

	writeDrain(w, rep.Drain)

	switch r := rep.Remote; {
	case r.Addr != "":
		fmt.Fprintf(w, "remote   %s\n", remoteLine(r.URL, r.Addr, r.HTTPSReason))
	case r.Enabled:
		fmt.Fprintf(w, "remote   not listening: %s\n", r.Reason)
	}

	for _, r := range rep.Runs {
		fmt.Fprintf(w, "\n%s\n", driveTitle(r))
		fmt.Fprintf(w, "  pid    %d, since %s\n  log    %s\n", r.PID, r.Since.Local().Format(time.DateTime), r.Log)

		if r.Drive == 0 {
			continue
		}

		if rec, err := drivestore.Read(r.Root, r.Drive); err == nil {
			// each drive's ids resolve under its own project, since the
			// daemon runs drives for several
			project := ""
			if links.On {
				project = target.ProjectOf(ctx, r.Dir)
			}

			ids := make([]string, 0, len(rec.Tasks))
			for _, t := range rec.Tasks {
				ids = append(ids, t.ID)
			}

			links.Load(ctx, project, ids...)

			for _, t := range rec.Tasks {
				standing := taskStanding(t, true, rec.Tasks, drivectl.JoinPlanned(drivectl.PlanOnly(rec), r.Root))
				fmt.Fprintf(w, "  %s %s\n", render.PadRight(links.ID(project, t.ID), 6), standing)
			}
		}
	}

	for _, wt := range rep.Watches {
		fmt.Fprintf(w, "\n%s: watched\n", projectName(wt.Root))

		switch {
		case !wt.Since.IsZero():
			fmt.Fprintf(w, "  pass   running since %s (%s)\n",
				wt.Since.Local().Format(time.DateTime), time.Since(wt.Since).Round(time.Second))
		case wt.Last.IsZero():
			fmt.Fprintln(w, "  pass   first one running")
		default:
			fmt.Fprintf(w, "  pass   last %s, exit %d\n", wt.Last.Local().Format(time.DateTime), wt.Exit)
		}

		fmt.Fprintf(w, "  log    %s\n", wt.Log)
	}
}

// writeDrain prints what a stopping daemon waits for, and nothing for one
// that runs on or is too old to say.
func writeDrain(w io.Writer, d *daemon.Drain) {
	if d == nil {
		return
	}

	fmt.Fprintf(w, "stopping since %s, until %s at the latest\n",
		d.Since.Local().Format(time.DateTime), d.Until.Local().Format(time.DateTime))

	for _, c := range d.Calls {
		fmt.Fprintf(w, "  waits for %s, since %s (%s)\n",
			c.Name, c.Since.Local().Format(time.DateTime), time.Since(c.Since).Round(time.Second))
	}
}

func driveTitle(r daemon.Run) string {
	project := projectName(r.Root)
	if r.Drive == 0 {
		return project + ": batch starting"
	}

	return fmt.Sprintf("%s: batch %d", project, r.Drive)
}

func projectName(root string) string {
	if project := filepath.Base(root); project != storage.DirName {
		return project
	}

	return filepath.Base(filepath.Dir(root))
}

// RecordKey is the key the daemon attaches a drive's arguments by: its
// record's command line, "" for a drive given answers or a resume, which
// starts or names its own.
func RecordKey(argv []string) string {
	a, err := drivectl.ParseDriveArgs(argv)
	if err != nil || len(a.Answers) > 0 || a.Resume > 0 {
		return ""
	}

	return drivestore.Key(recordArgs(argv))
}

// Stay is how a start through the daemon stays with its batch.
type Stay int

const (
	// Follow prints the drive's progress until the drive ends, and Ctrl+C
	// stops only the following.
	Follow Stay = iota
	// Report returns once the daemon numbered the batch, which then reports
	// its end, halts and asks to the starting pane.
	Report
	// HandOver returns once the daemon has the drive: a start inside a
	// discussion's worktree, whose agent the drive prompts once this turn ends.
	HandOver
)

// StayFor is how a start stays: following from a plain terminal or with
// --follow, else reported to the agent pane it came from.
func StayFor(a drivectl.DriveArgs, pane string) Stay {
	if a.Follow || pane == "" {
		return Follow
	}

	return Report
}

// ThroughDaemon runs the drive in the daemon, staying with it as stay says.
func ThroughDaemon(
	ctx context.Context, w io.Writer, t *target.Target, argv []string, a drivectl.DriveArgs, stay Stay,
) error {
	dir, ver := daemon.RunDir(), buildinfo.Version()

	// --after-refresh (ignored since daemons hand over at once) and --follow
	// are this client's alone, so the batch's record never holds them
	argv = slices.DeleteFunc(
		slices.Clone(argv),
		func(s string) bool { return s == "--after-refresh" || s == "--follow" },
	)

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getwd: %w", err)
	}

	req := daemon.DriveCall{
		Args: argv,
		Dir:  cwd,
		Env:  daemon.DriveEnv(os.Environ(), t.Effective.BatchEnv),
	}

	// before any branch: a resume names its record and a rerun's --parallel
	// reaches the running batch whether or not this client follows it
	req.Resume = TuneAttach(w, t.Layout.StorageRoot.Path(), argv, a)

	if stay == Report {
		req.Env = append(req.Env, daemon.ReportPaneEnv+"="+agenthost.Here().Slot)
	}

	if stay != Follow {
		info, err := daemon.Ensure(ctx, dir, ver)
		if err != nil {
			return err
		}

		drivectl.WatchProject(ctx, w, t)

		rep, err := runOrQueue(ctx, dir, ver, info, req)
		if err != nil {
			return err
		}

		if rep.Queued {
			handingLine(w, info, ver)

			return nil
		}

		n := rep.Drive
		if n == 0 {
			n = awaitNumber(ctx, dir, rep.Log)
		}

		// a batch that never numbered itself refused before it began: its log
		// says why, and the exit code goes back as following would return it
		if stay == Report && n == 0 {
			exit, err := TailLog(ctx, w, rep.Log)
			if err != nil {
				return err
			}

			if exit.Code != 0 {
				return cli.Exit("", exit.Code)
			}

			return nil
		}

		if stay == Report {
			if rep.Attach {
				fmt.Fprintln(w, "the daemon already runs this batch")
			}

			fmt.Fprintf(
				w,
				"batch %d runs in the "+edition.CLI()+" daemon, %s: %s follows it\n",
				n,
				reportsLine(t.Effective.Reports),
				startedLogsHint(t.Layout.StorageRoot.Path(), n, a),
			)

			return nil
		}

		fmt.Fprintf(
			w,
			"batch %d runs in the "+edition.CLI()+" daemon; this agent gets its first prompt once this turn ends: "+
				"%s follows it\n",
			n,
			startedLogsHint(t.Layout.StorageRoot.Path(), n, a),
		)

		return nil
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	// a task the drive leaves unfinished is watched once the drive ends
	drivectl.WatchProject(ctx, w, t)

	return followDrive(ctx, w, dir, ver, t.Layout.StorageRoot.Path(), req, nil)
}

// TuneAttach writes a given --parallel, and that the start was typed again,
// into the record. A running batch the daemon attaches to reads only that,
// never the line. It returns the record to attach by, none when answers need
// a process of their own.
func TuneAttach(w io.Writer, root string, argv []string, a drivectl.DriveArgs) int {
	if a.Parallel > 0 {
		setDriveParallel(w, root, argv, a)
	}

	if len(a.Answers) > 0 {
		return 0
	}

	if a.Resume == 0 {
		setDriveLaunched(w, root, argv, a)
	}

	return a.Resume
}

// setDriveLaunched notes in the record this command line picks up that it was
// typed again. Over a running batch the same line can be there to follow it or
// to change its cap, so only the bare line of a single task counts. With
// several, nobody said which of them they want back in Now.
func setDriveLaunched(w io.Writer, root string, argv []string, a drivectl.DriveArgs) {
	rec, err := drivestore.Find(root, recordArgs(argv))
	if err != nil || rec == nil {
		return
	}

	if _, running := drivestore.Probe(root, drivestore.DriveKey(rec.Number)); running &&
		(a.Follow || a.Parallel > 0 || len(rec.Tasks) > 1) {
		return
	}

	now := time.Now()

	if _, err := drivestore.Update(root, rec.Number, func(r *drivestore.Record) { r.Launched = now }); err != nil {
		fmt.Fprintf(w, "  recording batch %d's start: %v\n", rec.Number, err)
	}
}

// setDriveParallel writes a given --parallel into the record --resume names
// or this command line picks up; with none, the new drive records it itself.
func setDriveParallel(w io.Writer, root string, argv []string, a drivectl.DriveArgs) {
	var (
		rec *drivestore.Record
		err error
	)

	if a.Resume > 0 {
		rec, err = drivestore.Read(root, a.Resume)
	} else {
		rec, err = drivestore.Find(root, recordArgs(argv))
	}

	if err != nil || rec == nil || rec.Parallel == a.Parallel {
		return
	}

	if _, err := drivestore.Update(
		root,
		rec.Number,
		func(r *drivestore.Record) { r.Parallel = a.Parallel },
	); err != nil {
		fmt.Fprintf(w, "  recording batch %d's --parallel: %v\n", rec.Number, err)
	}
}

// followDrive follows the drive until it exits, into the next daemon when
// an upgrade drained it, and through its asks into the run an answer
// resumes. root is the storage root the daemon keys the drive's logs by.
// spawn starts a daemon, and nil is this binary's.
func followDrive(
	ctx context.Context,
	w io.Writer,
	dir, ver, root string,
	req daemon.DriveCall,
	spawn func(context.Context) error,
) error {
	// handed is this command having said it waits for the newer daemon
	follow, handed := false, false

	for {
		e := &daemon.Ensurer{
			Dir:     dir,
			Version: ver,
			Follow:  follow,
			Spawn:   spawn,
			Draining: func(old string) {
				fmt.Fprintf(
					w,
					"replacing "+edition.CLI()+" daemon %s with %s: its batches stop at their next tick\n",
					old,
					ver,
				)
			},
			Kept: func(running string) {
				fmt.Fprintf(
					w,
					"the "+edition.CLI()+" daemon runs %s, not this %s: "+edition.CLI()+" daemon stop replaces it\n",
					running,
					ver,
				)
			},
			Waiting: func(line string) {
				if !handed {
					fmt.Fprintln(w, line)
				}
			},
		}

		info, err := e.Ensure(ctx)
		if err != nil {
			return err
		}

		// a call with no key could not attach to the run the next daemon
		// starts from the queue, so it waits for that daemon instead
		if info.Stopping && req.Resume == 0 && RecordKey(req.Args) == "" {
			follow = true

			continue
		}

		rep, err := runOrQueue(ctx, dir, ver, info, req)
		if err != nil {
			return err
		}

		if rep.Queued {
			handingLine(w, info, ver)

			handed = true

			// a handover begun after the hello: with no key, asking again would
			// start a second run, so this command stops following
			if req.Resume == 0 && RecordKey(req.Args) == "" {
				fmt.Fprintln(w, "this command cannot follow it there: "+edition.CLI()+" status --follow does")

				return cli.Exit("", daemon.ExitDrained)
			}

			// the newer daemon starts it under the same key, so asking again
			// once that daemon listens attaches to it
			follow = true

			continue
		}

		if rep.Attach {
			fmt.Fprintln(w, "following the batch the daemon already runs")
		}

		exit, err := followAsks(ctx, w, dir, root, rep.Log)
		if errors.Is(err, context.Canceled) {
			return cli.Exit("", 130)
		}

		if err != nil {
			return err
		}

		resumed := exit.Reason == daemon.ReasonUpgrade || exit.Reason == daemon.ReasonResumed

		switch {
		case exit.Code == 0:
			return nil
		case exit.Code != daemon.ExitDrained && exit.Code != daemon.ExitResume:
			return cli.Exit("", exit.Code)
		case !resumed || exit.Drive == 0:
			fmt.Fprintf(w, "batch %d stopped with the "+edition.CLI()+" daemon: %s goes on\n",
				exit.Drive, resumeHint(root, exit.Drive))

			return cli.Exit("", exit.Code)
		}

		// the drive runs again, after an upgrade in the new daemon: follow
		// it there, whatever that daemon's version
		follow = true
		req = daemon.ResumeCall(req.Dir, req.Env, exit.Drive)
	}
}

// numberWait bounds how long a start that does not follow waits for its
// batch's number, which the drive writes once it holds its record.
var numberWait = 15 * time.Second

// awaitNumber is the number of the drive writing log, 0 if it has none by
// numberWait.
func awaitNumber(ctx context.Context, dir, log string) int {
	deadline := time.Now().Add(numberWait)

	for {
		if n := runningDrive(dir, log); n > 0 || time.Now().After(deadline) {
			return n
		}

		if sleepCtx(ctx, 200*time.Millisecond) != nil {
			return 0
		}
	}
}

// runOrQueue runs the drive. A daemon that waits for its batches
// (Info.Waits) is asked to queue it, then to hand over now. So the start
// never waits on the batches that daemon already runs.
func runOrQueue(ctx context.Context, dir, ver string, info daemon.Info, req daemon.DriveCall) (daemon.Started, error) {
	older := info.Waits(ver)
	req.AfterRefresh = older

	rep, err := daemon.RunDrive(ctx, dir, req)

	// a daemon kept while it handed over can be gone by the call: once more,
	// on the daemon that replaced it
	if connect.CodeOf(err) == connect.CodeUnavailable && info.Stopping {
		if _, eerr := daemon.Ensure(ctx, dir, ver); eerr != nil {
			return rep, eerr
		}

		rep, err = daemon.RunDrive(ctx, dir, req)
	}

	if err != nil || !rep.Queued || !older {
		return rep, err
	}

	exe, err := os.Executable()
	if err != nil {
		return rep, fmt.Errorf("getting this binary: %w", err)
	}

	return rep, daemon.HandOverOlder(ctx, dir, ver, exe)
}

// handingLine says a start waits a moment for the daemon's handover.
func handingLine(w io.Writer, info daemon.Info, ver string) {
	to := ver
	if r := info.Refresh; r != nil {
		to = r.Version
		if r.Rebuilt {
			to += " (rebuilt)"
		}
	}

	fmt.Fprintf(w, "handing over from "+edition.CLI()+" %s: the batch starts on %s in a few seconds\n",
		info.Version, to)
}

// askPoll is how often a drive stopped on its asks is checked for the run
// an answer resumes. Tests shorten it.
var askPoll = 2 * time.Second

// driveGone reports a drive no answer can resume: f10 stop cancelled its
// record, or the record is gone. Tests swap it.
var driveGone = func(root string, n int) bool {
	rec, err := drivestore.Read(root, n)

	return err != nil || rec.Cancelled != nil
}

// followAsks tails log. When the drive stops on its asks, it also tails the
// run an answer resumes, because a rerun would stop on the same asks again.
// It returns the last run's exit.
func followAsks(ctx context.Context, w io.Writer, dir, root, log string) (daemon.Exit, error) {
	for {
		exit, err := tailFollowed(ctx, w, log)
		if errors.Is(err, context.Canceled) {
			keepsRunning(w, dir, log)
		}

		if err != nil || exit.Code != ui.ExitAsk || exit.Drive == 0 {
			return exit, err
		}

		fmt.Fprintf(w, "\nbatch %d waits on its asks: answer them in the asking agent's pane, "+
			"with "+edition.CLI()+" inbox or "+edition.SkillPrefix()+"inbox; this follows the batch once it resumes\n", exit.Drive)

		next, err := awaitResume(ctx, dir, root, exit.Drive, log)
		if errors.Is(err, context.Canceled) {
			fmt.Fprintf(
				w,
				"\nbatch %d still waits on its asks: %s shows it\n",
				exit.Drive,
				nextaction.Batches.For(edition.Process(), ""),
			)
		}

		if err != nil {
			return exit, err
		}

		if next == "" {
			fmt.Fprintf(w, "batch %d was stopped while it waited on its asks\n", exit.Drive)

			return exit, nil
		}

		log = next
	}
}

// awaitResume waits for drive n to run again after last, and returns the
// new run's log, or "" once the drive is gone. It reads the daemon's log index,
// not its live runs, so a resumed run that ends between two looks is
// followed all the same.
func awaitResume(ctx context.Context, dir, root string, n int, last string) (string, error) {
	for {
		if log := daemon.FindLog(dir, root, n); log != "" && log != last {
			return log, nil
		}

		if driveGone(root, n) {
			return "", nil
		}

		if err := sleepCtx(ctx, askPoll); err != nil {
			return "", err
		}
	}
}

func keepsRunning(w io.Writer, dir, log string) {
	again := nextaction.Follow.For(edition.Process(), "")
	if n := runningDrive(dir, log); n > 0 {
		fmt.Fprintf(w, "\nbatch %d keeps running in the "+edition.CLI()+" daemon: %s follows it again\n", n, again)
	} else {
		fmt.Fprintln(w, "\nthe batch keeps running in the "+edition.CLI()+" daemon: "+again+" follows it again")
	}
}

// tailFollowed is TailLog with log marked followed while it runs, so
// status --batches can tell a batch nobody watches.
func tailFollowed(ctx context.Context, w io.Writer, log string) (daemon.Exit, error) {
	release, _ := daemon.FollowLease(log) // a mark only: an unmarked follow still follows
	defer release()

	return TailLog(ctx, w, log)
}

// TailLog copies a drive's log to w as it grows, until its exit file
// appears, and returns the exit; ctx ending stops only the copy.
func TailLog(ctx context.Context, w io.Writer, path string) (daemon.Exit, error) {
	var f *os.File

	for i := 0; ; i++ {
		var err error
		if f, err = os.Open(path); err == nil {
			break
		} else if i >= 50 {
			return daemon.Exit{}, err
		}

		if err := sleepCtx(ctx, 100*time.Millisecond); err != nil {
			return daemon.Exit{}, err
		}
	}
	defer f.Close()

	for {
		if _, err := io.Copy(w, f); err != nil {
			return daemon.Exit{}, err
		}

		if exit, ok := daemon.ReadExit(path); ok {
			_, err := io.Copy(w, f)

			return exit, err
		}

		if err := sleepCtx(ctx, 200*time.Millisecond); err != nil {
			return daemon.Exit{}, err
		}
	}
}

// runningDrive is the number of the drive writing log, as the daemon
// knows it; 0 before the drive opened its record, or with no daemon.
func runningDrive(dir, logPath string) int {
	rep, err := daemon.GetStatus(context.Background(), dir, buildinfo.Version())
	if err != nil {
		return 0
	}

	for _, r := range rep.Runs {
		if r.Log == logPath {
			return r.Drive
		}
	}

	return 0
}

// remoteLine is f10 web's address, and why it is plain HTTP when it is.
func remoteLine(url, addr, httpsWhy string) string {
	line := cmp.Or(url, addr)
	if httpsWhy != "" {
		line += " (no HTTPS: " + httpsWhy + ")"
	}

	return line
}

// reportsLine says where a batch started from a pane reports, by the
// project's reports mode. Only pane promises a prompt into the conversation.
func reportsLine(mode string) string {
	switch mode {
	case facts.ReportsPane:
		return "which reports its end, halts and asks to this pane"
	case facts.ReportsNotify:
		return "which shows its end and halts on the status line and notifies of both; " +
			edition.CLI() + " status has the details"
	default:
		return "which shows its end and halts on the status line and notifies of a halt; " +
			edition.CLI() + " status has the details"
	}
}
