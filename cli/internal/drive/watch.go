package drive

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runwait"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// The watcher reconciles a project's tasks that no drive owns, from the
// daemon's `f10 watch --pass` every few minutes. Owning is holding the
// task's lease, so a task a drive or a finish holds is never touched, and
// the watcher's own finish takes the lease first.

// watchStallGrace is longer than drive's, since nobody asked the watcher to
// keep the task moving.
const watchStallGrace = 10 * time.Minute

// What a pass reports about a task.
const (
	watchMerged   = "merged"   // its request merged on the host
	watchClosed   = "closed"   // its request closed without a merge
	watchStalled  = "stalled"  // its agent idle while its run says running
	watchStopped  = "stopped"  // its run stopped: done, blocked, failed or partial
	watchFinished = "finished" // the watcher finished it
	watchRefused  = "refused"  // the watcher's finish was refused
	// the host did not answer for a task's request
	watchUnanswered = "unanswered"
	// watchUnpulled is a pull of the default branch a finish deferred, which the watcher retries
	watchUnpulled = "unpulled"
	// watchCatchup is a catchup the watcher sent, pushed, or did not end clean
	watchCatchup = "catchup"
	// watchBehind is a branch behind its target, and the watcher cannot catch it up
	watchBehind = "behind"
	// watchLeft is a branch behind its target that merges into it clean, left
	// alone so its CI is not restarted for nothing
	watchLeft = "left"
)

// watchClause tells a driven catchup the watcher sent it: nobody follows
// up in its pane, so a failure leaves the branch as it was, at head.
func watchClause(head string) string {
	return "sent by the watcher: a failure aborts the merge or rebase, or resets to " + gitx.ShortSHA(head) +
		", so the branch is as it was"
}

// WatchInput is everything a pass needs, so it runs in a test without a
// daemon, Herdr or a host.
type WatchInput struct {
	Main, Root string
	Mode       string // watch: report or finish
	Jan        finish.JanitorInput
	Agents     agentctl.Backend // nil when this process cannot reach one
	StateDir   string           // the default edition's dir, read when StateDirs is empty
	// StateDirs is every edition's state dir, since the tasks a pass watches
	// may be any edition's sessions
	StateDirs []state.EditionDir
	TTL       time.Duration
	Now       func() time.Time
	// Finish finishes a merged task under its lease and returns the notes its
	// report printed. It is nil in report mode
	Finish func(context.Context, WatchedTask) ([]string, error)
	Out    reporter
	// Record puts a report in the ledger once it is told; nil records none
	Record func(watchReport)
	// Requests is given the state and head of each request this pass read,
	// so a page following the project hears of a merge the pass saw first.
	// Nil records none
	Requests func(ctx context.Context, read []follow.Standing)
	Warn     func(string) // a line for the pass's output that is no report; nil drops it
	// Catchup is watch_catchup: on; prompt is nil with no backend to reach
	// an agent
	Catchup bool
	Prompt  func(ctx context.Context, task WatchedTask, text string) error
	// DraftCheck refuses with launch.ErrDraftPending while the task's agent
	// holds a draft in its input box. Nil checks nothing
	DraftCheck func(ctx context.Context, task WatchedTask) error
	// Engine integrates a catchup; storage names the task's review series
	// for a catchup merge's trailers
	Engine  *stack.CatchupEngine
	Storage storage.Root
	// CI is watch_ci: on, which sends a red head to its agent; Checks reads
	// a request's head checks, nil with no host to ask
	CI     bool
	Checks func(context.Context, forge.PR) (forge.HeadChecks, error)
	// Landed reads a recorded base's merged request, so a request is never
	// targeted at a base that landed. Nil reads every base as live
	Landed stack.LandedHead
}

// retryPull retries a pull a finish deferred, under watch: finish alone,
// since pulling is an act. A cause already told is not told again.
func (in WatchInput) retryPull(ctx context.Context, store map[string]watchReport) bool {
	if in.Mode != "finish" {
		return false
	}

	line, pending := finish.RetryPendingPull(ctx, in.Root, in.Main)
	if !pending {
		if line != "" {
			in.warnf("%s", line)
		}

		delete(store, watchPullKey)

		return false
	}

	if store[watchPullKey].Key == line {
		return true
	}

	rep := watchReport{Task: watchPullKey, Kind: watchUnpulled, Text: line, Key: line, At: in.Now()}
	in.Out.Report(rep)
	in.record(rep)
	store[watchPullKey] = rep

	return true
}

// hostTrouble is told every pass, naming the tasks left out, since those
// tasks go silent; f10 watch shows it until the host answers again.
func (in WatchInput) hostTrouble(tasks []WatchedTask, store map[string]watchReport) {
	var (
		ids   []string
		cause error
	)

	for _, t := range tasks {
		if t.HostErr != nil {
			ids, cause = append(ids, t.ID), cmp.Or(cause, t.HostErr)
		}
	}

	if cause == nil {
		delete(store, watchHostKey)

		return
	}

	rep := watchReport{
		Task: watchHostKey,
		Kind: watchUnanswered,
		Text: fmt.Sprintf("%v; %s left out of this pass", cause, strings.Join(ids, ", ")),
		Next: "check the host CLI's login in the shell that registered the project, then run " + edition.CLI() + " start there",
		Key:  watchUnanswered,
		At:   in.Now(),
	}

	// told every pass, but recorded once while the host stays down
	in.Out.Report(rep)

	if _, told := store[watchHostKey]; !told {
		in.record(rep)
	}

	store[watchHostKey] = rep
}

