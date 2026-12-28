package finish

import (
	"cmp"
	"context"
	"fmt"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/target"
)

// What a finish would do, in a word a client draws.
const (
	DoesMerge     = "merge"      // merge the open PR
	DoesCleanup   = "cleanup"    // the PR merged already: only clean up here
	DoesLandLocal = "land-local" // a branch never pushed merges into the local default branch
	DoesSpike     = "spike"      // a spike closes without a merge
	DoesLeaveOpen = "leave-open" // the PR stays open, and the local side is cleaned up
	DoesClose     = "close"      // the task closes with nothing landed
)

// A Preview is what a finish would do now, read without changing anything.
type Preview struct {
	Does string
	// PR and Number are the request's url and number, "" and 0 for a branch never pushed
	PR     string
	Number int
	// Head is the commit a confirmation names: an open PR's head, or the tip
	// of a branch never pushed. It is "" where nothing would land
	Head string
	// Checks is the open PR's head as one read found it, red and pending included
	Checks forge.HeadChecks
	// Choices are the questions the finish would still ask
	Choices []string
}

// peeked collects what a preview's decision found in place of acting on it.
type peeked struct {
	choices []string
	checks  forge.HeadChecks
	head    string
}

// take keeps the choices as data and reads the head once, never waiting.
func (p *peeked) take(ctx context.Context, in FinishInput, d finishDecision, choices []error) error {
	for _, c := range choices {
		p.choices = append(p.choices, c.Error())
	}

	switch {
	case d.kind == landingUnpushed:
		tip, err := gitx.Ref(ctx, in.Main, "refs/heads/"+d.name)
		if err != nil {
			return err
		}

		p.head = tip
	case d.kind == landingPull && d.pull.Status == forge.Open:
		hc, err := in.Host.HeadChecks(ctx, d.pull)
		if err != nil {
			return err
		}

		// a confirmation names this head, so a preview that could not read one
		// is refused, since an empty head would confirm and pin nothing
		p.checks, p.head = hc, cmp.Or(hc.SHA, d.pull.HeadSHA)
		if p.head == "" {
			return fmt.Errorf("the head commit of %s could not be read: look again in a moment", d.pull.URL)
		}
	}

	return nil
}

// PreviewOf reads what a finish of the task req names would do. It runs the
// finish's own refusals and decision, takes no lease and changes nothing, so
// a refusal is the error the finish itself would give.
func PreviewOf(ctx context.Context, t *target.Target, req Request) (Preview, error) {
	in, err := inputOf(ctx, t, req)
	if err != nil {
		return Preview{}, err
	}

	return preview(ctx, in)
}

func preview(ctx context.Context, in FinishInput) (Preview, error) {
	if in.Change == "" {
		in.Change = archive.ChangeOf(in.Storage.Reviews(in.Task.ID))
	}

	// a confirmation belongs to the finish itself, not to the look before it
	in.ConfirmHead, in.peek = "", &peeked{}

	d, err := decideFinish(ctx, in)
	if err != nil {
		return Preview{}, exitOf(err)
	}

	return Preview{
		Does: d.does(), PR: d.pull.URL, Number: d.pull.Number,
		Head: in.peek.head, Checks: in.peek.checks, Choices: in.peek.choices,
	}, nil
}

func (d finishDecision) does() string {
	switch d.kind {
	case landingPull:
		if d.pull.Status == forge.Open {
			return DoesMerge
		}

		return DoesCleanup
	case landingGone:
		return DoesCleanup
	case landingUnpushed:
		return DoesLandLocal
	case landingSpike:
		return DoesSpike
	case landingLeftOpen:
		return DoesLeaveOpen
	case landingNothing, landingDiscard, landingWontDo:
	}

	return DoesClose
}
