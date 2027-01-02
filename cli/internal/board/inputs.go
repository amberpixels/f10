package board

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/boardsnap"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/candidates"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksize"
)

func People(people []scope.Person) []lookaround.Person {
	out := make([]lookaround.Person, 0, len(people))
	for _, p := range people {
		out = append(out, lookaround.Person{Name: p.Name, Tracker: p.Tracker, Host: p.Host, Emails: p.Emails})
	}

	return out
}

// Collect derives one board per entry; one that could not be bound is
// a board whose sources all failed, so the others still render. The feed's
// span is chosen once every entry's facts are in: the day is the person's.
//
// Either view of a checkout over its default window is kept as a snapshot.
// With saved, such an entry answers from its snapshot when it has one, with
// no read. Its board is then as of the time the snapshot was read, and the
// second result says so for that entry.
func Collect(
	ctx context.Context,
	entries []scope.ScopeEntry,
	warn io.Writer,
	now time.Time,
	span Span,
	stateView, remote, saved bool,
	people []lookaround.Person,
) ([]lookaround.Board, []bool) {
	found := make([]*lookaround.Facts, len(entries))
	fromFile := make([]bool, len(entries))
	asOf := make([]time.Time, len(entries))
	failed := make([]error, len(entries))
	sem := make(chan struct{}, scope.ScopeParallel)

	var (
		wg     sync.WaitGroup
		warnMu sync.Mutex
	)

	for i, e := range entries {
		if e.Err != nil {
			continue
		}

		asOf[i] = now

		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			if span.Default && !remote && e.Repo == nil {
				r, err := snapshot(ctx, e.Target, now, span.From(), !stateView, saved)
				if err != nil {
					failed[i] = err

					return
				}

				warnMu.Lock()
				_, _ = io.WriteString(warn, r.warnings)
				warnMu.Unlock()

				// the found are shared with every caller of the read, so
				// what is the caller's own is set on a copy
				f, at := r.snap.Facts, r.snap.At
				if stateView {
					f, at = overlaid(ctx, r.project, r.snap)
				} else {
					laySizes(ctx, r.project, &f, trackerReadAt(r.snap))
				}

				f.People, f.Edition = people, edition.From(ctx)
				f.Email = readerEmail(ctx, f)
				found[i], asOf[i], fromFile[i] = &f, at, r.saved

				return
			}

			var in lookaround.Inputs
			if e.Repo != nil {
				in = repoInputs(*e.Repo, warn, span.From())
			} else {
				in = inputs(ctx, e.Target, warn, span.From(), remote)
			}

			in.People, in.Feed = people, !stateView
			f := lookaround.Collect(ctx, in)
			laySizes(ctx, f.Project.ID, &f, now)
			f.Email = readerEmail(ctx, f)
			found[i] = &f
		})
	}

	wg.Wait()

	view := lookaround.ViewFeed
	if stateView {
		view = lookaround.ViewState
	}

	var w lookaround.Window

	if span.Named != nil {
		w = *span.Named
	} else {
		var all []lookaround.Facts

		for _, f := range found {
			if f != nil {
				all = append(all, *f)
			}
		}

		w = lookaround.ChooseWindow(span.Today, span.LastWorkday, all...)
	}

	boards := make([]lookaround.Board, len(entries))

	for i, e := range entries {
		switch err := cmp.Or(e.Err, failed[i]); {
		case err != nil:
			p := lookaround.Project{ID: e.ID, Name: filepath.Base(e.Main), Checkout: e.Main}
			boards[i] = lookaround.Unreachable(p, err, now, w, view)
		case stateView:
			boards[i] = lookaround.Derive(*found[i], asOf[i], w.Since)
		default:
			boards[i] = lookaround.DeriveFeed(*found[i], asOf[i], w)
		}
	}

	return boards, fromFile
}

// Saved is the target's state board as last read and saved, derived for the
// caller's edition and people with no read at all. With none saved, ok is
// false.
//
//nolint:lostfield // derives a board from a file: nothing is converted field by field
func Saved(ctx context.Context, t *target.Target, now time.Time, people []lookaround.Person) (lookaround.Board, bool) {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)

	return SavedOf(ctx, ledger.Where(ctx, main).Project, main, now, people)
}