// reconcile forgets tasks gone from the project, except a finish, kept a
// day for f10 watch.
func (in WatchInput) reconcile(ctx context.Context, tasks []WatchedTask, store map[string]watchReport) {
	now := in.Now()
	seen := map[string]bool{}
	stale := map[string]bool{}
	fetch := &stack.FetchOnce{}

	for _, task := range tasks {
		seen[task.key()] = true

		if rep := store[task.key()]; task.running && rep.Kind == watchStopped {
			// the rest of the entry is the pass's own memory of the task
			rep.Kind, rep.Text, rep.Next, rep.Ask, rep.Key = "", "", "", "", ""
			store[task.key()] = rep
		}

		if in.Catchup {
			in.tell(store, task, now, in.catchupStep(ctx, task, store))
		}

		in.tell(store, task, now, in.ciStep(ctx, task, store))

		if rep := in.textStep(ctx, task, store, fetch); rep != nil {
			stale[task.key()] = true

			in.tell(store, task, now, rep)
		}

		rep, act := decideWatch(task, in.Mode, now)

		if act && in.Finish != nil {
			rep = in.finishReport(ctx, task)
		}

		in.tell(store, task, now, rep)
	}

	in.writeBehind(tasks, stale)

	for id, r := range store {
		project := id == watchHostKey || id == watchPullKey
		if !seen[id] && !project && (r.Kind != watchFinished || now.Sub(r.At) > 24*time.Hour) {
			delete(store, id)
		}
	}
}

// tell carries the stored report's told keys and catchup record over.
func (in WatchInput) tell(store map[string]watchReport, task WatchedTask, now time.Time, rep *watchReport) {
	if rep == nil {
		return
	}

	id := task.key()
	rep.Task, rep.At, rep.Edition = task.ID, now, task.Edition()

	prev := store[id]
	if prev.Key == rep.Key || slices.Contains(prev.Told, rep.Key) {
		return
	}

	in.Out.Report(*rep)
	in.record(*rep)

	rep.Told = append(slices.Clone(prev.Told), rep.Key)
	if len(rep.Told) > watchToldMax {
		rep.Told = rep.Told[len(rep.Told)-watchToldMax:]
	}

	rep.Catchup, rep.CI, rep.Behind = prev.Catchup, prev.CI, prev.Behind
	store[id] = *rep
}

func (in WatchInput) record(r watchReport) {
	if in.Record != nil {
		in.Record(r)
	}
}

// readTargets fetches origin once, for every task that could be caught up
// or has a catchup to settle. A failed fetch reads nothing: a stale origin
// could hide a move, and a push lease needs the current sha.
func (in WatchInput) readTargets(ctx context.Context, tasks []WatchedTask, store map[string]watchReport) {
	var want []int

	for i, t := range tasks {
		if t.Owner != "" || t.Off || t.HostErr != nil || !t.Listed || t.Agent == agentctl.StatusWorking ||
			waitingOnAsk(t.Run) {
			continue
		}

		rec := store[t.key()].Catchup
		if rec == nil && (t.Pr == nil || t.Pr.Status != forge.Open) {
			continue
		}

		// a catchup in flight is read from git whatever the mark says
		if (rec == nil || rec.Failed) && in.parked(t) {
			continue
		}

		want = append(want, i)
	}

	if len(want) == 0 {
		return
	}

	fetch := &stack.FetchOnce{}
	if err := fetch.Fetch(ctx, in.Main); err != nil {
		in.warnf("no catchup this pass, fetching origin: %v", err)

		return
	}

	for _, i := range want {
		t := &tasks[i]
		t.fetch = fetch

		t.originSHA, t.targetErr = gitx.Ref(ctx, in.Main, "refs/remotes/origin/"+t.Branch)
		if t.targetErr != nil {
			continue
		}

		t.target, t.targetErr = stack.PRTargetOf(ctx, in.Main, t.Branch, in.Landed)
		t.busy = stack.TreeBusy(ctx, t.Path)
	}
}

func (in WatchInput) warnf(format string, args ...any) {
	if in.Warn != nil {
		in.Warn(fmt.Sprintf(format, args...))
	}
}

// finishReport: a lease someone took meanwhile is no report, they own it now.
func (in WatchInput) finishReport(ctx context.Context, task WatchedTask) *watchReport {
	notes, err := in.Finish(ctx, task)

	if held := (drivestore.HeldError{}); errors.As(err, &held) {
		return nil
	}

	url := task.Pr.URL
	if err != nil {
		return &watchReport{
			Kind: watchRefused,
			Text: url + " merged, and finishing it was refused: " + err.Error(),
			Next: nextaction.Finish.For(task.Edition(), task.ID),
			Key:  watchRefused + " " + url, // a refusal's text may vary between passes
		}
	}

	// finish's own notes say what it left, such as a task to close on the
	// tracker or a plan another branch still uses
	text := "finished by the watcher: " + url + " merged, worktree removed"
	if len(notes) > 0 {
		text += "; " + strings.Join(notes, "; ")
	}

	return &watchReport{Kind: watchFinished, Text: text, Key: watchFinished + " " + url}
}

// handedBack counts a mark git cannot read as handed back, with a line naming
// it: a finish must never run on a task the user may have taken back.
func (in WatchInput) handedBack(ctx context.Context, branch string) bool {
	v, err := branchmeta.Get(ctx, in.Main, branch, branchmeta.Watch)
	if err != nil {
		if in.Warn != nil {
			in.Warn(
				fmt.Sprintf(
					"%s skipped this pass: its "+edition.CLI()+" watch off mark could not be read: %v",
					branch,
					err,
				),
			)
		}

		return true
	}

	return v == "false"
}

