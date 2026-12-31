package api

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/fixcommit"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/seriesend"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

// GetFindingFix takes a round and a finding, never a sha, so a token that
// may read the card reads no other commit.
func (s *artifactService) GetFindingFix(
	ctx context.Context,
	req *connect.Request[f10v1.GetFindingFixRequest],
) (*connect.Response[f10v1.GetFindingFixResponse], error) {
	m := req.Msg

	task := m.GetTask()
	if !artifactTask.MatchString(task) {
		return nil, invalid(fmt.Sprintf("task %q is not a task id", task))
	}

	t, err := projectTarget(ctx, s.sup, m.GetProject(), "artifacts")
	if err != nil {
		return nil, err
	}

	fix, err := fixOf(t.Layout.StorageRoot, task, m.GetRound(), m.GetFinding())
	if err != nil {
		return nil, err
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)

	found, err := fixcommit.Find(ctx, main, stack.DefaultBranch(ctx, main), fix)
	if err != nil {
		return nil, fmt.Errorf("finding the commit that fixed %s: %w", m.GetFinding(), err)
	}

	return connect.NewResponse(fixReply(ledger.Where(ctx, main).Project, fix.Commit, found)), nil
}

// fixOf reads what a round's file and its series say about one fix.
func fixOf(root storage.Root, task, round, id string) (fixcommit.Fix, error) {
	file, err := pick(taskfiles.All().List(root, task), taskfiles.Findings, round)
	if err != nil {
		return fixcommit.Fix{}, err
	}

	parsed := file.Facts().Findings
	if parsed == nil {
		return fixcommit.Fix{}, connect.NewError(connect.CodeNotFound, fmt.Errorf("round %s could not be read", round))
	}

	i := slices.IndexFunc(parsed.Findings, func(fd findings.Finding) bool { return fd.ID == id })
	if i < 0 || parsed.Findings[i].Word() != "fix" {
		return fixcommit.Fix{}, connect.NewError(connect.CodeNotFound,
			fmt.Errorf("round %s fixed no finding %q", round, id))
	}

	fix := fixcommit.Fix{
		Commit: parsed.Findings[i].Commit, Paths: parsed.Findings[i].Paths(), Snapshot: parsed.Snapshot,
	}

	if file.Series != "" {
		if end := seriesend.Read(filepath.Dir(file.Path)); end.Outcome != seriesend.Closed {
			fix.End = end.Head
		}
	}

	return fix, nil
}

func fixReply(project, recorded string, found fixcommit.Found) *f10v1.GetFindingFixResponse {
	out := &f10v1.GetFindingFixResponse{
		Place: map[fixcommit.Place]f10v1.FixPlace{
			fixcommit.Recorded:  f10v1.FixPlace_FIX_PLACE_RECORDED,
			fixcommit.Rewritten: f10v1.FixPlace_FIX_PLACE_REWRITTEN,
			fixcommit.Landed:    f10v1.FixPlace_FIX_PLACE_LANDED,
			fixcommit.NotFound:  f10v1.FixPlace_FIX_PLACE_NOT_FOUND,
		}[found.Place],
		Commit: found.Commit, Pushed: found.Pushed, Recorded: recorded,
	}

	if found.Pushed {
		out.Url = commitURL(project, found.Commit)
	}

	if d := found.Diff; d.Of != "" {
		out.Diff = &f10v1.FixDiff{
			Commit: d.Of, Text: d.Text, Whole: d.Whole, Truncated: d.Cut, SinceReview: d.Snapshot, Others: d.Others,
		}
	}

	return out
}
