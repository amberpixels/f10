package lookaround

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// collectHost reads the open and recently merged requests with what the
// board needs beyond the list. It asks a query per batch of requests, and
// makes a call per request only for a GitLab check reviewer's jobs. The list
// failing fails the source. A failed read on a request, or on the branch
// listing, is a note. def is the default branch where the checkout said.
// The host is asked for it otherwise, and the name comes back with the requests.
func collectHost(ctx context.Context, in Inputs, def string) ([]PR, string, []string, error) {
	var (
		pulls     []forge.PR
		branches  map[string]bool
		err, bErr error
		lists, wg sync.WaitGroup
		extra     = hostExtra{commits: map[int][]forge.PRCommit{}, text: map[int]PR{}}
		into      []forge.PR
		capped    bool
		intoErr   error
	)

	// the requests merged into other branches, of any age: a bundle gathers
	// for weeks, and the lists below reach back only to the window
	lists.Go(func() {
		if def == "" {
			// no checkout said, so the host does, and a failed read absorbs nothing
			def, _ = in.Host.DefaultBranchName(ctx)
		}

		if def != "" {
			into, capped, intoErr = in.Host.MergedInto(ctx, def, nil)
		}
	})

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
		return nil, "", nil, err
	}

	var notes []string

	switch {
	case intoErr != nil:
		notes = append(notes, fmt.Sprintf("requests merged into other branches not read: %v", intoErr))
	case capped:
		notes = append(notes, fmt.Sprintf(
			"requests merged into other branches: the newest %d read, older ones may be missing",
			forge.MergedIntoLimit,
		))
	}

	for _, p := range into {
		if !slices.ContainsFunc(pulls, func(have forge.PR) bool { return have.Number == p.Number }) {
			pulls = append(pulls, p)
		}
	}

	if !slices.ContainsFunc(pulls, func(p forge.PR) bool { return p.Status == forge.Merged && p.Head != "" }) {
		branches = nil
	} else if bErr != nil {
		branches = nil

		notes = append(notes, fmt.Sprintf("branches not listed: %v", bErr))
	}

	out := make([]PR, len(pulls))

	var unread []int

	for i, p := range pulls {
		out[i] = NewPR(p)
		pr := &out[i]

		if extra.commitErrs[p.Number] != nil {
			unread = append(unread, p.Number)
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

	notes = append(notes, failedNotes(in, unread, extra.commitErrs, "commits not read")...)

	return out, def, append(notes, failedNotes(in, extra.open, extra.reviewErrs, "remote review not read")...), nil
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

// read starts the reads for one list's requests on wg. They are the commits
// of the requests nothing names a task for, the remote reviews of the open
// ones, and each open one's description against this clone.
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

// failedNotes is a note per request of asked that errs holds. A failed batch
// names many requests with one error, so those share one note.
func failedNotes(in Inputs, asked []int, errs map[int]error, what string) []string {
	var (
		notes  []string
		failed []string
	)

	same := true

	for _, n := range asked {
		if err := errs[n]; err != nil {
			same = same && (len(notes) == 0 || strings.HasSuffix(notes[0], ": "+err.Error()))
			failed = append(failed, in.Host.Ref(n))
			notes = append(notes, fmt.Sprintf("%s: %s: %v", in.Host.Ref(n), what, err))
		}
	}

	if len(notes) > 1 && same {
		return []string{fmt.Sprintf("%s: %s: %v", strings.Join(failed, ", "), what, errs[asked[0]])}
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

// collectBases reads the requests of each branch the window merged a request
// into, and of the branches those went into. A base can land outside the
// window, and only its own requests say so. A branch whose landing the window
// holds is not asked for. It returns the default branch, the requests and the
// branches it could not read, or nothing where no request merged.
func collectBases(
	ctx context.Context, in Inputs, touched []forge.Touched,
) (string, []forge.PR, map[string]bool) {
	var merged []forge.PR

	for _, t := range touched {
		if t.Status == forge.Merged {
			merged = append(merged, t.PR)
		}
	}

	if len(merged) == 0 {
		return "", nil, nil
	}

	def := localDefault(ctx, in)
	if def == "" {
		// a failed read says nothing of where a request stands
		def, _ = in.Host.DefaultBranchName(ctx)
	}

	if def == "" {
		return "", nil, nil
	}

	var bases []forge.PR

	known, unread := bundle.Requests{Default: def, All: merged}, map[string]bool{}
	asked := map[string]bool{def: true}

	for round := merged; len(round) > 0; {
		var branches []string

		for _, p := range round {
			// with no owner to name, landing on the default branch is the one sure answer
			if p.Base != "" && !asked[p.Base] && known.Standing(p).LandedOn != def {
				asked[p.Base] = true
				branches = append(branches, p.Base)
			}
		}

		found := make([][]forge.PR, len(branches))
		errs := make([]error, len(branches))

		var wg sync.WaitGroup

		for i, branch := range branches {
			wg.Go(func() { found[i], errs[i] = in.Host.PullsByHead(ctx, branch) })
		}

		wg.Wait()

		round = nil

		for i, branch := range branches {
			if errs[i] != nil {
				unread[branch] = true

				continue
			}

			bases = append(bases, found[i]...)
			known.All = append(known.All, found[i]...)

			for _, p := range found[i] {
				if p.Status == forge.Merged {
					round = append(round, p)
				}
			}
		}
	}

	return def, bases, unread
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