// parked reports an idle agent whose last turn launched background work (a
// verify it may come back to). The mark outlives work that already ended, so
// it never holds back a catchup git shows clean: no catchup is sent under it,
// and one that did not end clean is not failed under it.
func (in WatchInput) parked(t WatchedTask) bool {
	return backgroundPending(t.Background, in.Now())
}

func (in WatchInput) catchupStep(ctx context.Context, task WatchedTask, store map[string]watchReport) *watchReport {
	if task.fetch == nil || task.Agent == agentctl.StatusWorking || waitingOnAsk(task.Run) {
		return nil
	}

	if task.targetErr != nil {
		in.warnf("%s skipped this pass, reading what %s targets: %v", task.ID, task.Branch, task.targetErr)

		return nil
	}

	rec := store[task.key()].Catchup
	if rec != nil && !rec.Failed {
		return in.settleCatchup(ctx, task, rec, store)
	}

	if in.parked(task) {
		return nil
	}

	return in.sendCatchup(ctx, task, rec, store)
}

// settleCatchup pushes a clean catchup under the task's lease, against the
// origin tip it started from, so a commit pushed meanwhile is never
// overwritten; one not clean with the agent idle is told once and left as
// it is, since an operation in progress there may be someone's hand merge.
func (in WatchInput) settleCatchup(
	ctx context.Context, task WatchedTask, rec *drivestore.Catchup, store map[string]watchReport,
) *watchReport {
	if task.Pr == nil || task.Pr.Status != forge.Open {
		setCatchup(store, task.key(), nil) // its request is gone: nothing to keep current

		return nil
	}

	tree, err := in.Engine.Left(
		ctx,
		in.Main,
		task.Path,
		task.Branch,
		stack.CatchupPlan{Base: rec.Base, SHA: rec.Target},
	)
	reason := tree.Left()
	if err != nil {
		reason = err.Error()
	}

	if reason != "" {
		if in.parked(task) {
			return nil // the turn may still come back to it
		}

		rec.Failed = true
		in.failedAt(ctx, task, rec)

		return &watchReport{
			Kind: watchCatchup,
			Text: fmt.Sprintf("catching %s up with %s did not end clean: %s", task.Branch, rec.Base, reason),
			Next: nextaction.Catchup.For(task.Edition(), "") + " in " + task.Path,
			Key:  watchCatchup + " failed " + rec.Target + " " + rec.Head,
		}
	}

	lease, err := drivestore.AcquireAs(in.Root, task.ID, drivestore.Holder{Watch: true})

	if held := (drivestore.HeldError{}); errors.As(err, &held) {
		setCatchup(store, task.key(), nil) // whoever holds it pushes

		return nil
	}

	if err != nil {
		return in.pushFailed(task, rec, err)
	}

	defer lease.Release()

	if in.worktreeBusy(ctx, task) {
		return nil
	}

	head, err := gitx.Ref(ctx, task.Path, "HEAD")
	if err != nil {
		return in.pushFailed(task, rec, err)
	}

	how, err := stack.PushCatchup(ctx, task.Path, task.Branch, rec)

	switch moved := (stack.OriginMovedError{}); {
	case errors.As(err, &moved):
		// someone pushed to the request while the catchup ran: the branch
		// here no longer carries it, so a push would drop their commits
		rec.Failed, rec.Head = true, head
		in.failedAt(ctx, task, rec)

		return &watchReport{
			Kind: watchCatchup,
			Text: err.Error(),
			Next: "bring origin/" + task.Branch + " into " + task.Path + ", then " +
				nextaction.Catchup.For(task.Edition(), "") + " there",
			Key: watchCatchup + " origin moved " + task.originSHA,
		}
	case errors.Is(err, stack.ErrBaseNotPushed):
		return nil // a later pass, once the base is on origin
	case err != nil:
		return in.pushFailed(task, rec, err)
	}

	setCatchup(store, task.key(), nil)

	if how == "" {
		return nil // nothing to push, or nowhere to push it
	}

	return &watchReport{
		Kind: watchCatchup,
		Text: fmt.Sprintf("%s caught up with %s, %s", task.Branch, rec.Base, how),
		Key:  watchCatchup + " pushed " + head,
	}
}

// failedAt records the fingerprint a failed catchup left, so another goes
// out only once the target or the conflict moves.
func (in WatchInput) failedAt(ctx context.Context, task WatchedTask, rec *drivestore.Catchup) {
	fp, _, err := stack.ConflictFingerprint(ctx, task.Path, rec.Target)
	if err != nil {
		in.warnf("%s: reading what %s conflicts on: %v", task.ID, task.Branch, err)

		return
	}

	rec.Fingerprint = fp
}

// pushFailed is told once per cause, the record kept so the next pass retries.
func (in WatchInput) pushFailed(task WatchedTask, rec *drivestore.Catchup, err error) *watchReport {
	return &watchReport{
		Kind: watchCatchup,
		Text: fmt.Sprintf("%s caught up with %s, and pushing it failed: %v", task.Branch, rec.Base, err),
		Next: "push " + task.Branch + " from " + task.Path + ", with --force-with-lease after a rebase",
		Key:  watchCatchup + " push failed " + rec.Target + " " + rec.Head,
	}
}

