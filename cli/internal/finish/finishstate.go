package finish

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/prtext"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// finishFacts is everything a finish reads before it decides. Reading them
// changes nothing, so every refusal classify returns leaves the task as it
// was.
type finishFacts struct {
	ed         edition.Edition // the caller's, which names the advice
	name, path string
	onMain     bool
	spike      string   // the spike report, "" for none
	dirty      []string // the checkout's uncommitted paths

	ws, mainWS *agentctl.Workspace
	self       bool     // this process runs in the task's checkout or workspace
	others     []string // the task's other local branches, which keep its plan live

	def  string
	pull forge.PR
	// unpushed: no request, no copy on origin, no upstream. pushErr is why a
	// branch with no request still reads as pushed
	unpushed bool
	pushErr  error

	// read for a branch never pushed: what its landing meets, from its
	// recorded base to the task's earlier landing
	liveBase error
	baseErr  error
	own      string
	empty    bool
	landedAt string
	// what the local merge of a branch never pushed meets: a conflict, the
	// method and whether it can land, read here so it refuses before anything
	conflict bool
	method   string
	onBase   bool // own begins on the landing base, so any method lands only own
	ff       bool // the landing base is in the branch: a rebase lands as a fast-forward

	workPast      error // a merged request's branch holds commits past its head
	leaveOpenErr  error // --local would delete commits origin lacks
	owner         forge.Owner
	ownerErr      error
	stacked       []string // requests based on the branch, read for a won't-do
	stackErr      error
	dependents    []string // local branches started --after this one, read for a won't-do
	dependErr     error
	trackerClosed bool // the tracker states the lead closed
	// how the title and body of a request about to merge stand against its
	// head. textErr is a read that failed, which never refuses
	text    prtext.Described
	textErr error

	// the bundle as the host knows it: the task with the members merged
	// into its branch, each one's own request, and what the sync noted
	task     ref.Ref
	members  map[string]forge.PR
	added    []string
	syncNote string
	// absorbed is the branch that ships a task whose own request merged
	// into it, "" for work that landed. absorbedErr is the read that failed
	absorbed    string
	absorbedErr error
	// owed are the sign-offs a landing would still wait for
	owed []OwedSignOff
}

