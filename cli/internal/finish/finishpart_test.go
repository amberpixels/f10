package finish

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// A merged PR that declared a part leaves its task open on a tracker that
// closes nothing by keyword, and the same PR with no declaration closes it.
func TestSettleTrackerLeavesADeclaredPartOpen(t *testing.T) {
	t.Parallel()

	block, err := trace.RenderState(trace.State{Task: "GH-1", Step: "pr", Part: true, Left: "the CLI half"})
	if err != nil {
		t.Fatal(err)
	}

	plain, err := trace.RenderState(trace.State{Task: "GH-1", Step: "pr"})
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		body  string
		moved bool
	}{
		"declared":     {"First half.\n\n" + block, false},
		"not declared": {"All of it.\n\n" + plain, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var moved []string

			in := FinishInput{
				Task: testkit.Gh1,
				Move: func(_ context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) {
					moved = append(moved, r.ID)

					return true, nil
				},
			}

			notes := settleTracker(t.Context(), in, finishDecision{kind: landingPull, pull: forge.PR{Body: tc.body}})

			if got := slices.Contains(moved, "GH-1"); got != tc.moved {
				t.Errorf("the lead moved to finished = %v, want %v (notes %q)", got, tc.moved, notes)
			}

			said := strings.Contains(strings.Join(notes, "\n"), "stays open")
			if said == tc.moved {
				t.Errorf("notes %q, want the stays-open line only for a declared part", notes)
			}
		})
	}
}