// sendCatchup integrates through the engine and prompts the agent only for
// what git left (a conflict) and for verify, under the task's lease, idle
// and with a clean tree; what it cannot act on is told once. failed, the
// last catchup that did not end clean, blocks another until its
// fingerprint moves.
func (in WatchInput) sendCatchup(
	ctx context.Context, task WatchedTask, failed *drivestore.Catchup, store map[string]watchReport,
) *watchReport {
	pr, aim := task.Pr, task.target
	if pr == nil || pr.Status != forge.Open || task.originSHA == "" || aim.SHA == "" {
		return nil
	}

	behind := func(reason, text string) *watchReport {
		return &watchReport{
			Kind: watchBehind,
			Text: text,
			Next: nextaction.Catchup.For(task.Edition(), "") + " in " + task.Path,
			Key:  watchBehind + " " + aim.SHA + " " + reason,
		}
	}

	st, err := stack.ReadTarget(ctx, in.Main, aim, pr.Base, task.LocalSHA, task.originSHA)

	switch base := strings.TrimPrefix(aim.Name, "origin/"); {
	case err != nil:
		in.warnf("%s skipped this pass: %v", task.ID, err)

		return nil
	case st.UnpushedBase:
		// the watcher's side of stack's UnpushedBase rule: it waits for the push
		return nil
	case st.Retargeted:
		return behind("retargeted", fmt.Sprintf("%s targets %s, not %s, which %s was started on: not caught up",
			pr.URL, pr.Base, base, task.Branch))
	case st.Diverged:
		// a worktree behind origin would rebase a stale branch; one ahead of
		// it holds work the request has not seen
		return behind("diverged", fmt.Sprintf("%s moved past %s, whose tip is not origin's: not caught up",
			aim.Name, task.Branch))
	}

	// a mark already on the branch (a finish that landed its base, a ship guard
	// stopped on a conflict, a failed watcher catchup) is a catchup owed that
	// nobody else sends: set again below
	has, err := gitx.IsAncestor(ctx, in.Main, aim.SHA, "refs/heads/"+task.Branch)

	switch {
	case err != nil:
		in.warnf("%s skipped this pass, reading %s: %v", task.ID, task.Branch, err)

		return nil
	case has:
		return nil
	}

	if task.busy != "" {
		return nil // a later pass
	}

	marked, err := branchmeta.Get(ctx, in.Main, task.Branch, aim.Key)
	if err != nil {
		in.warnf("%s skipped this pass, reading %s's %s mark: %v", task.ID, task.Branch, aim.Key, err)

		return nil
	}

	var conflicts []gitx.Conflict

	readConflicts := func() bool {
		if conflicts, err = gitx.Conflicts(ctx, task.Path, aim.SHA, "HEAD"); err != nil {
			in.warnf("%s skipped this pass, reading what %s conflicts on: %v", task.ID, task.Branch, err)

			return false
		}

		return true
	}

	// a failed catchup on record was owed when it went out, and still is
	owes := marked != "" || failed != nil

	// the merge-tree runs only when the mark and the host leave it open
	read := !owes && pr.Mergeable != forge.Behind
	if read && !readConflicts() {
		return nil
	}

	if !catchupOwed(owes, pr.Mergeable, conflicts) {
		return &watchReport{
			Kind: watchLeft,
			Text: fmt.Sprintf("%s is behind %s and merges into it clean: left alone", task.Branch, aim.Name),
			// once per pushed head: a catchup moves it, so a later leave is told again
			Key: watchLeft + " " + task.originSHA,
		}
	}

	if task.Ws == "" || in.Prompt == nil {
		return behind("no agent", fmt.Sprintf("%s moved past %s, and no agent is in its workspace to catch it up",
			aim.Name, task.Branch))
	}

	if failed != nil {
		if !read && !readConflicts() {
			return nil
		}

		if stack.FingerprintOf(aim.SHA, conflicts) == failed.Fingerprint {
			return nil
		}
	}

	lease, err := drivestore.AcquireAs(in.Root, task.ID, drivestore.Holder{Watch: true})
	if err != nil {
		if held := (drivestore.HeldError{}); !errors.As(err, &held) {
			in.warnf("%s skipped this pass: %v", task.ID, err)
		}

		return nil
	}

	defer lease.Release()

	if in.worktreeBusy(ctx, task) {
		return nil
	}

	// checked before integrating, so a held catchup leaves the branch untouched
	if in.DraftCheck != nil {
		if err := in.DraftCheck(ctx, task); errors.Is(err, launch.ErrDraftPending) {
			return draftHeld(task, aim.SHA, err)
		}
	}

	return in.integrate(ctx, task, store, behind)
}

// catchupOwed: a catchup's push restarts the PR's CI, so a behind branch gets
// one only when already owed (a mark, a failed catchup), when the host will not
// merge it behind, or when it conflicts.
func catchupOwed(owes bool, mergeable string, conflicts []gitx.Conflict) bool {
	return owes || mergeable == forge.Behind || len(conflicts) > 0
}

