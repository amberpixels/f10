package lookaround

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
)

// Inputs binds the collectors to one project. A nil Host, Tasks or Local
// is that source absent; Project.Remote skips the local collector on purpose.
type Inputs struct {
	Project Project
	Prefix  string
	// Since is where reading starts: the state view's done window, or the
	// earliest span the feed may show.
	Since time.Time

	// Feed reads what changed since Since instead of where every task
	// stands: the host's activity, the tracker's list, and nothing local
	// unless the checkout is local only (Project.LocalOnly): then the host is
	// skipped, and the tracker too unless a driver answers it (Tasks set).
	Feed bool

	Host      *forge.Host
	HostError string // why there is no host, for the source's error

	// Viewer reads the host login of the signed-in user, beside the lists.
	// A nil Viewer or a failed read leaves Facts.Viewer empty.
	Viewer func(ctx context.Context) (string, error)

	Tasks func(ctx context.Context) ([]Task, error)

	// Assignees is Facts.Assignees.
	Assignees string

	// Pool reads the tracker's open tasks past the list's first page, for
	// the candidates. nil reads none. Its failure is a note on the tracker
	// source, and the list still counts.
	// It is given the listed tasks, whose statuses say what kind of tracker
	// answers.
	Pool func(ctx context.Context, listed []Task) ([]PoolTask, error)

	// RemoteOpen reports which of the open requests named hold a review of
	// the project's declared remote reviewer that nobody handled. nil
	// declares no such reviewer. A request's error is a note on the host
	// source, the request kept without it.
	RemoteOpen func(ctx context.Context, numbers []int) (map[int]bool, map[int]error)

	Local *LocalInputs

	// People is the user's map of one person's identities across the
	// sources; nil groups rows by whatever identity each source gives.
	People []Person

	// Now is the clock; nil is time.Now. A test fixes it so timings are
	// stable.
	Now func() time.Time
}

// Collect runs every collector at once and returns what each found, guarded:
// a collector that errors marks its source failed and contributes nothing,
// and every other one still runs. Each fills its own slot, so the sources
// keep their order whichever finishes first.
func Collect(ctx context.Context, in Inputs) Facts {
	now := time.Now
	if in.Now != nil {
		now = in.Now
	}

	f := Facts{
		Project: in.Project, Prefix: in.Prefix, Tasks: []Task{}, PRs: []PR{}, People: in.People,
		Assignees: in.Assignees,
		Edition:   edition.From(ctx),
		Sources:   make([]Source, 3),
	}

	var wg sync.WaitGroup

	timed := func(slot int, name string, run func() ([]string, error)) {
		wg.Go(func() {
			start := now()
			notes, err := run()
			s := Source{Name: name, OK: err == nil, Notes: notes, TookMS: now().Sub(start).Milliseconds()}

			if err != nil {
				s.Error = err.Error()
			}

			f.Sources[slot] = s
		})
	}

	skip := func(slot int, name string) { f.Sources[slot] = Source{Name: name, OK: true, Skipped: true} }

	switch {
	case in.Project.LocalOnly:
		f.Sources[0] = Source{Name: SourceHost, OK: true, Skipped: true, Notes: []string{NoteLocalOnly}}
	case in.Feed:
		timed(0, SourceHost, func() ([]string, error) {
			if in.Host == nil {
				return nil, errors.New(cmp.Or(in.HostError, "no host CLI"))
			}

			a, earlier, notes, err := collectActivity(ctx, in)
			if err == nil {
				f.Activity, f.Earlier = a, earlier
				f.Default, f.Bases, f.BasesUnread = collectBases(ctx, in, a.Requests)
			}

			return notes, err
		})
	default:
		timed(0, SourceHost, func() ([]string, error) {
			if in.Host == nil {
				return nil, errors.New(cmp.Or(in.HostError, "no host CLI"))
			}

			prs, def, notes, err := collectHost(ctx, in, localDefault(ctx, in))
			if err == nil {
				f.PRs, f.Default = prs, def
			}

			return notes, err
		})
	}

	// beside the sources, and no part of the host source: a failed read
	// leaves the user's rows unmarked, never the board without requests
	if in.Viewer != nil && in.Host != nil && !in.Project.LocalOnly {
		wg.Go(func() {
			if login, err := in.Viewer(ctx); err == nil {
				f.Viewer = login
			}
		})
	}

	if in.Project.LocalOnly && in.Tasks == nil {
		skip(1, SourceTracker)
	} else {
		timed(1, SourceTracker, func() ([]string, error) {
			if in.Tasks == nil {
				return nil, errors.New("no tracker")
			}

			tasks, err := in.Tasks(ctx)
			if err != nil {
				return nil, err
			}

			// the feed shows what changed, and draws no candidates
			if in.Pool == nil || in.Feed {
				f.Tasks = tasks

				return nil, nil
			}

			pool, err := in.Pool(ctx, tasks)
			if err != nil {
				f.Tasks = tasks

				//nolint:nilerr // a pool that failed is a note, and the list it rode with still counts
				return []string{"the backlog was not read: " + err.Error()}, nil
			}

			f.Tasks, f.Pool, f.PoolRead = withPoolStatus(tasks, pool), pool, true

			return nil, nil
		})
	}

	switch {
	case in.Project.Remote || in.Local == nil:
		skip(2, SourceLocal)
	case in.Feed && in.Project.LocalOnly:
		timed(2, SourceLocal, func() ([]string, error) {
			tips, err := collectTips(ctx, in.Local.Main)
			if err == nil {
				f.Tips = tips
			}

			return nil, err
		})
	case in.Feed:
		skip(2, SourceLocal)
	default:
		timed(2, SourceLocal, func() ([]string, error) {
			l, notes, err := collectLocal(ctx, *in.Local, in.Prefix, now())
			if err == nil {
				f.Local = l
			}

			return notes, err
		})
	}

	wg.Wait()

	return f
}

// localDefault is the default branch as the main checkout's origin names
// it, "" with no checkout read or no origin HEAD.
func localDefault(ctx context.Context, in Inputs) string {
	if in.Local == nil || in.Project.Remote {
		return ""
	}

	return strings.TrimPrefix(
		gitx.Out(ctx, in.Local.Main, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"),
		"origin/",
	)
}

// Unreachable is the board of a project no collector could run for. Every
// source carries the error, so a reader of several boards sees the project
// failed rather than empty; a project with no checkout keeps local skipped.
func Unreachable(p Project, err error, now time.Time, w Window, view string) Board {
	b := Board{
		Version: Version, GeneratedAt: now, View: view, Project: p, Window: w, Rows: []Row{},
	}

	if view == ViewFeed {
		b.Feed = &Feed{Rows: []FeedRow{}}
	}

	for _, name := range []string{SourceHost, SourceTracker, SourceLocal} {
		s := Source{Name: name, Error: err.Error()}
		if name == SourceLocal && p.Remote {
			s = Source{Name: name, OK: true, Skipped: true}
		}

		b.Sources = append(b.Sources, s)
	}

	return b
}

// withPoolStatus gives each listed task the status the pool read for it,
// which is the tracker's fuller word: a host's list says open where its
// pool names the issue status.
//
//nolint:lostfield // sets one field of the tasks it was given, and converts nothing
func withPoolStatus(tasks []Task, pool []PoolTask) []Task {
	status := make(map[string]string, len(pool))
	for _, p := range pool {
		status[strings.ToUpper(p.ID)] = p.Status
	}

	for i, t := range tasks {
		if s := status[strings.ToUpper(t.ID)]; s != "" {
			tasks[i].Status = s
		}
	}

	return tasks
}