// gatherFacts reads the task's state without changing anything. The goneError
// of a branch with no worktree, or no branch, comes back as is.
func gatherFacts(ctx context.Context, in FinishInput) (finishFacts, error) {
	name, path, onMain, err := finishTarget(ctx, in)
	if err != nil {
		return finishFacts{}, err
	}

	f := finishFacts{ed: edition.From(ctx), name: name, path: path, onMain: onMain}
	f.spike = TaskSpike(path, in.Storage, in.Task.ID)

	if f.dirty, err = gitx.Status(ctx, path); err != nil {
		return f, err
	}

	// a dirty tree or --keep without a spike refuses whatever else holds, so
	// nothing more is read. Only a spike's own checkout may be dirty, which
	// takes its request to tell
	if (len(f.dirty) > 0 && (f.spike == "" || onMain)) || (in.Flags.Keep && f.spike == "") {
		return f, nil
	}

	wss, err := agents.Agents(in.Main).Workspaces(ctx)
	if err != nil {
		return f, err
	}

	if !onMain {
		f.ws, f.mainWS = worktree.WorkspaceAt(wss, path), worktree.WorkspaceAt(wss, in.Main)
		f.self = gitx.Inside(in.Cwd, path) || (f.ws != nil && in.Workspace != "" && in.Workspace == f.ws.ID)
	}

	if f.def, err = stack.LocalDefault(ctx, in.Main); err != nil {
		return f, err
	}

	if f.others, err = otherBranches(ctx, in.Main, in.Task.ID, name); err != nil {
		return f, err
	}

	if in.Flags.WontDo != "" {
		f.dependents, f.dependErr = localDependents(ctx, in.Main, name)
	}

	f.pull, err = in.Host.BranchPR(ctx, name)
	if f.unpushed, err = neverPushed(ctx, in, name, err); err != nil {
		if !errors.Is(err, forge.ErrNotFound) {
			return f, err
		}

		f.pushErr = err
	}

	switch {
	case f.pushErr != nil:
	case f.unpushed && f.spike == "":
		if err := f.readUnpushed(ctx, in); err != nil {
			return f, err
		}
	case !f.unpushed:
		f.workPast = refuseWorkPastMerge(ctx, in, f.def, name, f.pull)

		if in.Flags.LeaveOpen {
			f.leaveOpenErr = refuseUnpushed(ctx, in.Main, name)
		}

		if f.pull.Status == forge.Open && !in.Flags.Merge && !in.Flags.LeaveOpen {
			f.owner, f.ownerErr = in.Host.Owner(ctx, f.pull)
		}

		if f.pull.Status == forge.Open && !in.Flags.LeaveOpen && in.Flags.WontDo == "" {
			f.text, f.textErr = prtext.Of(ctx, in.Main, f.pull, &stack.FetchOnce{})
		}

		if in.Flags.WontDo != "" && f.pull.Status != forge.Merged {
			f.stacked, f.stackErr = stackedURLs(ctx, in, name)
		}
	}

	f.task = in.Task

	if !f.unpushed && f.pushErr == nil && in.Flags.WontDo == "" && !in.Flags.LeaveOpen {
		switch {
		case f.pull.Status == forge.Merged && f.pull.Base != "" && f.pull.Base != f.def:
			f.absorbed, f.absorbedErr = absorbedInto(ctx, in.Host, in.Main, prefixOf(in), f.def, f.pull)
		case f.pull.Status == forge.Open || f.pull.Status == forge.Merged:
			f.task, f.members, f.added, f.syncNote = syncBundle(ctx, in, f.def, name)
		}
	}

	// a merge is what a sign-off holds: work already merged has nothing to wait for
	if !in.Flags.IgnoreSignOffs && in.Flags.WontDo == "" && !in.Flags.LeaveOpen && f.spike == "" &&
		(f.unpushed && f.pushErr == nil || f.pull.Status == forge.Open) {
		f.owed = owedSignOffs(ctx, in.Main, f.task.Members())
	}

	// read only where it decides: work of the task's own not landed yet
	if (f.unpushed && f.spike == "" && !f.empty && f.landedAt == "" && f.baseErr == nil) ||
		(!f.unpushed && f.pushErr == nil && f.pull.Status == forge.Open && !in.Flags.LeaveOpen) {
		f.trackerClosed = in.closedOnTracker(ctx, in.Task)
	}

	return f, nil
}

// otherBranches are the task's local branches besides name, such as an X-2
// started while X was still open.
func otherBranches(ctx context.Context, main, id, name string) ([]string, error) {
	x, err := stack.LoadBranchIndex(ctx, main)
	if err != nil {
		return nil, err
	}

	refs, err := x.Under(ctx, "refs/heads/", id, "")

	return slices.DeleteFunc(refs, func(b string) bool { return b == name }), err
}

// readUnpushed reads what landing a branch never pushed meets, so a refusal
// at the landing comes back before anything is asked or changed.
func (f *finishFacts) readUnpushed(ctx context.Context, in FinishInput) error {
	if f.liveBase = refuseLiveBase(ctx, in, f.name, f.def); f.liveBase != nil {
		return nil //nolint:nilerr // a live base is classify's refusal
	}

	base, err := LandingBase(ctx, in.Main, f.def)
	if err != nil {
		f.baseErr = err

		return nil //nolint:nilerr // a base it cannot read is classify's refusal
	}

	if f.own, err = stack.OwnBase(ctx, in.Main, f.name, base, in.Task.Members()); err != nil {
		return err
	}

	head := "refs/heads/" + f.name
	f.landedAt = landedBefore(ctx, in, base, f.name)

	if f.empty = alreadyLanded(ctx, in.Main, f.own, base, head); f.empty {
		return nil
	}

	if _, err := gitx.MergeTreeFrom(ctx, in.Main, f.own, base, head); err != nil {
		f.conflict = true

		return nil //nolint:nilerr // a conflict is classify's refusal
	}

	if f.method, _, err = in.Host.MergeMethod(ctx, in.Method); err != nil {
		return err
	}

	f.onBase = true
	if f.own != "" {
		if f.onBase, err = gitx.IsAncestor(ctx, in.Main, f.own, base); err != nil {
			return err
		}
	}

	if f.method == "--rebase" && f.onBase {
		f.ff, err = gitx.IsAncestor(ctx, in.Main, base, head)
	}

	return err
}

