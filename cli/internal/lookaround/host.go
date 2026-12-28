package lookaround

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// collectHost reads the open and recently merged requests with what the
// board needs beyond the list, in a query per batch of requests and never a
// call per request. The list failing fails the source; a failed read on a
// request, or the branch listing, is a note.
func collectHost(ctx context.Context, in Inputs) ([]PR, []string, error) {
	var (
		pulls     []forge.PR
		branches  map[string]bool
		err, bErr error
		lists, wg sync.WaitGroup
		extra     = hostExtra{commits: map[int][]forge.PRCommit{}, text: map[int]PR{}}
	)

	// the branches are asked for beside the lists, and dropped when nothing
	// merged. What is read per request starts as soon as a list names its
	// requests, while the list's checks and mergeability are still out
	lists.Go(func() {
		pulls, err = in.Host.PullsSinceEarly(ctx, in.Since, func(part []forge.PR) { extra.read(ctx, in, part, &wg) })
	})
	lists.Go(func() { branches, bErr = in.Host.Branches(ctx) })
	lists.Wait()
	wg.Wait()

	if err != nil {
		return nil, nil, err
	}

	var notes []string

	if !slices.ContainsFunc(pulls, func(p forge.PR) bool { return p.Status == forge.Merged && p.Head != "" }) {
		branches = nil
	} else if bErr != nil {
		branches = nil

		notes = append(notes, fmt.Sprintf("branches not listed: %v", bErr))
	}

	out := make([]PR, len(pulls))

	for i, p := range pulls {
		out[i] = NewPR(p)
		pr := &out[i]

		if err := extra.commitErrs[p.Number]; err != nil {
			notes = append(notes, fmt.Sprintf("%s: commits not read: %v", in.Host.Ref(p.Number), err))
		}

		pr.Commits = extra.commits[p.Number]

		for _, c := range pr.Commits {
			if t := trace.Parse(c.Message); !t.Zero() || len(t.Steps) > 0 {
				pr.Trailers = append(pr.Trailers, t)
			}
		}

		switch {
		case p.Status == forge.Merged && p.Head != "" && branches != nil:
			exists := branches[p.Head]
			pr.HeadExists = &exists
		case p.Status == forge.Open:
			pr.RemoteOpen = extra.remote[p.Number]
			pr.Text, pr.Behind = extra.text[p.Number].Text, extra.text[p.Number].Behind
		}
	}

	return out, append(notes, reviewNotes(in, extra.open, extra.reviewErrs)...), nil
}

// hostExtra is what the host source reads per request, gathered while the
// lists are still being read.
type hostExtra struct {
	mu sync.Mutex

	commits    map[int][]forge.PRCommit
	commitErrs map[int]error
	open       []int // the open requests the remote reviews were asked for
	remote     map[int]bool
	reviewErrs map[int]error
	text       map[int]PR // an open request with its description's standing read
}

// read starts the reads for one list's requests on wg: the commits of the
// ones nothing names a task for, the remote reviews of the open ones, and
// each open one's description against this clone.
func (e *hostExtra) read(ctx context.Context, in Inputs, part []forge.PR, wg *sync.WaitGroup) {
	var unnamed, open []int

	sem := make(chan struct{}, pullParallel)

	for _, p := range part {
		pr := NewPR(p)

		// the commits add only the trailers' task to the join, so they are
		// read only for a request nothing else names a task for
		if pr.Block == nil && ref.Members(in.Prefix, p.Head) == nil &&
			ref.Match(in.Prefix, p.Head) == "" && ref.Match(in.Prefix, p.Title) == "" {
			unnamed = append(unnamed, p.Number)
		}

		if p.Status != forge.Open {
			continue
		}

		open = append(open, p.Number)

		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			pr.readLocalText(ctx, in)

			e.mu.Lock()
			defer e.mu.Unlock()

			e.text[p.Number] = pr
		})
	}

	if len(unnamed) > 0 {
		wg.Go(func() {
			commits, errs := in.Host.PullsCommits(ctx, unnamed)

			e.mu.Lock()
			defer e.mu.Unlock()

			maps.Copy(e.commits, commits)

			if e.commitErrs == nil {
				e.commitErrs = errs
			} else {
				maps.Copy(e.commitErrs, errs)
			}
		})
	}

	if len(open) > 0 && in.RemoteOpen != nil {
		wg.Go(func() {
			remote, errs := in.RemoteOpen(ctx, open)

			e.mu.Lock()
			defer e.mu.Unlock()

			e.open, e.remote, e.reviewErrs = open, remote, errs
		})
	}
}

// reviewNotes is a note per request whose remote review was not read, or
// one for all of them when one failure took the whole batch.
func reviewNotes(in Inputs, open []int, errs map[int]error) []string {
	var notes []string

	same := len(errs) > 1 && len(errs) == len(open)

	for _, n := range open {
		if err := errs[n]; err != nil {
			same = same && err.Error() == errs[open[0]].Error()
			notes = append(notes, fmt.Sprintf("%s: remote review not read: %v", in.Host.Ref(n), err))
		}
	}

	if same {
		return []string{fmt.Sprintf("remote reviews not read: %v", errs[open[0]])}
	}

	return notes
}

// pullParallel bounds the reads of this clone in flight for one project.
const pullParallel = 8

// readLocalText needs the checkout, so a board read with no local source
// leaves the description's standing unsaid.
func (p *PR) readLocalText(ctx context.Context, in Inputs) {
	if in.Local != nil {
		p.ReadText(ctx, in.Local.Main)
	}
}

// collectActivity reads the window in one query, then the other requests
// of every task opened, merged or closed in it in one more, since how a
// task's requests relate is told by those. Nothing is read per request.
func collectActivity(ctx context.Context, in Inputs) (*forge.Activity, map[string][]forge.PR, []string, error) {
	a, err := in.Host.Activity(ctx, in.Since)
	if err != nil {
		return nil, nil, nil, err
	}

	var ids []string

	for _, t := range a.Requests {
		if t.CreatedAt.Before(in.Since) && t.MergedAt.Before(in.Since) && t.ClosedAt.Before(in.Since) {
			continue
		}

		for _, id := range membersOf(in.Prefix, feedPR(t)) {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}

	earlier, err := in.Host.EarlierRequests(ctx, ids)
	if err != nil {
		return &a, nil, []string{fmt.Sprintf("earlier requests not read: %v", err)}, nil
	}

	return &a, earlier, nil, nil
}

// feedPR is a touched request in the shape membersOf reads: its state
// block and the trailers on the commits its timeline lists.
func feedPR(t forge.Touched) PR {
	pr := NewPR(t.PR)

	for _, e := range t.Events {
		if e.Kind != forge.EventCommit && e.Kind != forge.EventMergeFromBase {
			continue
		}

		if p := trace.Parse(e.Message); !p.Zero() || len(p.Steps) > 0 {
			pr.Trailers = append(pr.Trailers, p)
		}
	}

	return pr
}