// integrate marks the branch behind its aim, integrates through the
// engine and prompts the agent with what is left; a prompt that cannot go
// out puts the branch back as it was.
func (in WatchInput) integrate(
	ctx context.Context, task WatchedTask, store map[string]watchReport, behind func(string, string) *watchReport,
) *watchReport {
	aim := task.target

	if err := branchmeta.Set(ctx, in.Main, task.Branch, aim.Key, aim.Value); err != nil {
		in.warnf("%s skipped this pass, marking %s behind %s: %v", task.ID, task.Branch, aim.Name, err)

		return nil
	}

	unmark := func() { _ = branchmeta.Unset(ctx, in.Main, task.Branch, aim.Key) } // nobody will clear it

	rec, err := stack.CatchupRecord(
		ctx,
		in.Main,
		task.Path,
		task.Branch,
		aim.Key,
		in.Now(),
		task.fetch,
	)
	if err != nil {
		unmark()
		in.warnf("%s skipped this pass: %v", task.ID, err)

		return nil
	}

	rec.Base = aim.Name

	tasks := []string{task.ID}

	// the review series is read only for a merge, the one method with a message
	message := func(p stack.CatchupPlan) []string {
		return in.Engine.Message(tasks, archive.ChangeOf(in.Storage.Reviews(task.ID)))(p)
	}

	ci := in.Engine.Input(in.Main, task.Path)
	ci.Fetched = task.fetch

	p, stopped, err := in.Engine.Integrate(ctx, ci, message)
	if err != nil {
		unmark()

		return behind("integrate", fmt.Sprintf("%s moved past %s, and catching it up failed: %v",
			aim.Name, task.Branch, err))
	}

	if !stopped && (p.Method == stack.MethodNone || p.Method == stack.MethodSkip) {
		unmark()

		return nil
	}

	steering := in.Engine.CleanSteering(cmp.Or(p.Base, aim.Name))
	if stopped {
		paths, _ := gitx.Unmerged(ctx, task.Path)
		steering = in.Engine.ConflictSteering(p, task.Branch, "the watcher", paths)
	}

	if err := in.Prompt(
		ctx,
		task,
		steered(launch.Driven(nextaction.Catchup.For(task.Edition(), ""))+" && "+watchClause(rec.Head), steering),
	); err != nil {
		in.undo(ctx, task, rec.Head, stopped, p.Method)
		unmark()

		if errors.Is(err, launch.ErrDraftPending) {
			return draftHeld(task, aim.SHA, err)
		}

		if errors.Is(err, agentctl.ErrAgentNotFound) {
			return behind("no agent", fmt.Sprintf("%s moved past %s, and its agent was not found to catch it up",
				aim.Name, task.Branch))
		}

		return behind("prompt", fmt.Sprintf("%s moved past %s, and prompting its agent failed: %v",
			aim.Name, task.Branch, err))
	}

	setCatchup(store, task.key(), rec)

	return &watchReport{
		Kind: watchCatchup,
		Text: fmt.Sprintf("catching %s up with %s, which moved past it", task.Branch, aim.Name),
		Key:  watchCatchup + " sent " + aim.SHA + " " + rec.Head,
	}
}

// draftHeld is a catchup a draft in the agent's input box holds back, told
// once per base move. The next pass tries again.
func draftHeld(task WatchedTask, aim string, err error) *watchReport {
	return &watchReport{
		Kind: watchCatchup,
		Text: fmt.Sprintf("catching %s up: %s", task.Branch, launch.DraftNote(err)),
		Key:  watchCatchup + " held " + aim,
	}
}

// undo puts a branch the watcher integrated back at head when no agent took
// the turn: the stopped merge or rebase is aborted, a clean one reset.
func (in WatchInput) undo(ctx context.Context, task WatchedTask, head string, stopped bool, method string) {
	args := []string{"reset", "--hard", head}

	if stopped {
		args = []string{"rebase", "--abort"}
		if method == stack.MethodMerge {
			args = []string{"merge", "--abort"}
		}
	}

	if _, err := gitx.Exec(ctx, task.Path, args...); err != nil {
		in.warnf("%s: putting %s back at %s: %v", task.ID, task.Branch, gitx.ShortSHA(head), err)
	}
}

// worktreeBusy is recheckFinish's read for a catchup: a working agent or an
// unclean tree waits for the next pass.
func (in WatchInput) worktreeBusy(ctx context.Context, task WatchedTask) bool {
	if in.Agents != nil {
		wss, err := in.Agents.Workspaces(ctx)
		if err != nil {
			return true
		}

		if ws := worktree.WorkspaceAt(wss, task.Path); ws != nil && ws.Status == agentctl.StatusWorking {
			return true
		}
	}

	return stack.TreeBusy(ctx, task.Path) != ""
}

// A WatchedTask is what one pass knows about a task with a worktree.
type WatchedTask struct {
	ID       string // the lead
	Branch   string
	Path     string
	Owner    string    // who holds its lease; "" for nobody
	Off      bool      // f10 watch off
	Pr       *forge.PR // nil with no request, or no host
	HostErr  error     // the host did not answer for its request this pass
	LocalSHA string    // the branch's tip
	// Past is how many commits the branch holds past its merged request's
	// head and not on the default branch (stack.WorkPast); a rebase or
	// catchup that brought nothing new is 0. PastErr is a failed read
	Past    int
	PastErr error
	Run     *state.Run // the newest run reported from its worktree
	// running is a phase of that run in progress. It is read for an owned task
	// too, so a stop told before is dropped whoever sent the task on.
	running bool
	// released is a run whose wait on its base is over (runwait.Settled)
	released bool
	// Background is when run's session launched background work still
	// pending, the zero time for none
	Background time.Time
	Agent      agentctl.Status // "" with no workspace, or no listing
	Listed     bool            // the workspaces were listed, so "" is no workspace
	Ws         string          // its workspace, for a message
	// what a catchup needs, read after the pass's fetch under watch_catchup

	// the pass's one fetch, which the catchup reuses; nil until origin was
	// fetched and the fields below read
	fetch     *stack.FetchOnce
	originSHA string         // origin's tip; "" when origin lacks the branch
	target    stack.PRTarget // what git says its request targets
	targetErr error          // the target, or origin's tip, could not be read
	busy      string         // why its worktree cannot take a catchup, or ""
}

