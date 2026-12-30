package reviews

import (
	"cmp"
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/target"
)

// RepoPath is p from the repository's root, as git names it. p is read from
// dir, else from the root, since an agent's shell may stand in a subfolder.
// One that is in neither is refused: no commit would ever touch it, and its
// explain would read as current for good.
func RepoPath(ctx context.Context, dir, p string) (string, bool) {
	top, err := gitx.Toplevel(ctx, dir)
	if err != nil {
		return "", false
	}

	from := []string{filepath.Join(dir, p), filepath.Join(top, p)}
	if filepath.IsAbs(p) {
		from = []string{p}
	}

	for _, full := range from {
		if !fsx.Exists(full) || !gitx.Inside(full, top) {
			continue
		}

		rel, err := filepath.Rel(gitx.Resolved(top), gitx.Resolved(full))

		return filepath.ToSlash(rel), err == nil
	}

	return "", false
}

// Locate fills in the branch and the commit the explain was written at: the
// named change's, else this checkout's.
func Locate(ctx context.Context, t *target.Target, change string, m *explain.Meta) error {
	if strings.TrimSpace(change) == "" {
		return LocateHere(ctx, t.Dir, m)
	}

	s, err := ResolvePRSubject(ctx, t, change)
	if err != nil {
		return err
	}

	return s.Locate(ctx, t, m)
}

// Locate fills in the task, the branch and the commit of the subject itself.
func (s prSubject) Locate(ctx context.Context, t *target.Target, m *explain.Meta) error {
	if s.Task != nil && m.Task == "" {
		m.Task = s.Task.ID
	}

	if s.Here {
		return LocateHere(ctx, t.Dir, m)
	}

	m.Branch = s.Branch

	sha, err := gitx.Ref(ctx, s.Main, s.HeadRef())
	if err != nil {
		return err
	}

	// the request's own head where the clone has no ref, or one left behind
	m.Commit = cmp.Or(s.HeadSHA, sha)

	if records.NewMover(ctx, s.Main).HasBranch(s.Branch) || s.Number == 0 {
		return nil
	}

	// a merged or closed request's branch was deleted, and an open one's, such
	// as a fork's, was never here
	h, err := hostops.HostOf(t)
	if err != nil {
		return err
	}

	p, err := h.PR(ctx, strconv.Itoa(s.Number))
	if err != nil {
		return err
	}

	if p.Status == forge.Open {
		m.BranchRef = explain.RefNone
	}

	return nil
}

// LocateHere fills in where the checkout at dir stands.
func LocateHere(ctx context.Context, dir string, m *explain.Meta) error {
	sha, err := gitx.Ref(ctx, dir, "HEAD")
	if err != nil {
		return err
	}

	m.Branch, m.Commit = gitx.CurrentBranch(ctx, dir), sha

	changed, err := gitx.Status(ctx, dir)
	m.Uncommitted = len(changed) > 0

	return err
}
