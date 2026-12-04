package start

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A typed suffix is the answer to "a follow-up PR?", and a resume or the
// daemon's own drive already went past the question: none reads the host.
func TestMergedStartSkips(t *testing.T) {
	testkit.NewFakes(t) // any git or host call is unscripted, and fails the test

	tg := testkit.ChildTarget(t, "gh")

	for _, argv := range [][]string{{"FT-1-2"}, {"FT-1-b", "FT-2-c"}} {
		a, err := drivectl.ParseDriveArgs(argv)
		if err != nil {
			t.Fatal(err)
		}

		if err := MergedStart(t.Context(), tg, a); err != nil {
			t.Errorf("%v: %v", argv, err)
		}
	}

	t.Setenv(daemon.ResumeEnv, "1")

	a, err := drivectl.ParseDriveArgs([]string{"FT-1"})
	if err != nil {
		t.Fatal(err)
	}

	if err := MergedStart(t.Context(), tg, a); err != nil {
		t.Errorf("in the drive process: %v", err)
	}
}

// A task whose own PR merged, with no live branch, is refused naming the PR
// and both ways on; a PR closed unmerged, a live branch or a failed read let
// the start go on.
func TestMergedStartRefuses(t *testing.T) {
	merged := forge.PR{URL: "https://x/pull/9", Status: forge.Merged}

	for _, c := range []struct {
		name   string
		pr     forge.PR
		live   bool
		failed bool
		refuse bool
	}{
		{name: "its PR merged", pr: merged, refuse: true},
		{name: "closed unmerged", pr: forge.PR{URL: "u", Status: forge.Closed}},
		{name: "a live branch", pr: merged, live: true},
		{name: "a failed read", pr: merged, failed: true},
	} {
		check := mergedCheck{
			resolve: func(_ context.Context, id string) (ref.Ref, error) { return ref.Ref{ID: id, Number: "1"}, nil },
			live:    func(context.Context, string) (bool, error) { return c.live, nil },
			branch:  func(context.Context, ref.Ref) (string, error) { return "FT-1/slug", nil },
			landed: func(_ context.Context, branch string) (forge.PR, bool, error) {
				if c.failed {
					return forge.PR{}, false, errors.New("gh: HTTP 502")
				}

				return c.pr, branch == "FT-1/slug", nil
			},
		}

		err := check.refuse(t.Context(), []string{"FT-1"})

		switch {
		case !c.refuse && err != nil:
			t.Errorf("%s: %v, want the start to go on", c.name, err)
		case c.refuse && (testkit.ExitCode(err) != ui.ExitDeclined || !strings.Contains(err.Error(), merged.URL) ||
			!strings.Contains(err.Error(), "f10 finish FT-1") || !strings.Contains(err.Error(), "f10 start FT-1-2")):
			t.Errorf("%s: %v, want exit 3 naming the PR, finish and the -2 start", c.name, err)
		}
	}
}