// SavedOf is Saved for a project already known by its id and its main
// checkout, so a reader of many projects runs no git for each.
func SavedOf(
	ctx context.Context, project, main string, now time.Time, people []lookaround.Person,
) (lookaround.Board, bool) {
	snap, ok := boardsnap.Load(boardsnap.Path(boardsnap.Key(ctx, project, main)))
	if !ok {
		return lookaround.Board{}, false
	}

	f, at := overlaid(ctx, project, snap)
	f.People, f.Edition = people, edition.From(ctx)
	f.Email = readerEmail(ctx, f)

	return lookaround.Derive(f, at, now.Add(-StateWindow)), true
}

// A SavedPool is the pool of a project's saved board, with who reads it.
type SavedPool struct {
	Tasks []lookaround.PoolTask
	// ReadAt is when the tracker was last read for it, zero when never
	ReadAt time.Time
	// Own reports a tracker assignee who is the reader. Known is false
	// where the reader is not known, and every task then counts as theirs
	Own   func(assignee string) bool
	Known bool
	// Unnamed is who the reader is known as where nothing says which tracker
	// name is theirs, nil otherwise
	Unnamed *Unnamed
}

// Unnamed is a reader whose tracker name is not known, by what is.
type Unnamed struct {
	Email, Login string
	// Entry is the name of their entry in the people map, "" with none
	Entry string
}

// SavedPoolOf is the pool of the project's saved board, with the status
// changes recorded since laid over it and no read at all. ok is false with
// no board saved.
func SavedPoolOf(ctx context.Context, project, main string, people []lookaround.Person) (SavedPool, bool) {
	snap, ok := boardsnap.Load(boardsnap.Path(boardsnap.Key(ctx, project, main)))
	if !ok {
		return SavedPool{}, false
	}

	f, _ := overlaid(ctx, project, snap)

	email := ""
	if main != "" {
		email, _ = gitx.Config(ctx, main, "user.email")
	}

	return poolFor(f, snap.ReadAt[lookaround.SourceTracker], time.Now(), people, email), true
}

// poolFor is the pool of f as the reader who commits as email sees it. The
// rows say which tracker name is theirs, since the pool has assignees alone.
//
//nolint:lostfield // reads the pool out of the facts: nothing is converted field by field
func poolFor(
	f lookaround.Facts, readAt, now time.Time, people []lookaround.Person, email string,
) SavedPool {
	f.People, f.Email = people, email
	me := lookaround.Derive(f, now, now.Add(-StateWindow)).Reader

	out := SavedPool{
		Tasks:  f.Pool,
		ReadAt: readAt,
		Own: func(assignee string) bool {
			return me.Is(assignee) || lookaround.OwnAssignee(people, assignee, email, f.Viewer)
		},
		Known: email != "" || f.Viewer != "",
	}

	if out.Known && f.Assignees == lookaround.AssigneeNames && me.Name == "" &&
		lookaround.TrackerName(people, email, f.Viewer) == "" {
		out.Unnamed = &Unnamed{
			Email: email, Login: f.Viewer, Entry: lookaround.MappedName(people, email, f.Viewer),
		}
	}

	return out
}

// laySizes lays the sizes this machine recorded over facts whose tracker was
// read at readAt, and returns the time of the newest one that changed a task.
// They are read whatever their age, because one the tracker dropped is here alone.
func laySizes(ctx context.Context, project string, f *lookaround.Facts, readAt time.Time) time.Time {
	rows := tasksize.Read(ctx, project)
	if len(rows) == 0 {
		return time.Time{}
	}

	var newest time.Time

	lay := func(t *lookaround.Task) {
		row := rows[tasksize.Key(t.ID)]

		size := tasksize.Settle(t.Size, readAt, row)
		if size != t.Size && row.At.After(newest) {
			newest = row.At
		}

		t.Size = size
	}

	// copies, because the facts are shared with every reader of the file
	f.Tasks, f.Pool = slices.Clone(f.Tasks), slices.Clone(f.Pool)

	for i := range f.Tasks {
		lay(&f.Tasks[i])
	}

	for i := range f.Pool {
		lay(&f.Pool[i].Task)
	}

	return newest
}

