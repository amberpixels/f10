// Package prtext says how an open request's title and body stand against its
// head, from the record its state block keeps: the head they were written
// for, and their checksum. The watcher, status, the board, pr view and finish
// all read one request by it, so they agree.
package prtext

import (
	"context"
	"fmt"
	"strings"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// A Fetcher brings origin up to date, at most once where its owner says so:
// a watcher pass's or a finish's stack.FetchOnce.
type Fetcher interface {
	Fetch(ctx context.Context, dir string) error
}

// Described is how an open request's title and body stand against its head.
type Described struct {
	Head string // the commit the text was written for, "" when the block names none
	// Newer are the branch's own commits past Head, oldest first: a merge of
	// the base, or a rebase onto it, adds none
	Newer []gitx.Cherry
	// Moved is a head past Head that this clone cannot count without a fetch
	Moved  bool
	Edited bool // a person changed the title or body since it was written
}

// Behind reports a description the request's head moved past.
func (d Described) Behind() bool { return len(d.Newer) > 0 || d.Moved }

// Line is how a reader says it, "" for a description that covers the head.
func (d Described) Line() string {
	var text string

	switch {
	case len(d.Newer) == 1:
		text = "1 commit behind"
	case len(d.Newer) > 1:
		text = fmt.Sprintf("%d commits behind", len(d.Newer))
	case d.Moved:
		text = "head moved"
	default:
		return ""
	}

	if d.Edited {
		text += ", edited by hand"
	}

	return text
}

// Of reads p's block and counts what its head holds past the described one.
// A nil fetch never reaches the network, so a commit or a base the clone
// lacks reads as Moved; a pass or a finish gives its own. A request with no
// block, or a block naming no head, is the zero value.
func Of(ctx context.Context, dir string, p forge.PR, fetch Fetcher) (Described, error) {
	s, ok := trace.ParseState(p.Body)
	if !ok {
		return Described{}, nil
	}

	d := Described{Head: s.Head, Edited: s.Edited(p.Title, p.Body)}
	if s.Head == "" || p.HeadSHA == "" || p.HeadSHA == s.Head || p.Status != forge.Open {
		return d, nil
	}

	newer, known, err := NewerThan(ctx, dir, p.Base, p.HeadSHA, s.Head, fetch)
	if err != nil {
		return d, err
	}

	d.Newer, d.Moved = newer, !known

	return d, nil
}

// NewerThan lists the commits head holds whose patch is neither in origin's
// base nor in described's history, by patch id, so a merge of the base and a
// rebase onto it list none. A fetch brings origin over first, since a merge
// made on the host brings base commits the local base ref lacks, and each
// would count. With a nil fetch, false means this clone cannot tell.
func NewerThan(ctx context.Context, dir, base, head, described string, fetch Fetcher) ([]gitx.Cherry, bool, error) {
	if head == described || head == "" || described == "" {
		return nil, true, nil
	}

	upstream := "refs/remotes/origin/" + base
	mayFetch := fetch != nil

	if mayFetch {
		if err := fetch.Fetch(ctx, dir); err != nil {
			return nil, false, fmt.Errorf("fetching origin: %w", err)
		}
	}

	for _, sha := range []string{head, described} {
		if gitx.HasCommit(ctx, dir, sha) {
			continue
		}

		if !mayFetch {
			return nil, false, nil
		}

		if err := gitx.FetchCommit(ctx, dir, sha); err != nil {
			return nil, false, fmt.Errorf("fetching %s: %w", gitx.ShortSHA(sha), err)
		}
	}

	if up, err := gitx.Ref(ctx, dir, upstream); err != nil || up == "" {
		return nil, false, err
	}

	onTop, err := gitx.IsAncestor(ctx, dir, described, head)
	if err != nil {
		return nil, false, err
	}

	if !onTop {
		// rewritten: the old commits sit on described's side, so they are
		// the patches to match against, and the base bounds the range
		newer, err := gitx.Unlanded(ctx, dir, described, head, upstream)

		// a rebase onto a base newer than the local ref lists that base's
		// commits too, which only a fetch tells apart
		return newer, mayFetch || len(newer) == 0, err
	}

	if !mayFetch {
		stale, err := mergedPastBase(ctx, dir, upstream, head, described)
		if err != nil || stale {
			return nil, false, err
		}
	}

	newer, err := gitx.Unlanded(ctx, dir, upstream, head, described)

	return newer, true, err
}

// mergedPastBase reports a merge past described whose other side the local
// base ref does not hold: a base merge made elsewhere, read before a fetch.
func mergedPastBase(ctx context.Context, dir, upstream, head, described string) (bool, error) {
	out, err := gitx.Exec(ctx, dir, "rev-list", "--merges", "--parents", described+".."+head)
	if err != nil {
		return false, err
	}

	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}

		for _, parent := range fields[2:] {
			held, err := gitx.IsAncestor(ctx, dir, parent, upstream)
			if err != nil {
				return false, err
			}

			if !held {
				return true, nil
			}
		}
	}

	return false, nil
}
