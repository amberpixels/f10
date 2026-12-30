package reviews

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Diff is the subject's change, or the files it touches. A branch checked out
// here is read with its uncommitted work, which no pushed request holds, and
// any other request's diff is the host's.
func (s prSubject) Diff(ctx context.Context, t *target.Target, warn io.Writer, nameOnly bool) (string, error) {
	if s.Number > 0 && !s.Here {
		h, err := hostops.HostOf(t)
		if err != nil {
			return "", err
		}

		out, err := h.PullDiff(ctx, s.Number)
		if err == nil && nameOnly {
			out = PatchFiles(out)
		}

		return out, err
	}

	base, err := s.Base(ctx, warn)
	if err != nil {
		return "", err
	}

	dir := cmp.Or(s.Path, s.Main)

	args := []string{"diff"}
	if nameOnly {
		args = append(args, "--name-only")
	}

	head := s.HeadRef()
	if s.Here {
		if head, err = CapturedHead(ctx, dir); err != nil {
			return "", err
		}
	}

	var out string

	into, tree, err := MergedTree(ctx, dir, head, base)
	if err == nil {
		out, err = gitx.Exec(ctx, dir, append(args, into, tree)...)
	}

	if err == nil && out != "" {
		return out, nil
	}

	// a conflicting branch has no merged tree, and one main already holds
	// merges to nothing. Explain and judge still read its change after the
	// merge, so both diff from the fork point
	why := "main already holds it"
	if err != nil {
		why = fmt.Sprintf("it does not merge: %v", err)
	}

	ui.Warnf(warn, "%s merged into %s shows nothing new (%s), so the diff is from where it forked", s.Branch, base, why)

	from, err := stack.ForkPoint(ctx, dir, head, base)
	if err != nil {
		return "", err
	}

	return gitx.Exec(ctx, dir, append(args, from, head)...)
}

// PatchFiles is the paths a unified diff touches, for a host diff with no
// --name-only of its own.
func PatchFiles(patch string) string {
	var files []string

	for line := range strings.SplitSeq(patch, "\n") {
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			if _, b, ok := strings.Cut(rest, " b/"); ok {
				files = append(files, b)
			}
		}
	}

	return strings.Join(files, "\n")
}
