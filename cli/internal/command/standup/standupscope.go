package standup

import (
	"cmp"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/standup"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// standupTracker keys where the target's task ids live. A host's issues and
// a files tracker belong to the repository, so each is its own project:
// GH-12 in two repositories is two issues. Any other tracker is shared by
// kind and prefix.
func standupTrackerFor(t *target.Target) (standup.Tracker, string) {
	tr := standup.Tracker{Kind: t.Effective.TrackerKind.String(), Prefix: t.Effective.IDPrefix}

	if tr.Prefix != "" && !t.HostCloses() && !t.Files() {
		tr.Key = "tracker\x00" + tr.Kind + "\x00" + tr.Prefix

		return tr, tr.Prefix
	}

	tr.Key = "repo\x00" + cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)

	return tr, t.Layout.Project
}

// collectTarget collects one checkout, its repository and tracker named.
func collectTarget(ctx context.Context, t *target.Target, since time.Time) (standup.Input, error) {
	tr, project := standupTrackerFor(t)
	src := standup.Source{
		Dir:    t.Layout.CheckoutRoot,
		Main:   cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Prefix: t.Effective.IDPrefix,
		Upkeep: t.Effective.UpkeepPaths,
	}

	// standup only reads, so a 5xx is safe to retry
	if h := hostops.OptionalHostOf(t); h != nil {
		host := h.Host
		host.RetryTransient = true
		src.Host = &host
	}

	in, err := standup.Collect(ctx, src, since)
	if err != nil {
		return standup.Input{}, err
	}

	in.Repo, in.Project, in.Tracker = t.Layout.Project, project, tr

	if in.Ledger, err = readLedger(ctx, t, src.Main, since); err != nil {
		return standup.Input{}, err
	}

	savedDay := in.Ledger != nil && t.Effective.Calendar.Mode == "" && day.FoldNow(in.Ledger.Now).LastDay != ""
	if in.Week, err = scope.CalendarOf(t.Effective.Calendar, savedDay); err != nil {
		return standup.Input{}, err
	}

	return in, nil
}

// readLedger is the project's sessions active since, the person's
// checkouts to keep them by, and the drive records; nil with no ledger.
func readLedger(ctx context.Context, t *target.Target, main string, since time.Time) (*standup.Ledger, error) {
	path := ledger.Path(ctx)
	if !fsx.Exists(path) {
		return nil, nil //nolint:nilnil // no ledger is not an error
	}

	events, err := ledger.ReadScope(ctx, path, ledger.SinceScope(ledger.Where(ctx, main).Project, since))
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	// Now's rows are read whole: a task put off in the period can have joined long before
	now, err := ledger.ReadEvents(ctx, path, ledger.Filter{
		Project: ledger.Where(ctx, main).Project, Kinds: day.NowKinds,
	})
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	l := &standup.Ledger{
		Events:     events,
		Now:        now,
		Checkouts:  []string{main, t.Layout.CheckoutRoot},
		WorktreeOf: func(branch string) string { return worktree.SiblingPath(main, branch) },
		Until:      time.Now(),
	}

	if wts, err := gitx.Worktrees(ctx, main); err == nil {
		for _, w := range wts {
			l.Checkouts = append(l.Checkouts, w.Path)
		}
	}

	if root := t.Layout.StorageRoot; root != "" {
		if l.Drives, err = drivestore.List(root.Path()); err != nil {
			return nil, err
		}
	}

	return l, nil
}

// collectAll collects every target, a few at a time, keeping the scope's
// order. A checkout that fails fails the run, named: dropping it would
// leave its work out of a report meant to be whole.
func collectAll(ctx context.Context, targets []*target.Target, since time.Time) ([]standup.Input, error) {
	if len(targets) == 1 {
		in, err := collectTarget(ctx, targets[0], since)

		return []standup.Input{in}, err
	}

	ins := make([]standup.Input, len(targets))
	errs := make([]error, len(targets))
	sem := make(chan struct{}, scope.ScopeParallel)

	var wg sync.WaitGroup

	for i, t := range targets {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			ins[i], errs[i] = collectTarget(ctx, t, since)
		})
	}

	wg.Wait()

	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("%s: %w", targets[i].Layout.CheckoutRoot, err)
		}
	}

	return ins, nil
}

// detailAll runs the detail pass over every checkout, a few at a time.
func detailAll(ctx context.Context, ins []standup.Input, from time.Time) {
	sem := make(chan struct{}, scope.ScopeParallel)

	var wg sync.WaitGroup

	for i := range ins {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			standup.Detail(ctx, &ins[i], from)
		})
	}

	wg.Wait()
}