// overlaid is changesLaid with the recorded sizes laid over it too.
func overlaid(ctx context.Context, project string, snap boardsnap.Snapshot) (lookaround.Facts, time.Time) {
	f, at := changesLaid(ctx, project, snap)

	if newest := laySizes(ctx, project, &f, trackerReadAt(snap)); newest.After(at) {
		at = newest
	}

	return f, at
}

// trackerReadAt is when a snapshot's tasks were read.
func trackerReadAt(snap boardsnap.Snapshot) time.Time {
	if at := snap.ReadAt[lookaround.SourceTracker]; !at.IsZero() {
		return at
	}

	return snap.At
}

// changesLaid lays the changes recorded since each source was read over a
// snapshot's facts, with no host call. The board is then as of the newest
// change, because a recorded merge is later than the file.
func changesLaid(ctx context.Context, project string, snap boardsnap.Snapshot) (lookaround.Facts, time.Time) {
	f := snap.Facts
	liveLocal(ctx, snap, &f)
	liveBundles(ctx, project, &f)
	hostAt, trackerAt := snap.ReadAt[lookaround.SourceHost], snap.ReadAt[lookaround.SourceTracker]

	since := hostAt
	if since.IsZero() || !trackerAt.IsZero() && trackerAt.Before(since) {
		since = trackerAt
	}

	if project == "" || since.IsZero() {
		return f, snap.At
	}

	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
		Project: project, Kinds: follow.Kinds, Since: since,
	})
	if err != nil || len(events) == 0 {
		return f, snap.At
	}

	// a source never read holds nothing to lay a change over
	if hostAt.IsZero() {
		hostAt = snap.At
	}

	if trackerAt.IsZero() {
		trackerAt = snap.At
	}

	if newest := follow.Read(events).Overlay(&f, hostAt, trackerAt); newest.After(snap.At) {
		return f, newest
	}

	return f, snap.At
}

// liveLocal lays what this machine holds now over the snapshot's local facts,
// the agent host's listing included, which is shared for a few seconds.
// A question answered or a run ended since the full read would otherwise stay
// a row's move until the next one. A question no answer can reach any more is
// closed first, so the inbox drops it with the board.
func liveLocal(ctx context.Context, snap boardsnap.Snapshot, f *lookaround.Facts) {
	main := f.Project.Checkout
	if f.Local == nil || main == "" {
		return
	}

	root := f.Local.Root
	// a snapshot from before the root was kept, or a storage that moved
	if _, err := os.Stat(root); root == "" || err != nil {
		root = layout.Locate(ctx, main).StorageRoot.Path()
	}

	if root == "" {
		return
	}

	agents.SettleAsks(ctx, asks.Dir(ctx), root)

	f.Local = lookaround.RefreshLocal(ctx, lookaround.LocalInputs{
		Main:       main,
		StateDir:   state.Dir(ctx),
		InboxDir:   asks.Dir(ctx),
		TTL:        state.TTL(),
		SharedRoot: storage.Root(root),
		Agents:     agents.ReachableAgents(main),
	}, f.Prefix, *f.Local, snap.ReadAt[lookaround.SourceLocal], time.Now())
}

// liveBundles lays the sign-offs and each branch's bundle over the
// snapshot's local facts, from the ledger and the branch records. Neither
// waits for a full read, because a tick on a card must show on the next read.
func liveBundles(ctx context.Context, project string, f *lookaround.Facts) {
	if f.Local == nil || project == "" {
		return
	}

	// a copy: the snapshot may be shared with another reader
	local := *f.Local
	f.Local = &local

	if s, err := bundle.ReadSignOffs(ctx, ledger.Path(ctx), project); err == nil {
		local.SignOffs = s
	}

	main := f.Project.Checkout
	if main == "" {
		return
	}

	records, err := branchmeta.LoadAll(ctx, main)
	if err != nil {
		return
	}

	local.Branches = maps.Clone(local.Branches)

	for _, r := range records {
		b, ok := local.Branches[r.Branch]
		if !ok {
			continue
		}

		b.Riders = r.Riders
		if r.Task != "" {
			b.Task = r.Task
		}

		local.Branches[r.Branch] = b
	}
}

// readerEmail is the reader's git email where only it can find their entry
// in the people map, one that names emails and no host login. It is "" with
// no such entry, so most reads run no git for it.
func readerEmail(ctx context.Context, f lookaround.Facts) string {
	if f.Project.Checkout == "" || !slices.ContainsFunc(f.People, func(p lookaround.Person) bool {
		return p.Host == "" && len(p.Emails) > 0
	}) {
		return ""
	}

	email, _ := gitx.Config(ctx, f.Project.Checkout, "user.email")

	return email
}

