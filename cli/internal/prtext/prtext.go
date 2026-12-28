// Package prtext says how an open request's title and body stand against its
// head, from the record its state block keeps: the head they were written
// for, and their checksum. The watcher, status, the board, pr view and finish
// all read one request by it, so they agree.
package prtext

import (
	"context"
	"fmt"
	"slices"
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

	newer, err := gitx.Unlanded(ctx, dir, upstream, head, described)
	if err != nil || len(newer) == 0 {
		return nil, true, err
	}

	own, err := ownLine(ctx, dir, described, head)
	if err != nil {
		return nil, false, err
	}

	// a merge of a base that later landed by squash leaves that base's
	// commits past described, with no patch on the new base to match them
	newer = slices.DeleteFunc(newer, func(c gitx.Cherry) bool { return !own[c.SHA] })

	return newer, true, nil
}

// ownLine is the commits the branch itself made past described: those on
// head's first-parent line. A commit that came in through a merge's other
// parent is never the branch's own, whatever the base ref holds.
func ownLine(ctx context.Context, dir, described, head string) (map[string]bool, error) {
	out, err := gitx.Exec(ctx, dir, "rev-list", "--first-parent", "--no-merges", described+".."+head)
	if err != nil {
		return nil, err
	}

	own := map[string]bool{}
	for sha := range strings.FieldsSeq(out) {
		own[sha] = true
	}

	return own, nil
}
