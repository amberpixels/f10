package finish

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/standup"
	"github.com/amberpixels/f10/cli/internal/state"
)

// branchSize is what a task changed, lockfiles, generated code (by name or
// linguist-generated at the branch head) and snapshots left out.
type branchSize struct {
	Lines, Md, Files int
	Base             string
}

// measureBranch reads the size before the branch lands, since landing moves
// the merge base to the tip and the diff reads zero; a PR the host already
// merged with a merge commit measures from that commit's first parent. head
// is the tip to measure, the local branch's ref unless only origin's is left.
func measureBranch(ctx context.Context, dir, branch, head, def, own string, unpushed bool) (branchSize, bool) {
	bases := []string{"origin/" + def}
	if unpushed {
		bases = []string{def}
	}

	if own != "" {
		bases = []string{own}
	} else if after := branchmeta.Out(ctx, dir, branch, branchmeta.AfterBranch); after != "" {
		bases = append([]string{after}, bases...)
	}

	for _, base := range bases {
		out, err := gitx.Exec(ctx, dir, "diff", "--numstat", "--no-renames", base+"..."+head)
		if err != nil {
			continue
		}

		s := numstatSize(out, base, generatedAt(ctx, dir, head, out))
		if s.Files == 0 && !unpushed {
			if merge, _, _ := strings.Cut(gitx.Out(ctx, dir, "rev-list", "--ancestry-path", "--merges",
				"--reverse", head+".."+base), "\n"); merge != "" {
				if out, err := gitx.Exec(
					ctx,
					dir,
					"diff",
					"--numstat",
					"--no-renames",
					merge+"^1..."+head,
				); err == nil {
					s = numstatSize(out, merge+"^1", generatedAt(ctx, dir, head, out))
				}
			}
		}

		return s, true
	}

	return branchSize{}, false
}

// generatedAt is the paths of a numstat that head's attributes mark
// linguist-generated, read at head because the checkout finishing the branch
// may not hold the branch's .gitattributes yet.
func generatedAt(ctx context.Context, dir, head, numstat string) map[string]bool {
	args := []string{"check-attr", "--source=" + head, "linguist-generated", "--"}
	n := len(args)

	for line := range strings.SplitSeq(numstat, "\n") {
		if fields := strings.SplitN(line, "\t", 3); len(fields) == 3 {
			args = append(args, fields[2])
		}
	}

	gen := map[string]bool{}
	if len(args) == n {
		return gen
	}

	for line := range strings.SplitSeq(gitx.Out(ctx, dir, args...), "\n") {
		p, value, ok := strings.Cut(line, ": linguist-generated: ")
		if ok && (value == "set" || value == "true") {
			gen[p] = true
		}
	}

	return gen
}

// numstatSize sums `git diff --numstat`; a binary file's `-` counts zero.
func numstatSize(out, base string, generated map[string]bool) branchSize {
	s := branchSize{Base: base}

	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 || standup.UpkeepPath(fields[2]) || generated[fields[2]] {
			continue
		}

		added, _ := strconv.Atoi(fields[0])
		deleted, _ := strconv.Atoi(fields[1])

		s.Files++
		s.Lines += added + deleted

		if strings.HasSuffix(fields[2], ".md") {
			s.Md += added + deleted
		}
	}

	return s
}

// recordSize puts the size in the ledger for `f10 stats`; a test swaps it.
var recordSize = func(ctx context.Context, dir, branch, task string, s branchSize) {
	e, err := sizedEvent(task, branch, s, time.Now())
	if err != nil {
		return
	}

	ledger.Record(ctx, placed(ctx, dir, e))
}

// sizedEvent is a branch's task_sized row; its place is filled where it is recorded.
func sizedEvent(task, branch string, s branchSize, at time.Time) (ledger.Event, error) {
	e, err := ledger.NewEvent(
		ledger.TaskSized,
		&ledger.TaskSizedPayload{
			Lines: int32(s.Lines), MdLines: int32(s.Md), Files: int32(s.Files), //nolint:gosec // a diff's counts
			Base: s.Base,
		},
	)

	e.At, e.Session, e.Task, e.Source, e.Branch = at, state.Session(), task, ledger.Observed, branch

	return e, err
}

// sizeRecorder measures the branch while it still differs from its base and
// returns what records it, run only once the merge has landed.
func sizeRecorder(ctx context.Context, in FinishInput, branch, def, own string, unpushed bool) func() {
	size, sized := measureBranch(ctx, in.Main, branch, "refs/heads/"+branch, def, own, unpushed)
	if !sized || size.Files == 0 {
		return func() {}
	}

	return func() { recordSize(ctx, in.Main, branch, in.Task.ID, size) }
}
