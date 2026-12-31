package api

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/target"
)

// SettingsPoll is how often the settings files of an open project are read
// again: a handful of small files. A variable so tests need not wait.
var SettingsPoll = 2 * time.Second

const watchOff = "off"

// A settingsWatch tells open pages that a settings file changed, by a call or
// by hand, and has the daemon take the change. It reads only the projects a
// page has open, and no loop runs while there is none.
type settingsWatch struct {
	sup Supervisor

	mu       sync.Mutex
	projects map[string]*heldSettings // by main checkout
	running  bool

	acting sync.Mutex // one reaction to a change at a time
}

// heldSettings is one project a page has, or had, open.
type heldSettings struct {
	//nolint:containedctx // the newest caller's edition, without its cancel
	ctx   context.Context
	main  string
	place ledger.Place
	until time.Time
	// marks are the files as last read. They outlive the hold, so a page that
	// comes back hears of an edit made while it was hidden
	marks map[string]string
	watch string // the watch setting in force, guarded by acting
}

func mainRoot(t *target.Target) string { return cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot) }

// hold watches t's project for follow.Hold from now, and tells what changed
// since it was last read. A project first seen has nothing to compare with.
func (w *settingsWatch) hold(ctx context.Context, t *target.Target) {
	main := mainRoot(t)
	files := settings.Files(ctx, t)

	w.mu.Lock()
	h := w.projects[main]
	w.mu.Unlock()

	// git runs, so outside the lock
	var place ledger.Place
	if h == nil {
		place = ledger.Where(ctx, main)
	}

	w.mu.Lock()

	if h = w.projects[main]; h == nil {
		h = &heldSettings{main: main, place: place, marks: map[string]string{}, watch: t.Effective.Watch}

		if w.projects == nil {
			w.projects = map[string]*heldSettings{}
		}

		w.projects[main] = h
	}

	h.ctx, h.until = context.WithoutCancel(ctx), time.Now().Add(follow.Hold)

	for _, f := range files {
		if _, known := h.marks[f]; !known {
			h.marks[f] = settings.MarkFile(f)
		}
	}

	if !w.running {
		w.running = true

		go w.loop(SettingsPoll)
	}

	w.mu.Unlock()

	w.look(t)
}

// look reads the files of t's project now, for a caller that just changed one.
func (w *settingsWatch) look(t *target.Target) {
	w.mu.Lock()
	h := w.projects[mainRoot(t)]
	w.mu.Unlock()

	if h != nil {
		w.compare(h)
	}
}

func (w *settingsWatch) loop(every time.Duration) {
	for {
		time.Sleep(every)

		var held []*heldSettings

		w.mu.Lock()

		for _, h := range w.projects {
			if h.until.After(time.Now()) {
				held = append(held, h)
			}
		}

		if len(held) == 0 {
			w.running = false
			w.mu.Unlock()

			return
		}

		w.mu.Unlock()

		for _, h := range held {
			w.compare(h)
		}
	}
}

// compare tells the files whose mark moved, in one row. The read is under the
// lock: a mark read before a change and compared after it would tell the
// change twice.
func (w *settingsWatch) compare(h *heldSettings) {
	w.mu.Lock()

	var changed []string

	for file, was := range h.marks {
		if now := settings.MarkFile(file); now != was {
			h.marks[file] = now
			changed = append(changed, file)
		}
	}

	ctx := h.ctx
	w.mu.Unlock()

	if len(changed) == 0 {
		return
	}

	w.tell(ctx, h, changed)
	w.take(ctx, h, changed)
}

func (w *settingsWatch) tell(ctx context.Context, h *heldSettings, changed []string) {
	names := make([]string, len(changed))
	for i, f := range changed {
		names[i] = filepath.Base(f)
	}

	slices.Sort(names)

	e, err := ledger.NewEvent(ledger.SettingsChanged, &f10v1.SettingsChanged{Files: slices.Compact(names)})
	if err != nil {
		return
	}

	e.Project, e.ProjectLocal, e.Checkout = h.place.Project, h.place.ProjectLocal, h.main
	e.Source = ledger.Observed

	ledger.Record(ctx, e)
}

// take has the daemon act on a change now. By itself it would wait for its
// next pass or tick, and never see a watch that was turned on again.
func (w *settingsWatch) take(ctx context.Context, h *heldSettings, changed []string) {
	named := func(name string) bool {
		return slices.ContainsFunc(changed, func(f string) bool { return filepath.Base(f) == filepath.Base(name) })
	}

	if named(facts.UserRemoteFile) {
		w.sup.ReconcileRemote()
	}

	if named("project.md") {
		w.rewatch(ctx, h)
	}
}

// rewatch runs the watched project's next pass at once. A project the daemon
// does not watch is handed to it only when its watch was turned on. A pass
// finishes merged tasks and removes their worktrees, and no other edit asks
// for that.
func (w *settingsWatch) rewatch(ctx context.Context, h *heldSettings) {
	w.acting.Lock()
	defer w.acting.Unlock()

	t, err := target.At(ctx, h.main, false, "config")
	if err != nil || target.Refusal(t.Effective) != nil {
		return // a file with a mistake in it changes nothing yet
	}

	was := h.watch
	h.watch = t.Effective.Watch
	root := t.Layout.StorageRoot.Path()

	// also for a project still listed: the pass that read off may be running,
	// and drops the project as it ends unless it was handed over since
	if was == watchOff && h.watch != watchOff {
		_, _ = w.sup.WatchProject(root, h.main, w.sup.SessionEnv())
	} else if slices.ContainsFunc(w.sup.Status().Watches, func(o daemon.Watch) bool { return o.Root == root }) {
		w.sup.Nudge(root, "", "settings changed", true)
	}
}
