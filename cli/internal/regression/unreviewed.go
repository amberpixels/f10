package regression

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/lore"
)

// Why an unreviewed fault was unreviewed. The words are stored on the
// ledger, so one is only ever added, never renamed.
const (
	NoReviewStep       = "no-review-step"
	ChangedAfterReview = "changed-after-review"
	ReviewNotRun       = "review-not-run"
	NoFlow             = "no-flow"

	// StatedNote marks a reason the agent gave, so a count can tell a
	// reading from evidence.
	StatedNote = "reason stated by the debug step"
)

// UnreviewedReasons is every reason, each with the remedy it points at.
var UnreviewedReasons = []Value{
	{NoReviewStep, "the task's flow had no review entry: change the flow"},
	{ChangedAfterReview, "the lines changed after the reviewed commit: review again"},
	{ReviewNotRun, "the flow had a review entry and no round was opened"},
	{NoFlow, "no flow ran the task: nothing to tune"},
}

// FlowFacts is what the ledger holds about how the origin task was run.
type FlowFacts struct {
	Ran     bool     // a flow ran the task
	Entries []string // the flow's entries, empty when only its leaves were recorded
	Review  bool     // an entry or a leaf was a review
	Mixed   bool     // it ran flows with a review and flows without one
	Round   bool     // a review round was opened
	Covered bool     // the ledger already existed when the commit was made
}

// seenRound is one round as classify read it.
type seenRound struct {
	pr, series int
	read       bool // its reviewed lines were compared without doubt
}

// unreviewed is why no review saw the lines, and a note when the evidence
// cannot tell. A wrong reason is worse than none, since rows are never
// rewritten, so every doubt leaves it to the agent's reading.
func (a attribution) unreviewed(
	ctx context.Context, task string, seen []seenRound, series int, blocks []block,
) (string, string) {
	reason, note := a.evidence(ctx, task, seen, series, blocks)
	if reason == "" && a.in.UnreviewedReason != "" {
		return a.in.UnreviewedReason, joinNotes(note, StatedNote)
	}

	return reason, note
}

func (a attribution) evidence(
	ctx context.Context, task string, seen []seenRound, series int, blocks []block,
) (string, string) {
	counted, known := a.ofLandingPR(ctx, seen, series)
	if !known {
		return "", "cannot tell which PR landed the commit"
	}

	if len(counted) == 0 {
		return a.fromFlow(ctx, task, len(seen) > 0)
	}

	for _, r := range counted {
		if !r.read {
			return "", "a round could not be read"
		}
	}

	// the lines are the base's, so a later task's edit inside the range
	// hides them from every reviewed commit too
	if found, _, _ := a.find(ctx, a.in.Commit, 0, blocks); len(blocks) == 0 || len(found) != len(blocks) {
		return "", "the lines changed again after they landed"
	}

	return ChangedAfterReview, ""
}

// fromFlow reads the reason off the origin's flow when no round of the
// landing PR exists. elsewhere says the task's rounds belong to another PR,
// so a round on the ledger says nothing about this one.
func (a attribution) fromFlow(ctx context.Context, task string, elsewhere bool) (string, string) {
	if a.in.Flow == nil {
		return "", ""
	}

	ff, ok := a.in.Flow(ctx, task)

	switch {
	case !ok:
		return "", ""
	case !ff.Ran && ff.Covered:
		return NoFlow, ""
	case !ff.Ran:
		return "", "the origin is older than this ledger"
	case ff.Mixed:
		// the rows do not say which of the runs landed the commit
		return "", "the origin ran flows with a review and without one"
	case ff.Review && ff.Round && !elsewhere:
		return "", "a round was opened and its file is not readable"
	case ff.Review:
		return ReviewNotRun, ""
	case len(ff.Entries) > 0:
		return NoReviewStep, ""
	}

	// a run halted before its review leaves the same leaves as a flow with none
	return "", "the origin's flow entries were not recorded"
}

var squashPR = regexp.MustCompile(`\(#(\d+)\)$`)

// ofLandingPR is the rounds of the PR that landed the commit, because a
// second PR with no round is not explained by the first PR's rounds. A round
// is left out only when both sides name a PR and they differ. known is false
// when a task with several PRs has a round that cannot be placed.
func (a attribution) ofLandingPR(ctx context.Context, seen []seenRound, series int) ([]seenRound, bool) {
	pr, nth := 0, 0

	if m := squashPR.FindStringSubmatch(
		gitx.Out(ctx, a.in.Dir, "show", "-s", "--format=%s", a.in.Commit, "--"),
	); m != nil {
		pr, _ = strconv.Atoi(m[1])
	}

	if trailers, err := (lore.CLIGit{Dir: a.in.Dir}).Trailers(ctx, a.in.Commit); err == nil {
		if changes := trailers[lore.TrailerChange]; len(changes) > 0 {
			nth = 1
			if _, n, ok := strings.Cut(strings.TrimSpace(changes[0]), "."); ok {
				nth, _ = strconv.Atoi(n)
			}
		}
	}

	var out []seenRound

	for _, r := range seen {
		switch {
		case pr > 0 && r.pr > 0:
			if r.pr == pr {
				out = append(out, r)
			}
		case nth > 0 && r.series > 0:
			if r.series == nth {
				out = append(out, r)
			}
		case series > 1:
			return nil, false
		default:
			out = append(out, r)
		}
	}

	return out, true
}