// Mine marks the board's rows that are the user's own, by index: the user
// commits as the main checkout's git email and is signed in as the board's
// viewer. With neither known, no row is marked.
func Mine(ctx context.Context, b lookaround.Board) []bool {
	out, _ := Owned(ctx, b)

	return out
}

// Owned is Mine, and whether the user is known at all: with neither a git
// email nor a viewer, no row can be told from a teammate's.
func Owned(ctx context.Context, b lookaround.Board) ([]bool, bool) {
	out := make([]bool, len(b.Rows))

	email := ""
	if b.Project.Checkout != "" {
		email, _ = gitx.Config(ctx, b.Project.Checkout, "user.email")
	}

	if email == "" && b.Viewer == "" {
		return out, false
	}

	for i, r := range b.Rows {
		out[i] = r.Own || lookaround.Own(b.People, r.Who.Person, email, b.Viewer)
	}

	return out, true
}

// OwnChanges marks the changes board's rows that are the reader's, by index,
// by the rule the Day and the candidates use: their own, one nobody is named
// on, and a teammate's they took over. It reports whether the reader is
// known. The feed holds neither a learned tracker name nor a worktree, so
// both come from the project's saved state board.
func OwnChanges(ctx context.Context, b lookaround.Board) ([]bool, bool) {
	_, known := Owned(ctx, b)
	if b.Feed == nil {
		return nil, known
	}

	saved, own, here := lookaround.Board{}, []bool{}, map[string]bool{}
	email, main := "", b.Project.Checkout

	if main != "" {
		email, _ = gitx.Config(ctx, main, "user.email")
		saved, _ = SavedOf(ctx, b.Project.ID, main, time.Now(), b.People)
		own, _ = Owned(ctx, saved)
		here = finishedHere(ctx, b.Project.ID, b.Window.Since)
	}

	return changesOf(b, saved, own, here, email), known
}

// changesOf is OwnChanges over what it read: own are saved's rows that are
// the reader's, and here the tasks finished on this machine.
func changesOf(b, saved lookaround.Board, own []bool, here map[string]bool, email string) []bool {
	rows := make(map[string]int, len(saved.Rows))
	for i, r := range saved.Rows {
		rows[strings.ToUpper(r.Key)] = i
	}

	out := make([]bool, len(b.Feed.Rows))

	for i, r := range b.Feed.Rows {
		key := strings.ToUpper(r.Key)
		at, held := rows[key]

		var row lookaround.Row
		if held {
			row = saved.Rows[at]
		}

		// a finish removes the worktree, so the ledger says the task was here
		taken := here[key] || row.Where.Worktree != ""
		if lead, ok := rows[strings.ToUpper(row.In)]; ok && row.In != "" {
			taken = taken || saved.Rows[lead].Where.Worktree != ""
		}

		nobodys := r.Who.Person == "" && row.Who.Person == ""
		out[i] = held && own[at] || taken || nobodys || saved.Reader.Owns(b.People, r.Who, r.Task, email, b.Viewer)
	}

	return out
}

// finishedHere is the tasks finished on this machine since a time, by id in
// upper case. A failed read is none.
func finishedHere(ctx context.Context, project string, since time.Time) map[string]bool {
	out := map[string]bool{}

	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
		Project: project, Kind: ledger.TaskFinished, Since: since,
	})
	if err != nil {
		return out
	}

	for _, e := range events {
		out[strings.ToUpper(e.FinishedTask())] = true
	}

	return out
}

// A read is what one refresh of a project left: its snapshot, and the
// warnings it printed, which every caller sharing it gets.
type read struct {
	// project is the ledger's id of the project the snapshot is of
	project  string
	snap     boardsnap.Snapshot
	warnings string
	saved    bool // answered from the file, with no read
}

// refreshes holds the one read running per project, checkout and edition.
var refreshes singleflight.Group

// refreshTimeout ends a read no caller is left to cancel.
const refreshTimeout = 2 * time.Minute

