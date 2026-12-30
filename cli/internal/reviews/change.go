package reviews

import (
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A Change is a task's or a request's change as one reader is given it: the
// diff, the checkout to read beside it and where both stand agree.
type Change struct {
	// Dir is the checkout holding the change, else the main one.
	Dir string
	// Local says Dir holds the change, its uncommitted work included.
	Local bool
	Diff  string
	// New is the files git does not track yet, which a diff leaves out. Only a
	// local change has any.
	New []string
	// Number, Title and Body are the request's, zero with none.
	Number      int
	Title, Body string
	// Head is the request's head on the host, else the commit read.
	Head string
	// At is the task, the branch and the commit, for an explain's header.
	At explain.Meta
}

// ReadChange reads the change token names. A branch checked out in a worktree
// is read there, whatever checkout t is, so its files and its diff agree. A
// request is read there only when that worktree holds the request's head.
func ReadChange(ctx context.Context, t *target.Target, token string, warn io.Writer) (Change, error) {
	s, err := ResolvePRSubject(ctx, t, token)
	if err != nil {
		return Change{}, err
	}

	if s.Path != "" {
		s.Here = true

		if PullNumberOf(token) > 0 && s.HeadSHA != "" {
			if s.Here, err = gitx.IsAncestor(ctx, s.Path, s.HeadSHA, "HEAD"); err != nil {
				return Change{}, err
			}
		}
	}

	c := Change{Dir: s.Main, Local: s.Here, Number: s.Number, Head: s.HeadSHA}

	if s.Here {
		if t, err = target.At(ctx, s.Path, true, "explain"); err != nil {
			return Change{}, err
		}

		c.Dir = s.Path

		names, err := gitx.Exec(ctx, s.Path, "ls-files", "--others", "--exclude-standard", "-z")
		if err != nil {
			return Change{}, err
		}

		c.New = strings.FieldsFunc(names, func(r rune) bool { return r == 0 })
	}

	if c.Diff, err = s.Diff(ctx, t, warn, false); err != nil {
		return Change{}, err
	}

	if err := s.Locate(ctx, t, &c.At); err != nil {
		return Change{}, err
	}

	if c.Head == "" {
		c.Head = c.At.Commit
	}

	if s.Number == 0 {
		return c, nil
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return Change{}, err
	}

	p, err := h.PR(ctx, strconv.Itoa(s.Number))
	c.Title, c.Body = p.Title, p.Body

	return c, err
}