// classify maps the facts to one landing, or to the refusal that stops it.
// Every refusal comes before any choice, so nothing a user confirms is then
// refused. The choices still open come back together (choicesOf).
func classify(f finishFacts, in FinishInput) (finishDecision, []error, error) {
	d := finishDecision{
		name: f.name, path: f.path, place: inWorktree, def: f.def, pull: f.pull, spike: f.spike,
		ws: f.ws, mainWS: f.mainWS, self: f.self, own: f.own, landedAt: f.landedAt, others: f.others,
		task: f.task, members: f.members, added: f.added, syncNote: f.syncNote, absorbed: f.absorbed,
	}
	if f.onMain {
		d.place = inMainCheckout
	}

	id := ref.JoinSuffix(in.Task.ID, in.Suffix)

	// a spike with no PR closes and discards its experiment, so only it may
	// be dirty, and not in main's checkout, whose tree may hold anything
	closeSpike := f.spike != "" && f.unpushed && f.pushErr == nil

	switch {
	case in.Flags.Keep && f.spike == "":
		return d, nil, fmt.Errorf("--keep keeps a spike's experiment, and %s has no spike report", in.Task.ID)
	case len(f.dirty) > 0 && (!closeSpike || f.onMain):
		return d, nil, dirtyError(f.path, f.dirty)
	case f.pushErr != nil:
		return d, nil, f.pushErr
	case in.Caller.mergedOnly() && (f.unpushed || f.pull.Status != forge.Merged):
		return d, nil, errNotMerged
	case in.Flags.Keep && !closeSpike:
		return d, nil, fmt.Errorf(
			"--keep keeps a spike's experiment, and %s has a PR: finish it the normal way",
			in.Task.ID,
		)
	case in.Flags.Discard && !discardable(f):
		return d, nil, fmt.Errorf("--discard drops a branch whose task is closed on the tracker, and %s is not one: "+
			"finish %s without --discard", f.name, id)
	}

	var err error

	switch {
	case in.Flags.WontDo != "":
		err = classifyWontDo(f, in, &d, id)
	case closeSpike:
		d.kind = landingSpike
		if !f.onMain {
			d.dirty = f.dirty
		}
	case f.unpushed:
		err = classifyUnpushed(f, in, &d, id)
	default:
		err = classifyPull(f, in, &d, id)
	}

	if err != nil {
		return d, nil, err
	}

	if f.absorbedErr != nil {
		return d, nil, fmt.Errorf("telling whether %s, which %s merged into, has landed: %w",
			f.pull.Base, f.pull.URL, f.absorbedErr)
	}

	// only a landing is refused: a merged PR's cleanup, a --local finish and
	// a won't-do merge nothing
	if in.NoLanding != nil && d.wouldLand() {
		return d, nil, in.NoLanding
	}

	if len(f.owed) > 0 && d.wouldLand() {
		return d, nil, SignOffError{Task: in.Task.ID, Owed: f.owed}
	}

	// before anything leaves the machine: a block refuses with nothing changed
	if d.kind.landed() {
		if d.loreNote, err = checkLore(in, f.unpushed || f.pull.Status == forge.Open); err != nil {
			return d, nil, err
		}
	}

	choices := choicesOf(f, in, &d)

	return d, choices, nil
}

