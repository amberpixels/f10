package start

import (
	"context"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// --after on a base whose request merged, with nothing past its head, is
// refused: a branch cut from that stale head would land the base's commits again.
func TestAfterRefusesAMergedBase(t *testing.T) {
	r, tip := testkit.NewStackedRepo(t)

	merged := LandedLookup(func(context.Context, string) (forge.PR, bool, error) {
		return forge.PR{HeadSHA: tip, Status: forge.Merged, URL: "https://gh/pr/2"}, true, nil
	})

	_, _, err := baseFor(t.Context(), StartInput{Main: r.Dir, After: "FT-2", Landed: merged})
	if err == nil || !strings.Contains(err.Error(), "merged and carries nothing past it") {
		t.Fatalf("merged base: err = %v", err)
	}

	open := LandedLookup(func(context.Context, string) (forge.PR, bool, error) { return forge.PR{}, false, nil })

	base, dep, err := baseFor(t.Context(), StartInput{Main: r.Dir, After: "FT-2", Landed: open})
	if err != nil || dep == nil || base.flag != "--after" {
		t.Errorf("open base: %+v, %+v, %v; want FT-2's branch", base, dep, err)
	}
}

// FT-826: a merged base the tracker calls finished takes the After: line's
// route, with no base and no dependency. One still open keeps the refusal.
func TestAfterOnAMergedFinishedBaseIsTheDefaultBranch(t *testing.T) {
	r, tip := testkit.NewStackedRepo(t)

	merged := LandedLookup(func(context.Context, string) (forge.PR, bool, error) {
		return forge.PR{HeadSHA: tip, Status: forge.Merged, URL: "https://gh/pr/2"}, true, nil
	})

	in := StartInput{Main: r.Dir, After: "FT-2", Landed: merged, Tracker: baseTracker(true)}

	base, dep, err := baseFor(t.Context(), in)
	if err != nil || dep != nil || !base.finished || base.ref != "" {
		t.Errorf("finished base: %+v, %+v, %v; want no base and no dependency", base, dep, err)
	}

	_, _, err = baseFor(
		t.Context(),
		StartInput{Main: r.Dir, After: "FT-2", Landed: merged, Tracker: baseTracker(false)},
	)
	if err == nil || !strings.Contains(err.Error(), "merged and carries nothing past it") {
		t.Errorf("open base: err = %v, want the refusal kept", err)
	}
}