// snapshot is the target's facts: the saved ones when saved asks for them
// and a file holds them, else a read, shared with whoever asks for the same
// project meanwhile. A source that fails in it keeps its last good data.
// feed reads the project's changes, which have a file of their own.
func snapshot(ctx context.Context, t *target.Target, now, since time.Time, feed, saved bool) (read, error) {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	project := ledger.Where(ctx, main).Project

	key := boardsnap.Key(ctx, project, main)
	if feed {
		key = boardsnap.FeedKey(ctx, project, main)
	}

	r, err := shared(ctx, key, now, saved,
		func(ctx context.Context, warn io.Writer) lookaround.Facts {
			in := inputs(ctx, t, warn, since, false)
			in.Feed = feed

			return lookaround.Collect(ctx, in)
		})
	r.project = project

	return r, err
}

// shared answers key's snapshot from its file, or from the one read of key
// running at a time, which collect makes and every caller waits on.
func shared(
	ctx context.Context,
	key string,
	now time.Time,
	saved bool,
	collect func(ctx context.Context, warn io.Writer) lookaround.Facts,
) (read, error) {
	path := boardsnap.Path(key)

	if saved {
		if snap, ok := boardsnap.Load(path); ok {
			return read{snap: snap, saved: true}, nil
		}
	}

	done := refreshes.DoChan(key, func() (any, error) {
		// the first caller's edition and environment, without its cancel: a
		// client that goes away must not end the read for the others
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
		defer cancel()

		var warnings bytes.Buffer

		f := collect(ctx, &warnings)
		old, kept := boardsnap.Load(path)
		snap := boardsnap.Merge(f, now, old, kept)

		if err := snap.Save(path); err != nil {
			fmt.Fprintf(&warnings, "%s: the board was not saved: %v\n", edition.From(ctx).CLI(), err)
		}

		return read{snap: snap, warnings: warnings.String()}, nil
	})

	select {
	case res := <-done:
		r, _ := res.Val.(read)

		return r, res.Err
	case <-ctx.Done():
		return read{}, ctx.Err()
	}
}

// inputs binds the collectors to the target. A checkout with no origin
// remote is local only: no host, and no tracker but a driver.
func inputs(
	ctx context.Context,
	t *target.Target,
	warn io.Writer,
	since time.Time,
	remote bool,
) lookaround.Inputs {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	place := ledger.Where(ctx, main)

	in := lookaround.Inputs{
		Project: lookaround.Project{ID: place.Project, Name: t.Layout.Project, Remote: remote},
		Prefix:  t.Effective.IDPrefix,
		Since:   since,

		Assignees: lookaround.AssigneeLogins,
	}

	if t.Driver() != nil || t.Files() {
		in.Assignees = lookaround.AssigneeNames
	}

	if !remote {
		in.Project.Checkout = main
	}

	in.Tasks = func(ctx context.Context) ([]lookaround.Task, error) {
		rows, err := stack.TaskRows(ctx, t, Page)
		if err != nil {
			return nil, err
		}

		return Tasks(hostops.SettleRows(rows, warn), t.Effective.IDPrefix), nil
	}

	in.Pool = func(ctx context.Context, listed []lookaround.Task) ([]lookaround.PoolTask, error) {
		rows, err := stack.PoolRows(ctx, t, poolStatuses(t.Effective.Candidates, listed, t.Driver() != nil), PoolPage)
		if err != nil {
			return nil, err
		}

		return PoolTasks(hostops.SettleRows(rows, warn), t.Effective.IDPrefix), nil
	}

	if t.Probes.RemoteURL == "" {
		in.Project.LocalOnly = true

		if t.Driver() == nil {
			in.Tasks, in.Pool = nil, nil
		}
	} else if h, err := hostops.HostOf(t); err != nil {
		in.HostError = err.Error()
	} else {
		in.Host = &h.Host
		in.Project.Host = h.Name
		in.Viewer = h.Login

		if t.Effective.Review.Remote() {
			in.RemoteOpen = func(ctx context.Context, numbers []int) (map[int]bool, map[int]error) {
				return remoteOpen(ctx, h, t.Effective.Review, numbers)
			}
		}
	}

	if !remote {
		in.Local = &lookaround.LocalInputs{
			Main:       main,
			StateDir:   state.Dir(ctx),
			InboxDir:   asks.Dir(ctx),
			TTL:        state.TTL(),
			LedgerPath: ledger.Path(ctx),
			ProjectID:  place.Project,
			Agents:     agents.ReachableAgents(main),
			SharedRoot: t.Layout.StorageRoot,
			Resolve:    t.IDOf(ctx),
		}
	}

	return in
}

