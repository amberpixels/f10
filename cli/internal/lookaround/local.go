package lookaround

import (
	"cmp"
	"context"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agentwait"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runwait"
	"github.com/amberpixels/f10/cli/internal/seriesend"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/verdict"
)

// LocalInputs is where this machine keeps what the local collector reads.
type LocalInputs struct {
	Main       string // the main checkout
	StateDir   string // run state files
	InboxDir   string // the inbox of questions, "" reads none
	TTL        time.Duration
	SharedRoot storage.Root     // the storage root every checkout shares
	LedgerPath string           // "" reads no ledger
	ProjectID  string           // the ledger's project id
	Agents     agentctl.Backend // the agent backend, when reachable: read its workspaces; nil reads none
	// Resolve turns a task as typed (`117`, a url) into its id; nil keeps it
	Resolve func(string) string
}

// collectLocal reads this machine's facts. Git failing fails the source; a
// file or the ledger that cannot be read is a note. prefix spells a branch's
// task from its name where nothing links one.
//
//nolint:lostfield // readHost reads the agents into the same Local
func collectLocal(ctx context.Context, in LocalInputs, prefix string, now time.Time) (*Local, []string, error) {
	l := &Local{
		Branches:   map[string]Branch{},
		Plans:      map[string]time.Time{},
		Archived:   map[string]bool{},
		Findings:   map[string]Findings{},
		Verdicts:   map[string]string{},
		Finished:   map[string]bool{},
		FinishedAt: map[string]time.Time{},
		Series:     map[string][]SeriesPart{},
		Delivered:  map[string]bool{},
		SignOffs:   map[string]bundle.SignOff{},
		Workspaces: map[string]Workspace{},
	}

	var notes []string

	wts, err := gitx.Worktrees(ctx, in.Main)
	if err != nil {
		return nil, nil, err
	}

	def := gitx.Out(ctx, in.Main, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")

	for _, wt := range wts {
		l.Worktrees = append(l.Worktrees, worktreeOf(ctx, in.Main, def, wt))
	}

	branches, err := gitx.Refs(ctx, in.Main, "refs/heads/")
	if err != nil {
		return nil, nil, err
	}

	for _, name := range branches {
		l.Branches[name] = Branch{}
	}

	records, err := branchmeta.LoadAll(ctx, in.Main)
	if err != nil {
		return nil, nil, err
	}

	for _, r := range records {
		if r.Task == "" && r.Riders == nil && r.After == "" && r.Agent == "" && r.Finish == nil {
			continue
		}

		l.Branches[r.Branch] = BranchOf(r)
	}

	dropDeadFinish(l.Branches, in.SharedRoot.Path(), prefix)

	runs, err := state.List(in.StateDir, now, in.TTL)
	if err != nil {
		notes = append(notes, "runs not read: "+err.Error())
	}

	l.Runs = runsIn(ctx, in, runs, l)
	l.Root, l.Asks = in.SharedRoot.Path(), readAsks(in.InboxDir, in.SharedRoot.Path())

	l.Doing = drivestore.DoingAll(l.Root)

	notes = append(notes, readRoot(in.SharedRoot, l)...)
	compareReviews(ctx, in.Main, prefix, l)

	if in.LedgerPath != "" {
		notes = append(notes, readLedger(ctx, in.LedgerPath, in.ProjectID, in.Resolve, l)...)
	}

	if err := readHost(ctx, in, l); err != nil {
		notes = append(notes, "workspaces not read: "+err.Error())
	}

	return l, notes, nil
}

// readHost reads who works in each worktree from the agent host. A host
// that gives no agents leaves the workspaces known with no status, which is
// old by now, and the hooks' dialogs then say alone who waits.
func readHost(ctx context.Context, in LocalInputs, l *Local) error {
	known := l.Workspaces
	l.Workspaces, l.HostRead, l.Dialogs = map[string]Workspace{}, false, nil

	var (
		list *agentwait.Listing
		err  error
	)

	if in.Agents != nil {
		list, err = agentwait.List(ctx, in.Agents)
	}

	if list == nil {
		for path, ws := range known {
			l.Workspaces[path] = Workspace{ID: ws.ID, Label: ws.Label}
		}

		l.Dialogs = dialogsOf(in.StateDir, l.Runs)

		return err
	}

	waits := list.Waits(ctx, in.StateDir)

	// keyed by the worktree's own spelling, since that is what the
	// rows carry; Herdr may report the path through a symlink
	for _, ws := range list.Workspaces {
		for _, wt := range l.Worktrees {
			if ws.Path == "" || gitx.Resolved(ws.Path) != gitx.Resolved(wt.Path) {
				continue
			}

			// two workspaces can show one checkout, and both have its agents
			at := l.Workspaces[wt.Path]
			at.ID, at.Label, at.AgentStatus = ws.ID, ws.Label, string(ws.Status)

			for _, a := range list.Agents {
				if a.Workspace != ws.ID {
					continue
				}

				agent := PaneAgent{
					Name: a.Name, Status: string(a.Status), Session: a.Session, Workspace: cmp.Or(ws.Label, ws.ID),
				}
				if w, ok := waits[a.Slot]; ok {
					agent.Wait = &w
				}

				at.Agents = append(at.Agents, agent)
			}

			l.Workspaces[wt.Path] = at
		}
	}

	if l.HostRead = list.AgentsErr == nil; !l.HostRead {
		l.Dialogs = dialogsOf(in.StateDir, l.Runs)
	}

	return nil
}

func dialogsOf(stateDir string, runs []state.Run) map[string]agentwait.Wait {
	out := map[string]agentwait.Wait{}

	for _, r := range runs {
		if w, ok := agentwait.Recorded(stateDir, r.Session); ok {
			out[r.Session] = w
		}
	}

	return out
}

// worktreeOf is one checkout with the commits its branch holds past def.
//
// One log counts the commits past the base and who wrote them. The sha comes
// first, so a commit with no author email still counts after trimming.
// Signatures are off, so log.showSignature adds none.
func worktreeOf(ctx context.Context, main, def string, wt gitx.Worktree) Worktree {
	w := Worktree{Path: wt.Path, Branch: wt.Branch}
	if wt.Branch != "" && def != "" && wt.Branch != strings.TrimPrefix(def, "origin/") {
		// the commit time comes last, so a line with no email still reads
		log, err := gitx.Exec(ctx, main, "log", "--no-show-signature", "--format=%H %ae %ct", def+".."+wt.Branch)
		if err == nil && log != "" {
			for line := range strings.SplitSeq(log, "\n") {
				w.Ahead++

				fields := strings.Fields(line)
				if len(fields) < 2 {
					continue
				}

				if sec, err := strconv.ParseInt(fields[len(fields)-1], 10, 64); err == nil {
					if at := time.Unix(sec, 0).UTC(); at.After(w.Tip) {
						w.Tip = at
					}

					fields = fields[:len(fields)-1]
				}

				if len(fields) < 2 {
					continue
				}

				if email := fields[1]; !slices.ContainsFunc(w.Emails, func(e string) bool {
					return strings.EqualFold(e, email)
				}) {
					w.Emails = append(w.Emails, email)
				}
			}
		}
	}

	return w
}

// BranchOf is what a branch's own record says of it.
func BranchOf(r branchmeta.Record) Branch {
	b := Branch{Task: r.Task, Riders: r.Riders, After: r.After, Finish: r.Finish}

	if r.Agent != "" {
		p := agentctl.ParseRecorded(r.Agent)
		b.Model, b.Agent = p.Model, p.Short()
	}

	return b
}

// runsIn is the runs that stand in one of l's checkouts. A run that names no
// task takes its branch's.
func runsIn(ctx context.Context, in LocalInputs, runs []*state.Run, l *Local) []state.Run {
	var out []state.Run

	for _, r := range runs {
		for _, wt := range l.Worktrees {
			if r.Root == "" || !gitx.SamePath(r.Root, wt.Path) {
				continue
			}

			run := *r
			if run.Task == "" {
				run.Task = ref.TypedLead(l.Branches[wt.Branch].Task)
			}

			out = append(out, *runwait.Settled(ctx, in.Main, in.SharedRoot, wt.Branch, &run))

			break
		}
	}

	return out
}

// readAsks is what the inbox at dir holds of each task of the project at
// root: its open question, else the one answered last.
func readAsks(dir, root string) map[string]Asked {
	if dir == "" || root == "" {
		return nil
	}

	out := map[string]Asked{}

	// a failed read leaves the tasks unasked, as an inbox with nothing in it
	answered, _ := asks.AnsweredIn(dir, root, time.Time{})
	for _, a := range answered {
		if a.Task == "" || a.By == asks.ByCancelled {
			continue
		}

		finish := a.Skill == "finish"
		stopped := false

		// a batch's finish has its answer once the batch took it
		waiting := a.DeliveredAt.IsZero()
		if finish {
			waiting = a.TakenAt.IsZero()
		}

		if waiting && a.Drive > 0 {
			_, running := drivestore.Probe(root, drivestore.DriveKey(a.Drive))
			stopped = !running
		}

		out[strings.ToUpper(a.Task)] = Asked{
			At: a.AskedAt, Text: a.Text, Finish: finish, Waiting: waiting, Stopped: stopped,
		}
	}

	open, _ := asks.OpenIn(dir, root)
	for _, a := range open {
		if a.Task != "" {
			out[strings.ToUpper(a.Task)] = Asked{Open: true, At: a.AskedAt, Text: a.Text, Finish: a.Skill == "finish"}
		}
	}

	return out
}

// RefreshLocal is old, read at at, with what changes here between two full reads
// read again. That is the runs, the questions, what the batches do, the plans, the verdicts and the
// review rounds. A worktree a run stands in is added where old lacks it. What
// failed to read stays as old has it.
//
//nolint:lostfield // the rest of the inputs and of old belong to a full read
func RefreshLocal(ctx context.Context, in LocalInputs, prefix string, old Local, at, now time.Time) *Local {
	l := old
	l.Root = in.SharedRoot.Path()
	l.Asks = readAsks(in.InboxDir, l.Root)
	l.Doing = drivestore.DoingAll(l.Root)

	if runs, err := state.List(in.StateDir, now, in.TTL); err == nil {
		newWorktrees(ctx, in.Main, runs, &l)
		l.Runs = runsIn(ctx, in, runs, &l)
	}

	// a host that fails is no reason to fail a saved board
	_ = readHost(ctx, in, &l)

	if len(dirEntries(l.Root)) == 0 {
		return &l
	}

	l.Plans, l.Archived = map[string]time.Time{}, map[string]bool{}
	readPlans(in.SharedRoot, &l)

	// a file written while the full read ran may have been missed by it
	since := at
	if !since.IsZero() {
		since = since.Add(-time.Minute)
	}

	l.Verdicts = map[string]string{}
	_ = readVerdicts(in.SharedRoot, &l, old.Verdicts, since)

	l.Findings = map[string]Findings{}
	_ = readRounds(in.SharedRoot, &l, old.Findings)

	// only a round that changed is compared again: that takes git per branch
	moved := Local{Branches: l.Branches, Findings: map[string]Findings{}}

	for id, fd := range l.Findings {
		if have, ok := old.Findings[id]; !ok || !have.At.Equal(fd.At) {
			moved.Findings[id] = fd
		}
	}

	if len(moved.Findings) > 0 {
		compareReviews(ctx, in.Main, prefix, &moved)
		maps.Copy(l.Findings, moved.Findings)
	}

	return &l
}

// foreign is the run roots found to be no worktree of a main checkout, by
// both paths: a run of another project costs one git call, not one a read.
var foreign sync.Map

// newWorktrees adds the project's worktrees that a run stands in and l does
// not know, such as one of a task started since the full read. Git is asked
// only when a run stands outside every known one.
func newWorktrees(ctx context.Context, main string, runs []*state.Run, l *Local) {
	known := func(path string) bool {
		return slices.ContainsFunc(l.Worktrees, func(w Worktree) bool { return gitx.SamePath(w.Path, path) })
	}

	outside := func(r *state.Run) bool {
		if r.Root == "" || known(r.Root) {
			return false
		}

		_, elsewhere := foreign.Load(main + "\x00" + r.Root)

		return !elsewhere
	}
	if main == "" || !slices.ContainsFunc(runs, outside) {
		return
	}

	wts, err := gitx.Worktrees(ctx, main)
	if err != nil {
		return
	}

	var added []gitx.Worktree

	for _, r := range runs {
		if !outside(r) {
			continue
		}

		i := slices.IndexFunc(wts, func(wt gitx.Worktree) bool { return gitx.SamePath(r.Root, wt.Path) })

		switch {
		case i < 0:
			foreign.Store(main+"\x00"+r.Root, true)
		case !slices.ContainsFunc(added, func(wt gitx.Worktree) bool { return wt.Path == wts[i].Path }):
			added = append(added, wts[i])
		}
	}

	if len(added) == 0 {
		return
	}

	def := gitx.Out(ctx, main, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	l.Worktrees, l.Branches = slices.Clone(l.Worktrees), maps.Clone(l.Branches)

	if l.Branches == nil {
		l.Branches = map[string]Branch{}
	}

	for _, wt := range added {
		l.Worktrees = append(l.Worktrees, worktreeOf(ctx, main, def, wt))

		if _, ok := l.Branches[wt.Branch]; !ok && wt.Branch != "" {
			l.Branches[wt.Branch] = Branch{}
		}
	}

	records, err := branchmeta.LoadAll(ctx, main)
	if err != nil {
		return
	}

	for _, r := range records {
		if b, ok := l.Branches[r.Branch]; ok && b.Task == "" {
			l.Branches[r.Branch] = BranchOf(r)
		}
	}
}

func readRoot(root storage.Root, l *Local) []string {
	readPlans(root, l)

	// a finished task has no live rounds, so its series come from the
	// archive, listed once. A PR closed unmerged was replaced, and is no part
	for id, ends := range seriesend.All(root.Reviews("")) {
		for _, end := range ends {
			if end.PR > 0 && end.Outcome != seriesend.Closed {
				l.Series[id] = append(l.Series[id], SeriesPart{PR: end.PR, At: end.At, Part: end.Part, Left: end.Left})
			}
		}
	}

	return append(readRounds(root, l, nil), readVerdicts(root, l, nil, time.Time{})...)
}

func readPlans(root storage.Root, l *Local) {
	for _, e := range dirEntries(root.Plans()) {
		if id, ok := strings.CutSuffix(e.Name(), ".md"); ok && !e.IsDir() {
			if info, err := e.Info(); err == nil {
				if at, seen := l.Plans[id]; !seen || info.ModTime().After(at) {
					l.Plans[id] = info.ModTime()
				}
			}
		}
	}

	for _, e := range dirEntries(root.Archive()) {
		name := strings.TrimSuffix(e.Name(), ".md")
		if id, _, ok := strings.Cut(name, "."); ok {
			name = id
		}

		l.Archived[name] = true
	}
}

// readRounds reads each task's latest review round. A round old holds, whose
// file has not changed since, is taken from it with its count of commits.
func readRounds(root storage.Root, l *Local, old map[string]Findings) []string {
	var notes []string

	for _, e := range dirEntries(root.Reviews("")) {
		// archive/ holds the series of finished PRs, no task's live rounds
		if !e.IsDir() || e.Name() == storage.ArchiveDir {
			continue
		}

		path := findings.Latest(root.Reviews(e.Name()))
		if path == "" {
			continue
		}

		if have, ok := old[e.Name()]; ok {
			if info, err := os.Stat(path); err == nil && info.ModTime().Equal(have.At) {
				l.Findings[e.Name()] = have

				continue
			}
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			notes = append(notes, err.Error())

			continue
		}

		f, err := findings.Parse(string(raw))
		if err != nil {
			notes = append(notes, path+": "+err.Error())

			continue
		}

		fd := Findings{Round: storage.NumberOf(path)}
		if r, err := strconv.Atoi(f.Round); err == nil {
			fd.Round = r
		}

		fd.Open = f.Tally().Open
		// a dirty round read the uncommitted tree, which its snapshot keeps
		var mark string

		fd.Reviewed, mark, _ = strings.Cut(strings.TrimSpace(f.Reviewed), " ")
		fd.Dirty, fd.Snapshot = strings.Contains(mark, "dirty"), strings.TrimSpace(f.Snapshot)

		if info, err := os.Stat(path); err == nil {
			fd.At = info.ModTime()
		}

		if have, ok := l.Findings[e.Name()]; !ok || fd.Round >= have.Round {
			l.Findings[e.Name()] = fd
		}
	}

	return notes
}

// readVerdicts reads each task's latest verdict. A file not written after
// since says what old holds, and is not opened.
func readVerdicts(root storage.Root, l *Local, old map[string]string, since time.Time) []string {
	var notes []string

	for _, e := range dirEntries(root.Verdicts("")) {
		if !e.IsDir() {
			continue
		}

		path := verdict.Latest(root.Verdicts(e.Name()))
		if path == "" {
			continue
		}

		if info, err := os.Stat(path); err == nil && !info.ModTime().After(since) {
			if v, ok := old[e.Name()]; ok {
				l.Verdicts[e.Name()] = v
			}

			continue
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			notes = append(notes, err.Error())

			continue
		}

		v, err := verdict.Parse(string(raw))
		if err != nil {
			notes = append(notes, path+": "+err.Error())

			continue
		}

		if !v.Idea() {
			l.Verdicts[e.Name()] = v.Verdict
		}
	}

	return notes
}

func readLedger(ctx context.Context, path, project string, resolve func(string) string, l *Local) []string {
	events, err := ledger.ReadEvents(ctx, path, ledger.Filter{
		Project: project, Kinds: []string{ledger.TaskFinished, ledger.ParentDelivered, ledger.TaskSignoff},
	})
	if err != nil {
		return []string{"ledger not read: " + err.Error()}
	}

	finishedFrom(events, resolve, l)
	deliveredFrom(events, l)

	l.SignOffs = bundle.SignOffs(events)

	return nil
}

// deliveredFrom marks each parent a finish left open with every subtask done.
// The parent's newest row holds, so one closed or kept open since is no longer
// ready to finish.
func deliveredFrom(events []ledger.Event, l *Local) {
	for _, e := range events {
		if e.Kind != ledger.ParentDelivered {
			continue
		}

		if p, err := ledger.Decode[*ledger.ParentDeliveredPayload](e); err == nil && p.GetParent() != "" {
			if p.GetOutcome() == ledger.ParentLeft {
				l.Delivered[p.GetParent()] = true
			} else {
				delete(l.Delivered, p.GetParent())
			}
		}
	}
}

// finishedNow is a ledger finish still standing.
func finishedNow(l *Local, id string) bool {
	_, live := l.Plans[id]

	return LedgerFinishStands(l.Finished[id], live, false, false) // a local read: no tracker
}

// finishedFrom marks each task a finish row names; resolve turns the
// argument as typed into an id, nil keeping it as typed.
func finishedFrom(events []ledger.Event, resolve func(string) string, l *Local) {
	for _, e := range events {
		if e.Kind != ledger.TaskFinished {
			continue
		}

		id := e.FinishedTask()
		if id != "" && resolve != nil {
			id = resolve(id)
		}

		if id != "" {
			l.Finished[id] = true

			if e.At.After(l.FinishedAt[id]) {
				l.FinishedAt[id] = e.At
			}
		}
	}
}

// reviewKeeps are the steps whose commits after a review are the review's
// own work, and catchup only brings the base in.
var reviewKeeps = []string{"review", "resolve", "judge", "cleanup", "catchup"}

// compareReviews counts, for each task with a branch here, the commits its
// branch holds past the commit its latest round reviewed. A sha this clone
// lacks leaves the round uncompared.
func compareReviews(ctx context.Context, main, prefix string, l *Local) {
	for name, b := range l.Branches {
		id := b.Task
		if id != "" {
			id = ref.TypedLead(id)
		} else if members := ref.Members(prefix, name); members != nil {
			id = members[0]
		} else {
			id = ref.Match(prefix, name)
		}

		fd, ok := l.Findings[id]
		if !ok || fd.Reviewed == "" || fd.Compared {
			continue
		}

		// a branch rebased since the review no longer holds the reviewed
		// commit, and counting from it would count the whole branch
		if in, err := gitx.IsAncestor(ctx, main, fd.Reviewed, name); err != nil || !in {
			continue
		}

		// the commit that carries a dirty round's tree is the reviewed work
		// itself: new work starts after it, and with no snapshot to find it
		// by the round stays uncompared
		reviewedTree := ""

		if fd.Dirty {
			if fd.Snapshot == "" {
				continue
			}

			tree, err := gitx.Exec(ctx, main, "rev-parse", "--verify", "--quiet", fd.Snapshot+"^{tree}")
			if err != nil || strings.TrimSpace(tree) == "" {
				continue
			}

			reviewedTree = strings.TrimSpace(tree)
		}

		// first parents only: a merge of the base brings the base's own commits
		log, err := gitx.Exec(ctx, main, "log", "--no-show-signature", "--first-parent",
			"--format=%H%x09%P%x09%T%x09%(trailers:key=Step,valueonly,separator=%x2C)", fd.Reviewed+".."+name)
		if err != nil {
			continue
		}

		behind, found := 0, reviewedTree == ""

		// newest first, so the count stops at the commit holding the reviewed tree
		for line := range strings.SplitSeq(log, "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) < 4 || fields[0] == "" {
				continue
			}

			if reviewedTree != "" && fields[2] == reviewedTree {
				found = true

				break
			}

			if len(strings.Fields(fields[1])) > 1 {
				continue
			}

			step := flow.Parse(strings.TrimSpace(strings.Split(fields[3], ",")[0])).Step
			if !slices.Contains(reviewKeeps, step) {
				behind++
			}
		}

		// the reviewed tree is in no commit yet, or was changed before it was committed
		if !found {
			continue
		}

		fd.Compared, fd.Behind = true, behind
		l.Findings[id] = fd
	}
}

func dirEntries(dir string) []fs.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	return entries
}

