package regression

import (
	"context"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/textx"
)

const (
	// BriefNote marks a pattern read later from the debug brief, so a count
	// can tell it from one the debug pass gave while it had the bug in hand.
	BriefNote = "pattern read from the debug brief"

	unplacedNote = "the lines could not be placed again"
)

// Backfilled reports a row Backfill wrote.
func Backfilled(p *ledger.RegressionFoundPayload) bool {
	return strings.Contains(p.GetNote(), BriefNote)
}

// Backfill is old with in's fault pattern added and, for an unreviewed
// fault, the reason. Rows never stored their base, so the lines are read at
// the default branch as it stood at cut, when the bug's worktree was made.
// The class stays old's, because only the first run saw the true base.
func Backfill(
	ctx context.Context, in Input, old *ledger.RegressionFoundPayload, cut time.Time,
) *ledger.RegressionFoundPayload {
	p, _ := proto.Clone(old).(*ledger.RegressionFoundPayload)

	p.FaultType, p.FaultQualifier, p.FaultTrigger = in.FaultType, in.FaultQualifier, in.FaultTrigger
	p.ReviewerQuestion = textx.FirstLineTrimmed(in.Question)

	var why string

	if old.GetClass() == Unreviewed && old.GetOriginTask() != "" && old.GetUnreviewedReason() == "" {
		p.UnreviewedReason, why = again(ctx, in, old, cut)
	}

	p.Note = joinNotes(old.GetNote(), why, BriefNote)

	return p
}

// again runs the classifier a second time on old's commit and lines. A
// guessed base that fails any check gives no reason from the evidence,
// since a wrong reason is worse than none.
func again(ctx context.Context, in Input, old *ledger.RegressionFoundPayload, cut time.Time) (string, string) {
	stated := func() (string, string) {
		if in.UnreviewedReason == "" {
			return "", unplacedNote
		}

		return in.UnreviewedReason, joinNotes(unplacedNote, StatedNote)
	}

	in.Commit, in.Lines, in.Class = old.GetCommit(), nil, ""

	for _, s := range old.GetLines() {
		r, err := ParseRange(s)
		if err != nil {
			return stated()
		}

		in.Lines = append(in.Lines, r)
	}

	in.Base = gitx.Out(
		ctx,
		in.Dir,
		"rev-list",
		"-1",
		"--before="+cut.Format(time.RFC3339),
		DefaultRef(ctx, in.Dir),
		"--",
	)
	if in.Base == "" || len(in.Lines) == 0 {
		return stated()
	}

	a := attribution{in: in}

	// shifted ranges still read and unreviewed is the classifier's
	// fall-through, so the lines' history is the check that tests the base itself
	if _, note := a.faulty(ctx); note != "" || (old.GetFoundBy() == "blame" && !a.touched(ctx)) {
		return stated()
	}

	c := a.classify(ctx, old.GetOriginTask())
	if c.class != Unreviewed {
		return stated()
	}

	return c.reason, c.note
}

// touched reports that the commit is in the history of a faulty range at
// the base. Plain blame would name only the last commit on each line, and
// fail a true base whose lines a later commit edited or moved.
func (a attribution) touched(ctx context.Context) bool {
	for _, r := range a.in.Lines {
		out := gitx.Out(ctx, a.in.Dir, "log", "-s", "--format=%H",
			"-L"+r.lineRange()+":"+r.Path, a.in.Base, "--")

		for sha := range strings.FieldsSeq(out) {
			if strings.HasPrefix(sha, a.in.Commit) || strings.HasPrefix(a.in.Commit, sha) {
				return true
			}
		}
	}

	return false
}