// remoteOpen is which of the requests hold a review of the declared remote
// reviewer that nobody handled, by the one rule `f10 review pick` reads.
func remoteOpen(
	ctx context.Context, h hostops.Host, f facts.Review, numbers []int,
) (map[int]bool, map[int]error) {
	reviewers, errs := reviews.NewReviewers(ctx, h, f, numbers)
	open := make(map[int]bool, len(reviewers))
	sem := make(chan struct{}, scope.ScopeParallel)

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)

	// a request the batch could not load whole asks the host on each read
	for n, rv := range reviewers {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			_, err := rv.Pick(ctx)

			mu.Lock()
			defer mu.Unlock()

			switch {
			case err == nil:
				open[n] = true
			case !errors.Is(err, reviews.ErrNoReview):
				errs[n] = err
			}
		})
	}

	wg.Wait()

	return open, errs
}

// repoInputs binds the collectors to a repository with no checkout: its host
// alone, no driver, no priority labels, nothing local, as --remote reads.
func repoInputs(r scope.RepoRef, warn io.Writer, since time.Time) lookaround.Inputs {
	h := hostops.Host{Name: r.CLI, Repo: r.Repo()}

	return lookaround.Inputs{
		Project: lookaround.Project{ID: r.ID(), Name: r.Name(), Host: r.CLI, Remote: true},
		Prefix:  r.Prefix,
		Since:   since,
		Host:    &h.Host,
		Tasks: func(ctx context.Context) ([]lookaround.Task, error) {
			rows, err := h.ListIssues(ctx, "", r.Prefix, nil, Page)
			if err != nil {
				return nil, err
			}

			return Tasks(hostops.SettleRows(rows, warn), r.Prefix), nil
		},
	}
}

// PoolPage is how many open tasks the pool's read lists.
const PoolPage = 1000

// poolStatuses is the statuses the pool's read asks for: the project's own
// when it names both lists. For a list it leaves out, a tracker whose listed
// tasks carry statuses is asked for the default words. Any other is asked
// for every open task, because that list's default is no status by name. A
// driver is asked by the words once the project names a status, whatever the
// first page shows: it takes no call for every open task.
func poolStatuses(declared facts.Candidates, listed []lookaround.Task, driver bool) []string {
	if declared.Backlog != nil && declared.Deeper != nil {
		return slices.Concat(declared.Backlog, declared.Deeper)
	}

	statuses := make([]string, len(listed))
	for i, t := range listed {
		statuses[i] = t.Status
	}

	if candidates.Named(statuses) || driver && len(declared.Backlog)+len(declared.Deeper) > 0 {
		return slices.Concat(candidates.Words(declared))
	}

	return nil
}

// PoolTasks is the pool's rows in the board's shape, as Tasks reads them.
func PoolTasks(rows []hostops.Row, prefix string) []lookaround.PoolTask {
	tasks := Tasks(rows, prefix)
	out := make([]lookaround.PoolTask, len(rows))

	for i, r := range rows {
		out[i] = lookaround.PoolTask{Task: tasks[i], Parent: r.Parent, Mentions: r.Mentions, Category: r.StatusKey}
	}

	return out
}

// Tasks is tracker rows in the board's shape, the base in the project's
// id format since a driver may send the bare number.
func Tasks(rows []hostops.Row, prefix string) []lookaround.Task {
	out := make([]lookaround.Task, 0, len(rows))

	for _, r := range rows {
		after := cmp.Or(r.After, hostops.AfterIn(r.Body))
		if id := ref.Match(prefix, after); id != "" {
			after = id
		} else if prefix != "" && after != "" && strings.Trim(after, "0123456789") == "" {
			after = prefix + "-" + after
		}

		out = append(out, lookaround.Task{
			ID: r.ID, Title: r.Title, URL: r.URL, APIURL: r.APIURL, Status: r.Status, Priority: r.Priority,
			Size:     r.Size,
			Assignee: r.Assignee, After: after, Created: r.Created,
		})
	}

	return out
}