// collectTips is every local branch's last commit time, one git call: the
// feed of a checkout with no host to read.
func collectTips(ctx context.Context, main string) ([]Tip, error) {
	out, err := gitx.Exec(
		ctx,
		main,
		"for-each-ref",
		"--format=%(refname:short) %(committerdate:iso-strict)",
		"refs/heads/",
	)
	if err != nil {
		return nil, err
	}

	var tips []Tip

	for line := range strings.SplitSeq(out, "\n") {
		name, at, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}

		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			continue
		}

		tips = append(tips, Tip{Branch: name, At: t})
	}

	return tips, nil
}

// dropDeadFinish forgets a finish record whose task's lease nobody holds:
// the drive that wrote it was killed before it could clear it.
func dropDeadFinish(branches map[string]Branch, root, prefix string) {
	for name, b := range branches {
		if b.Finish == nil {
			continue
		}

		lead := b.Task
		if lead != "" {
			lead = ref.TypedLead(lead)
		} else {
			if members := ref.Members(prefix, name); members != nil {
				lead = members[0]
			} else {
				lead = ref.Match(prefix, name)
			}
		}

		if _, held := drivestore.Probe(root, lead); root == "" || lead == "" || !held {
			b.Finish = nil
			branches[name] = b
		}
	}
}
