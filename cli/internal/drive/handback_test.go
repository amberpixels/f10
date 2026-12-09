package drive

import (
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

const defaultFlow = "plan judge implement pr review:local judge cleanup pr finish"

// A handed-back ship resumes after the last entry its branch proves on the
// flow it now runs: entries with no evidence of their own count as done
// once a later one is proven, and only a second pr proves nothing.
func TestStandingEntry(t *testing.T) {
	ship := flow.Of(strings.Fields(defaultFlow)).Ship()
	pushed := taskState{Head: "a", Origin: "a", Pr: "12", shipCode: true, plan: true}

	cases := map[string]struct {
		s       taskState
		ship    flow.Flow
		at      string
		shipped bool
	}{
		"nothing":        {taskState{}, ship, "", false},
		"plan judged":    {taskState{plan: true, PlanJudged: true}, ship, "resume at implement", false},
		"commits, no PR": {taskState{plan: true, shipCode: true}, ship, "resume at pr (entry 3)", false},
		"commits, dirty tree": {
			taskState{plan: true, PlanJudged: true, shipCode: true, busy: "dirty"},
			ship,
			"resume at implement",
			false,
		},
		"pushed, no PR": {
			taskState{Head: "a", Origin: "a", shipCode: true},
			ship,
			"resume at pr (entry 3)",
			false,
		},
		"open PR": {pushed, ship, "resume at review:local", false},
		"reviewed": {
			with(pushed, func(s *taskState) { s.Reviews = 1 }),
			ship,
			"resume at judge (entry 5)",
			false,
		},
		"reviewed and judged": {
			with(pushed, func(s *taskState) { s.Reviews, s.ChangeJudged = 1, true }),
			ship,
			"resume at cleanup",
			false,
		},
		"judged, fixes not pushed": {
			with(pushed, func(s *taskState) { s.Reviews, s.ChangeJudged, s.Head = 1, true, "b" }),
			ship,
			"resume at cleanup",
			false,
		},
		"prose: commits, no PR": {
			taskState{shipCode: true},
			flow.Of([]string{"implement", "cleanup", "pr"}),
			"resume at cleanup",
			false,
		},
		"every entry proven":        {taskState{shipCode: true}, flow.Of([]string{"implement"}), "", true},
		"a flow picked by its area": {pushed, nil, "", false},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			at, shipped := standingEntry(tc.s, tc.ship)
			if at != tc.at || shipped != tc.shipped {
				t.Errorf("standingEntry = %q, %v; want %q, %v", at, shipped, tc.at, tc.shipped)
			}
		})
	}
}

func with(s taskState, change func(*taskState)) taskState {
	change(&s)

	return s
}

// A task its own pane handed back waits for that turn to end, then gets
// ship where its branch stands on the flow it now runs, whatever an earlier
// run left: a --local ship that read done (and a drive record that saw it),
// a ship the user interrupted, which still reads running, or one that
// stopped. None halts, and none skips to finish.
func TestDriveSendsAHandedBackShipWhereItsBranchStands(t *testing.T) {
	cases := map[string]func(fx *driveFixture, t *testing.T){
		"local ship done": func(fx *driveFixture, t *testing.T) {
			fx.writeRun(t, "done", "", "", "")
			fx.f.Meta.Seed("GH-1", branchmeta.Drive, "ship")
		},
		"interrupted ship": func(fx *driveFixture, t *testing.T) { fx.writeRun(t, "running", "implement", "", "") },
		"stopped ship": func(fx *driveFixture, t *testing.T) {
			fx.writeShipStop(t, "partial", "implement", 2, "fix the failing test, then run f10 resume")
		},
	}

	prompt := "herdr agent prompt " + testkit.AgentOf("GH-1") + " /f10:ship GH-1 resume at pr (entry 3) --driven"

	for name, left := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newDriveFixture(t, "GH-1", "plan", "ship")
			fx.in.Flow = runplan.ShipFlow{Runs: defaultFlow}
			fx.adoptsGH1()

			// the branch holds the task's own commits, and no PR
			fx.f.Absent = slices.DeleteFunc(fx.f.Absent, func(p string) bool { return p == "git rev-list --count " })
			fx.f.Defaults = map[string]string{"git rev-list --count ": "2"}

			fx.f.Meta.Seed("GH-1", branchmeta.Handing, "GH-1")
			fx.in.Storage = storage.Root(t.TempDir())
			testkit.WritePlan(t, fx.in.Storage.Plan("GH-1"))
			left(fx, t)

			fx.f.Script(prompt, "{}")
			fx.f.Script(
				testkit.WsList,
				unopened,
				listing("GH-1", "working"),
				listing("GH-1", "idle"),
				listing("GH-1", "working"),
				listing("GH-1", "idle"),
			)
			fx.onTick[3] = func() { fx.writeRun(t, "done", "", "", "") }

			err := fx.drive(t)

			if !fx.f.Called(prompt) {
				t.Fatalf("ship was not prompted at pr: %q\n%s", fx.f.Calls, fx.out.String())
			}

			if err != nil || !strings.Contains(fx.out.String(), "waiting for the pane's own turn to end") {
				t.Errorf("err = %v\n%s", err, fx.out.String())
			}

			if v := branchmeta.Out(t.Context(), fx.in.Main, "GH-1", branchmeta.Handing); v != "" {
				t.Errorf("hand-back mark = %q, want it gone once the pane rested", v)
			}
		})
	}
}