// classifyUnpushed settles a branch never pushed. Its earlier landing comes
// first, so an empty attempt of a landed task names that landing. The
// tracker's closed state follows, then what its local merge meets.
func classifyUnpushed(f finishFacts, in FinishInput, d *finishDecision, id string) error {
	switch {
	case f.liveBase != nil:
		return f.liveBase
	case f.baseErr != nil:
		return f.baseErr
	case f.empty && f.landedAt == "" && in.Caller.refuseEmpty():
		return fmt.Errorf("%s adds nothing to %s: nothing of %s to land; "+
			"if the task closed without code, run %s by hand to close it",
			f.name, f.def, in.Task.ID, nextaction.Finish.For(f.ed, id))
	case f.empty:
		// nothing merges, so no lore gate, rider or check applies
		d.kind = landingNothing

		return nil
	case f.trackerClosed && f.landedAt == "":
		if in.Flags.Discard {
			d.kind = landingDiscard

			return nil
		}

		return fmt.Errorf("%s is closed on the tracker, and %s holds commits of its own: "+
			"reopen the task to land them, or run %s --discard to drop the branch",
			in.Task.ID, f.name, nextaction.Finish.For(f.ed, id))
	case f.conflict:
		return fmt.Errorf(
			"%s conflicts with %s: run "+nextaction.Catchup.For(f.ed, "")+" in its worktree, then finish again",
			f.name,
			f.def,
		)
	case !f.onBase && f.method != "--squash" && f.landedAt != "":
		// the commits under own are an earlier attempt's, which landed squashed:
		// a catchup would merge them in again, so own is replayed alone
		return fmt.Errorf("%s landed before (%s), and %s starts on that attempt's old commits (up to %s), "+
			"which a %s would land again: replay its own commits onto %s "+
			"(git rebase --onto %s %s %s), then finish again",
			in.Task.ID, gitx.ShortSHA(f.landedAt), f.name, gitx.ShortSHA(f.own), strings.TrimPrefix(f.method, "--"),
			f.def, f.def, gitx.ShortSHA(f.own), f.name)
	case !f.onBase && f.method != "--squash":
		return fmt.Errorf("%s starts on another task's commits (up to %s), which a %s would land too: "+
			"run "+nextaction.Catchup.For(f.ed, "")+" in its worktree, then finish again",
			f.name, gitx.ShortSHA(f.own), strings.TrimPrefix(f.method, "--"))
	case f.method == "--rebase" && !f.ff:
		return fmt.Errorf("%s is behind %s, and a rebase lands only a fast-forward here: "+
			"run "+nextaction.Catchup.For(f.ed, "")+" in its worktree, then finish again", f.name, f.def)
	}

	d.kind = landingUnpushed

	return nil
}

// classifyPull settles a branch with a request to confirm, leave open or
// merge. A stacked or closed one is refused before anything is asked.
func classifyPull(f finishFacts, in FinishInput, d *finishDecision, id string) error {
	p := f.pull

	switch {
	case p.Status == forge.Merged:
		if f.workPast != nil {
			return f.workPast
		}

		d.kind = landingPull

		return nil
	case in.Flags.LeaveOpen:
		d.kind = landingLeftOpen

		return f.leaveOpenErr
	case p.Status != forge.Open:
		return fmt.Errorf("%s is %s without a merge: finish only finishes merged or mergeable work; "+
			"--local cleans up here and leaves it %s", p.URL, p.Status, p.Status)
	case f.trackerClosed:
		return fmt.Errorf("%s is closed on the tracker, and %s is still open: "+
			"run %s --local to leave the PR and clean up here, or reopen the task to merge it",
			in.Task.ID, p.URL, nextaction.Finish.For(f.ed, id))
	case p.Base != "" && p.Base != f.def:
		return fmt.Errorf("%s is stacked on %s, not %s: finish the task that branch belongs to first, "+
			"and its finish retargets this PR to %s", p.URL, p.Base, f.def, f.def)
	case f.ownerErr != nil:
		return fmt.Errorf("telling whose PR %s is: %w", p.URL, f.ownerErr)
	}

	d.kind = landingPull

	return nil
}

// discardable: --discard drops only a branch never pushed whose task the
// tracker closed while the branch still holds its own work.
func discardable(f finishFacts) bool {
	return f.unpushed && f.trackerClosed && !f.empty && f.landedAt == "" && f.spike == ""
}

// choicesOf is what the user still decides once nothing refuses. That is
// merging someone else's PR or one whose description is behind its head, the
// riders it closes, and closing this workspace.
func choicesOf(f finishFacts, in FinishInput, d *finishDecision) []error {
	var out []error

	if d.kind == landingPull && f.pull.Status == forge.Open && f.owner == forge.OwnerOther {
		out = append(out, ForeignPullError{URL: f.pull.URL, Author: f.pull.Author})
	}

	if d.kind == landingPull && f.pull.Status == forge.Open {
		if err := staleText(f, in, d); err != nil {
			out = append(out, err)
		}
	}

	if d.kind == landingPull || d.kind == landingUnpushed {
		if err := settleClose(in, d, d.kind == landingUnpushed); err != nil {
			out = append(out, err)
		}
	}

	if c := selfClose(f.ed, in, d); c != nil {
		out = append(out, c)
	}

	return out
}