// Edition is the edition the task's session runs under, as its run state
// records it, so the watcher types that edition's skills into its agent.
// With no edition recorded, or no run read, it is f10's, never the pass's.
func (t WatchedTask) Edition() edition.Edition {
	if t.Run == nil {
		return edition.Default
	}

	return edition.Of(t.Run.Edition)
}

// key files a task's reports under its branch, so two attempts at one task
// (X and X-2) keep their own. A task read with no branch uses its id.
func (t WatchedTask) key() string { return cmp.Or(t.Branch, t.ID) }

type watchReport struct {
	Task string `yaml:"task,omitempty"` // the lead, since the store keys reports by branch
	// Edition is the task's, whose ledger records the report; never stored
	Edition edition.Edition `yaml:"-"`
	Kind    string          `yaml:"kind"`
	Text    string          `yaml:"text"`
	Next    string          `yaml:"next,omitempty"`
	Ask     string          `yaml:"ask,omitempty"` // a stopped run's question, options included
	// Key is the fact the report was made on; Told, kept on the stored
	// report, every key told for the task, so an old fact coming back after
	// another (a host that did not answer for a pass) is not told again
	Key  string    `yaml:"key"`
	Told []string  `yaml:"told,omitempty"`
	At   time.Time `yaml:"at"`
	// Catchup is the catchup the watcher sent and has not settled, kept on
	// the stored report like Told
	Catchup *drivestore.Catchup `yaml:"catchup,omitempty"`
	// CI is the head checks the watcher last read, kept like Catchup
	CI *watchCI `yaml:"ci,omitempty"`
	// Behind is the count of commits past the description, kept like Catchup
	Behind *watchText `yaml:"behind,omitempty"`
}

// Superseded reports a stop told before the task's run went on.
func (r *watchReport) Superseded(again RunsAgain) bool {
	return r.Kind == watchStopped && again.again(r.Task, r.At)
}

// watchToldMax bounds a task's told keys; the oldest go first.
const watchToldMax = 32

// A reporter is where a pass tells what it found; the daemon keeps the
// pass's output as the project's watch log.
type reporter interface {
	Report(watchReport)
}

type LineReporter struct{ Out io.Writer }

func (l LineReporter) Report(r watchReport) {
	line := r.Task + " " + r.Kind + ": " + r.Text
	if r.Ask != "" {
		line += "; asks: " + r.Ask
	}

	if r.Next != "" {
		line += " (next: " + r.Next + ")"
	}

	fmt.Fprintln(l.Out, line)
}

// readRequests hands the requests the pass read to Requests.
func (in WatchInput) readRequests(ctx context.Context, tasks []WatchedTask) {
	if in.Requests == nil {
		return
	}

	var read []follow.Standing

	for _, t := range tasks {
		if t.Pr != nil && t.HostErr == nil {
			read = append(read, follow.OfRequest(t.ID, *t.Pr))
		}
	}

	if len(read) > 0 {
		in.Requests(ctx, read)
	}
}

// WatchPass reports false once the project has no task worktree and no
// local task branch, so the daemon drops it.
func WatchPass(ctx context.Context, in WatchInput) (bool, error) {
	tasks, branches, err := collectWatched(ctx, in)
	if err != nil {
		return false, err
	}

	store, err := LoadWatchStore(in.Root)
	if err != nil {
		return false, err
	}

	adoptLegacy(store, tasks)
	in.readRequests(ctx, tasks)

	if in.Catchup {
		in.readTargets(ctx, tasks, store)
	}

	in.reconcile(ctx, tasks, store)
	in.hostTrouble(tasks, store)
	pending := in.retryPull(ctx, store)

	if err := saveWatchStore(in.Root, store); err != nil {
		return false, err
	}

	// a branch with no worktree is the janitor's, which only finish runs;
	// a deferred pull keeps the project until it lands
	return len(tasks) > 0 || (in.Mode == "finish" && (branches > 0 || pending)), nil
}

// watchPullKey is the store's entry for a deferred pull, about the project,
// not one task.
const watchPullKey = "pull"

// watchHostKey is the store's entry for the host not answering, about the
// project, not one task.
const watchHostKey = "host"

func setCatchup(store map[string]watchReport, id string, rec *drivestore.Catchup) {
	r := store[id]
	r.Catchup = rec
	store[id] = r
}

