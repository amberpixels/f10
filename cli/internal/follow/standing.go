package follow

import (
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/forge"
)

// The facts of a request a row can name as moved.
const (
	FactState     = "state"
	FactHead      = "head"
	FactChecks    = "checks"
	FactReview    = "review"
	FactMergeable = "mergeable"
	FactDraft     = "draft"
)

// Draft is a string, because a read that did not ask is neither.
const (
	Yes = "yes"
	No  = "no"
)

// A Standing is a request's facts as one read gave them. A fact the read
// did not ask for is empty: it never counts as a change and never
// overwrites a known one.
type Standing struct {
	PR   int
	Task string // the task the request joins, "" for none
	// Whole marks a read that asked for every fact, so its empty checks or
	// review decision mean the request has none, not that nobody asked
	Whole bool

	State     string // forge.Open, Merged or Closed
	Draft     string // Yes or No
	Head      string
	Checks    string
	Mergeable string
	Decision  string

	ReviewBy    string
	ReviewState string
	ReviewAt    time.Time

	MergedAt  time.Time
	ClosedAt  time.Time
	Additions int
	Deletions int
	Title     string
	URL       string
}

func yesNo(b bool) string {
	if b {
		return Yes
	}

	return No
}

// OfState is the standing a batched read gave: every fact the host has.
func OfState(n int, task string, s forge.PullState) Standing {
	return Standing{
		PR: n, Task: task, Whole: true, State: s.Status, Draft: yesNo(s.Draft), Head: s.HeadSHA, Checks: s.Checks,
		Mergeable: s.Mergeable, Decision: s.Decision,
		ReviewBy: s.Review.Author, ReviewState: s.Review.State, ReviewAt: s.Review.At,
		MergedAt: s.MergedAt, ClosedAt: s.ClosedAt, Additions: s.Additions, Deletions: s.Deletions,
		Title: s.Title, URL: s.URL,
	}
}

// OfRequest is the standing a read of one request gave a caller that acts
// on its own reading of it, as the watcher does: where it stands and its
// head. The checks and the draft mark have one writer, the batched read:
// the watcher counts only the required checks and does not ask for the
// draft mark, so recording either would turn one request back and forth.
func OfRequest(task string, p forge.PR) Standing {
	return Standing{
		PR: p.Number, Task: task, State: p.Status, Head: p.HeadSHA,
		MergedAt: p.MergedAt, ClosedAt: p.ClosedAt, Title: p.Title, URL: p.URL,
	}
}

// ofSaved is what a saved board holds of a request, which is the baseline
// for one no row names yet.
func ofSaved(p forge.PR) Standing {
	s := Standing{
		PR: p.Number, State: p.Status, Draft: yesNo(p.Draft), Head: p.HeadSHA, Checks: p.Checks,
		Mergeable: p.Mergeable, Decision: p.Decision, MergedAt: p.MergedAt, ClosedAt: p.ClosedAt,
		Title: p.Title, URL: p.URL,
	}

	for _, r := range p.Reviews {
		if r.At.After(s.ReviewAt) {
			s.ReviewBy, s.ReviewState, s.ReviewAt = r.Author, r.State, r.At
		}
	}

	return s
}

// Diff is prev with next's known facts laid over it, and the names of the
// facts that moved. A fact next leaves empty keeps prev's value.
func Diff(prev, next Standing) (Standing, []string) {
	out := prev
	out.PR, out.Whole = next.PR, false

	var changed []string

	set := func(fact string, old *string, now string) {
		if now == "" || now == *old {
			return
		}

		*old = now

		if fact != "" && !slices.Contains(changed, fact) {
			changed = append(changed, fact)
		}
	}

	// a whole read that gives none says the fact cleared: a new head with
	// no checks yet, or an approval withdrawn. The mergeability is left
	// out, because the host gives none while it is still working it out
	cleared := func(fact string, old *string, now string) {
		if next.Whole && now == "" && *old != "" {
			*old = ""

			changed = append(changed, fact)
		}
	}

	set(FactState, &out.State, next.State)
	set(FactHead, &out.Head, next.Head)
	set(FactChecks, &out.Checks, next.Checks)
	cleared(FactChecks, &out.Checks, next.Checks)
	set(FactReview, &out.Decision, next.Decision)
	cleared(FactReview, &out.Decision, next.Decision)
	set(FactMergeable, &out.Mergeable, next.Mergeable)
	set(FactDraft, &out.Draft, next.Draft)

	// a review counts by its time: the same reviewer reviewing again is one
	if next.ReviewAt.After(prev.ReviewAt) {
		out.ReviewBy, out.ReviewState, out.ReviewAt = next.ReviewBy, next.ReviewState, next.ReviewAt

		if !slices.Contains(changed, FactReview) {
			changed = append(changed, FactReview)
		}
	}

	set("", &out.Task, next.Task)
	set("", &out.Title, next.Title)
	set("", &out.URL, next.URL)

	if !next.MergedAt.IsZero() {
		out.MergedAt = next.MergedAt
	}

	if !next.ClosedAt.IsZero() {
		out.ClosedAt = next.ClosedAt
	}

	// a reopened request is closed no longer
	if out.State == forge.Open {
		out.MergedAt, out.ClosedAt = time.Time{}, time.Time{}
	}

	// the size is the head's, so it is taken only from a read that gave the head
	if next.Head != "" && next.Additions+next.Deletions > 0 {
		out.Additions, out.Deletions = next.Additions, next.Deletions
	}

	slices.Sort(changed)

	return out, changed
}

func stamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}

	return timestamppb.New(t)
}

func (s Standing) payload(changed []string) *f10v1.RequestChanged {
	return &f10v1.RequestChanged{
		Pr: int32(s.PR), Changed: changed, //nolint:gosec // a request number
		State: s.State, Draft: s.Draft, Head: s.Head, Checks: s.Checks, Mergeable: s.Mergeable,
		Decision: s.Decision, ReviewBy: s.ReviewBy, ReviewState: s.ReviewState, ReviewAt: stamp(s.ReviewAt),
		MergedAt: stamp(s.MergedAt), ClosedAt: stamp(s.ClosedAt),
		Additions: int32(s.Additions), Deletions: int32(s.Deletions), //nolint:gosec // line counts
		Title: s.Title, Url: s.URL,
	}
}

func standingOf(task string, p *f10v1.RequestChanged) Standing {
	s := Standing{
		PR: int(p.GetPr()), Task: task, State: p.GetState(), Draft: p.GetDraft(), Head: p.GetHead(),
		Checks: p.GetChecks(), Mergeable: p.GetMergeable(), Decision: p.GetDecision(),
		ReviewBy: p.GetReviewBy(), ReviewState: p.GetReviewState(),
		Additions: int(p.GetAdditions()), Deletions: int(p.GetDeletions()), Title: p.GetTitle(), URL: p.GetUrl(),
	}

	if t := p.GetReviewAt(); t != nil {
		s.ReviewAt = t.AsTime()
	}

	if t := p.GetMergedAt(); t != nil {
		s.MergedAt = t.AsTime()
	}

	if t := p.GetClosedAt(); t != nil {
		s.ClosedAt = t.AsTime()
	}

	return s
}