// staleText asks a person before a merge takes a description the head moved
// past, and leaves anyone else, or a merge told to go on, a note for the
// report. A failed read is a note too: it must not block a merge the host allows.
func staleText(f finishFacts, in FinishInput, d *finishDecision) error {
	switch line := f.text.Line(); {
	case f.textErr != nil:
		d.textNote = "the PR's description was not checked against its head: " + f.textErr.Error()
	case len(f.text.Newer) == 0:
	case in.Caller.asksText() && !in.Flags.IgnoreText:
		return StaleTextError{URL: f.pull.URL, Line: line, Edited: f.text.Edited}
	default:
		d.textNote = "merged with a description " + line
	}

	return nil
}

// selfClose asks before a finish removes the checkout this process runs in.
// With nothing left to land a finish typed in its own workspace has nothing
// to confirm, but a shell inside a worktree no workspace shows still loses it.
func selfClose(ed edition.Edition, in FinishInput, d *finishDecision) error {
	if !d.self || in.Flags.Yes {
		return nil
	}

	// a won't-do is the user's own answer, so it is settled too
	settled := (d.kind == landingPull && d.pull.Status == forge.Merged) || d.kind == landingNothing ||
		d.kind == landingWontDo
	switch {
	case settled && d.ws == nil:
		return SelfCloseError{
			fmt.Sprintf("%s would remove the worktree and branch this shell is in (%s): "+
				"run it from the main checkout, or pass --yes to remove them after the report",
				nextaction.Finish.For(ed, in.Task.ID), d.path),
		}
	case !settled:
		return SelfCloseError{fmt.Sprintf("%s would close its own workspace (%s): "+
			"run it from the main checkout, or pass --yes to close this workspace after the report",
			nextaction.Finish.For(ed, in.Task.ID), cmp.Or(worktree.WorkspaceLabel(d.ws), d.name))}
	}

	return nil
}

// A SelfCloseError asks before a finish closes the workspace or removes the
// worktree it runs in. --yes answers it.
type SelfCloseError struct{ msg string }

func (e SelfCloseError) Error() string { return e.msg }

// A ChoicesError is every choice a finish still needs, asked together so the
// user answers once. Nothing has changed yet. Each choice is one of
// ForeignPullError, StaleTextError, RidersError, SelfCloseError and ParentError.
type ChoicesError struct {
	Task    string
	Choices []error
	CLI     string // the caller's command name, "" for f10's
}

func (e ChoicesError) Error() string {
	var b strings.Builder

	// an error, not a report line: the skill reads it, so the id stays plain
	b.WriteString(
		nextaction.Finish.For(edition.Of(e.CLI), e.Task) + " needs " + strconv.Itoa(len(e.Choices)) +
			" answers before it changes anything:",
	)

	for i, c := range e.Choices {
		fmt.Fprintf(&b, "\n  %d. %s", i+1, c.Error())
	}

	return b.String()
}

func (e ChoicesError) Unwrap() []error { return e.Choices }

// choicesError is one choice as itself, so its exit code and message stay
// what a caller of that one question reads, and several as a ChoicesError.
func choicesError(ed edition.Edition, task string, choices []error) error {
	switch len(choices) {
	case 0:
		return nil
	case 1:
		return choices[0]
	}

	return ChoicesError{Task: task, Choices: choices, CLI: ed.CLI()}
}

// dirtyError lists the uncommitted paths. It has no --force, because the
// work is the user's to commit or drop.
func dirtyError(path string, lines []string) error {
	var b strings.Builder

	fmt.Fprintf(&b, "worktree %s has uncommitted changes, commit or discard them first:", path)

	for _, l := range lines {
		b.WriteString("\n  " + l)
	}

	return errors.New(b.String())
}

// stackedURLs lists the open requests based on the task's branch.
func stackedURLs(ctx context.Context, in FinishInput, name string) ([]string, error) {
	prs, err := in.Host.StackedPRs(ctx, name)

	urls := make([]string, 0, len(prs))
	for _, p := range prs {
		urls = append(urls, p.URL)
	}

	return urls, err
}

// localDependents lists the local branches started --after the task's.
func localDependents(ctx context.Context, main, name string) ([]string, error) {
	records, err := branchmeta.LoadAll(ctx, main)

	return branchmeta.Dependents(records, name), err
}