// decideWatch answers the request first, then a stalled agent, then a
// stopped run.
func decideWatch(t WatchedTask, mode string, now time.Time) (*watchReport, bool) {
	// a host that did not answer leaves the request unknown: saying
	// anything else about the task this pass could hide a merge
	if t.Owner != "" || t.Off || t.HostErr != nil {
		return nil, false
	}

	if p := t.Pr; p != nil {
		switch p.Status {
		case forge.Merged:
			if t.Past > 0 || t.PastErr != nil {
				return &watchReport{
					Kind: watchMerged,
					Text: p.URL + " merged, and " + t.Branch + " has commits it lacks",
					Next: "look at " + t.Path + " before " + nextaction.Finish.For(t.Edition(), t.ID),
					Key:  watchMerged + " " + p.URL + " " + t.LocalSHA,
				}, false
			}

			// closing the workspace ends the agent's conversation: never
			// while someone is using it, or while nobody can tell
			act := mode == "finish" && t.Listed && t.Agent != agentctl.StatusWorking

			return &watchReport{
				Kind: watchMerged,
				Text: p.URL + " merged",
				Next: nextaction.Finish.For(t.Edition(), t.ID),
				Key:  watchMerged + " " + p.URL,
			}, act
		case forge.Closed:
			return &watchReport{
				Kind: watchClosed,
				Text: p.URL + " closed without a merge",
				Next: nextaction.Finish.For(t.Edition(), t.ID) + " --local, or reopen it",
				Key:  watchClosed + " " + p.URL,
			}, false
		}
	}

	run := t.Run
	if run == nil {
		return nil, false
	}

	updated := run.Updated.UTC().Format(time.RFC3339)

	for _, phase := range []string{"ship", "plan"} {
		if stalled(t.Agent, run, phase, time.Time{}, now.Sub(run.Updated), watchStallGrace, t.Background, now) {
			return &watchReport{
				Kind: watchStalled,
				Text: fmt.Sprintf("agent idle while its run says %s %s", phase, run.PhaseText(phase)),
				Next: "answer it in workspace " + cmp.Or(t.Ws, t.Path),
				Key:  watchStalled + " " + updated,
			}, false
		}
	}

	if !drivectl.StoppedRun(run) && run.Ship != "done" {
		return nil, false
	}

	text := runStopText(run)
	if run.Note != "" {
		text += ": " + run.Note
	}

	key := watchStopped + " " + updated
	if t.released {
		key += " released" // told again, since the stop now has a way on
	}

	return &watchReport{
		Kind: watchStopped,
		Text: text,
		Next: run.Next,
		Ask:  run.Ask,
		Key:  key,
	}, false
}

func runStopText(run *state.Run) string {
	for _, phase := range slices.Backward(state.Phases) {
		if s := run.Status(phase); state.Stopped(s) || (phase == "ship" && s == "done") {
			text := phase + " " + s
			if run.Leaf != "" && s != "done" {
				text += " at " + run.Leaf
			}

			return text
		}
	}

	return "stopped"
}

func collectWatched(ctx context.Context, in WatchInput) ([]WatchedTask, int, error) {
	def, err := finish.JanitorDefault(ctx, in.Main)
	if err != nil {
		return nil, 0, err
	}

	local := in.Jan
	local.LocalOnly = true

	branches, held, err := finish.TaskBranches(ctx, local, def)
	if err != nil {
		return nil, 0, err
	}

	wts, err := gitx.Worktrees(ctx, in.Main)
	if err != nil {
		return nil, 0, err
	}

	live, liveDirs, err := in.liveRuns()
	if err != nil {
		return nil, 0, err
	}

	var (
		wss    []agentctl.Workspace
		listed bool
	)

	if in.Agents != nil {
		// no listing is no agent status: stalls and finishes wait for a pass
		// that has one
		var err error
		wss, err = in.Agents.Workspaces(ctx)
		listed = err == nil
	}

	j := &finish.Sweeper{In: in.Jan, Def: def}

	var tasks []WatchedTask

	for _, b := range branches {
		path := stack.WorktreeOf(wts, b.Name)
		if !held[b.Name] || path == "" || gitx.SamePath(path, in.Main) {
			continue
		}

		task := WatchedTask{ID: b.Ids[0], Branch: b.Name, Path: path, LocalSHA: b.LocalSHA, Listed: listed}

		run := (*state.Run)(nil)
		if runs := statusview.InRoot(live, path); len(runs) > 0 {
			run = runs[0]
			task.running = run.Running()
		}

		if h, ok := drivestore.Probe(in.Root, task.ID); ok {
			task.Owner = h.String()
		} else {
			task.Off = in.handedBack(ctx, b.Name)
		}

		if task.Owner != "" || task.Off {
			tasks = append(tasks, task)

			continue
		}

		if in.Jan.Host != nil {
			task.Pr, task.HostErr = j.Request(ctx, b)
		}

		if p := task.Pr; p != nil && p.Status == forge.Merged {
			task.Past, task.PastErr = workPast(ctx, in.Main, def, task.LocalSHA, p.HeadSHA)
		}

		if run != nil {
			task.Background = backgroundAt(liveDirs[run], run)
			task.Run = runwait.Settled(ctx, in.Main, storage.Root(in.Root), b.Name, run)
			task.released = task.Run != run
		}

		if ws := worktree.WorkspaceAt(wss, path); ws != nil {
			task.Agent, task.Ws = ws.Status, worktree.WorkspaceLabel(ws)
		}

		tasks = append(tasks, task)
	}

	return tasks, len(branches), nil
}

// watcherFinishInput is the finish the watcher runs: merged requests only,
// and a bundle's riders closed as the PR body says, since no one is asked.
func watcherFinishInput(t *target.Target, main string, h hostops.Host, r ref.Ref, branch string) finish.FinishInput {
	in := finish.InputFor(t, main, h, r)
	in.Branch, in.Caller = branch, finish.CallerWatcher
	// never ProcessPlace: the self-close path would end the daemon, and its
	// directory may be a worktree since removed, where getwd fails
	in.Cwd = main

	return in
}

// WatcherFinish holds the lease as the watcher and refuses anything but a
// merged request. It writes no drive finish record: the board would read
// the watcher as a drive.
func WatcherFinish(
	ctx context.Context, w io.Writer, t *target.Target, main, root string, task WatchedTask,
) ([]string, error) {
	// the finish advises, and records, in the task's edition, not the pass's
	ctx = edition.With(ctx, task.Edition())

	lease, err := drivestore.AcquireAs(root, task.ID, drivestore.Holder{Watch: true})
	if err != nil {
		return nil, err
	}
	defer lease.Release()

	if err := recheckFinish(ctx, agents.ReachableAgents(main), main, task); err != nil {
		return nil, err
	}

	r, err := t.Reference(ctx, task.ID)
	if err != nil {
		return nil, err
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return nil, err
	}

	var (
		buf bytes.Buffer
		out finish.Finished
	)

	in := watcherFinishInput(t, main, h, r, task.Branch)
	in.Outcome = &out
	err = finish.Finish(ctx, &buf, in)

	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if line != "" {
			fmt.Fprintln(w, "  "+line)
		}
	}

	if err != nil {
		return nil, err
	}

	return out.Notes, nil
}

// workPast counts the commits tip holds past a merged request's head that
// the default branch lacks, the rule finish refuses by. A branch only
// rebased or caught up since the merge holds none.
func workPast(ctx context.Context, main, def, tip, head string) (int, error) {
	if tip == "" || head == "" {
		return 0, nil
	}

	lost, err := stack.WorkPast(ctx, main, def, tip, head)

	return len(lost), err
}

// workPastHead is workPast reading the default branch only when tip moved.
func workPastHead(ctx context.Context, main, tip, head string) (int, error) {
	if tip == head {
		return 0, nil
	}

	def, err := stack.LocalDefault(ctx, main)
	if err != nil {
		return 0, err
	}

	return workPast(ctx, main, def, tip, head)
}

// recheckFinish reads again, under the lease, what the pass read before it:
// an agent that started working, or a commit the PR lacks, keeps the task.
func recheckFinish(ctx context.Context, b agentctl.Backend, main string, task WatchedTask) error {
	tip, err := gitx.Ref(ctx, main, "refs/heads/"+task.Branch)
	if err != nil {
		return fmt.Errorf("reading %s's tip: %w", task.Branch, err)
	}

	if n, err := workPastHead(ctx, main, tip, task.Pr.HeadSHA); err != nil || n > 0 {
		return cmp.Or(err, fmt.Errorf("%s has commits %s lacks", task.Branch, task.Pr.URL))
	}

	if b == nil {
		return errors.New("no agent status to read, so its workspace stays")
	}

	wss, err := b.Workspaces(ctx)
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}

	if ws := worktree.WorkspaceAt(wss, task.Path); ws != nil && ws.Status == agentctl.StatusWorking {
		return fmt.Errorf("its agent in workspace %s is working", worktree.WorkspaceLabel(ws))
	}

	return nil
}

// adoptLegacy moves an entry an older store kept under the task id to the
// task's branch. Its told keys and catchup record then survive the first
// pass, which would drop them as unseen.
func adoptLegacy(store map[string]watchReport, tasks []WatchedTask) {
	for _, t := range tasks {
		key := t.key()
		if key == t.ID {
			continue
		}

		old, ok := store[t.ID]
		if !ok || old.Task != t.ID {
			continue
		}

		if _, has := store[key]; !has {
			store[key] = old
		}

		delete(store, t.ID)
	}
}

func LoadWatchStore(root string) (map[string]watchReport, error) {
	store := map[string]watchReport{}

	raw, err := os.ReadFile(storage.Root(root).WatchFile())
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}

	if err != nil {
		return nil, fmt.Errorf("watch: %w", err)
	}

	if err := yaml.Unmarshal(raw, &store); err != nil {
		return nil, fmt.Errorf("watch: %s: %w", storage.Root(root).WatchFile(), err)
	}

	// a store written before reports were keyed by branch names no task, and
	// its entries were keyed by the task id
	for key, r := range store {
		if r.Task == "" {
			r.Task = key
			store[key] = r
		}
	}

	return store, nil
}

func saveWatchStore(root string, store map[string]watchReport) error {
	raw, err := yaml.Marshal(store)
	if err != nil {
		return fmt.Errorf("watch: %w", err)
	}

	path := storage.Root(root).WatchFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("watch: %w", err)
	}

	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("watch: %w", err)
	}

	return nil
}

func OnOff(on bool) string {
	if on {
		return "on"
	}

	return "off"
}

// waitingOnAsk: the next prompt such an idle agent gets should be the
// answer, not a catchup.
func waitingOnAsk(run *state.Run) bool { return run != nil && run.Ask != "" }

// liveRuns is every edition's live runs, with the dir each was read from.
// A run whose file names no edition takes its dir's, so the pass types that
// edition's skills into its agent.
func (in WatchInput) liveRuns() ([]*state.Run, map[*state.Run]string, error) {
	var out []*state.Run

	dirs := map[*state.Run]string{}

	for _, d := range in.stateDirs() {
		runs, err := state.List(d.Dir, in.Now(), in.TTL)
		if err != nil {
			return nil, nil, err
		}

		for _, r := range runs {
			if r.Edition == "" && !d.Edition.IsDefault() {
				r.Edition = d.Edition.Name()
			}

			dirs[r] = d.Dir
		}

		out = append(out, runs...)
	}

	return out, dirs, nil
}

func (in WatchInput) stateDirs() []state.EditionDir {
	if len(in.StateDirs) > 0 {
		return in.StateDirs
	}

	return []state.EditionDir{{Dir: in.StateDir, Edition: edition.Default}}
}
