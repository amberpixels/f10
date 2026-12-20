package drive

import (
	"os"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A turn the hooks saw end without its report goes again, under the
// no-progress rule, when the pane shows Claude's input box. A dialog, no
// recorded end, or a screen with no input box halts as before, since typing
// the skill there could answer a dialog (FT-552).
func TestDriveResendsATurnThatEndedWithoutReporting(t *testing.T) {
	ready := testkit.ScreenWith("❯ ")
	dialog := "⏺ Bash(go test ./...)\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n"

	cases := map[string]struct {
		wait    string // the wait each stalled turn leaves, "" for none
		screen  string
		reports int // the turn that reports, 0 for none
		halts   string
		prompts int
		output  string
	}{
		"ended, then reports": {
			wait: `{"reason":"turn"}`, screen: ready, reports: 2, prompts: 2,
			output: "ended its turn without a report",
		},
		"ended on an API error, then reports": {
			wait: `{"reason":"failed","tool":"rate_limit"}`, screen: ready, reports: 2, prompts: 2,
			output: "ended its turn on an API error (rate_limit)",
		},
		"ended three times with nothing changed": {
			wait: `{"reason":"turn"}`, screen: ready, prompts: 3,
			halts: "ship failed 3 times in a row with nothing changed",
		},
		"a permission dialog": {
			wait: `{"reason":"permission","tool":"Bash"}`, screen: ready, prompts: 1,
			halts: "stopped without reporting",
		},
		"no recorded end": {screen: ready, prompts: 1, halts: "stopped without reporting"},
		"a turn end with no input box drawn": {
			wait: `{"reason":"turn"}`, screen: dialog, prompts: 1,
			halts: "stopped without reporting",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newDriveFixture(t, "GH-1", "ship")
			fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
			fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
			fx.opens("GH-1", "ws:GH-1", "pane:1")

			ship := skillPrompt(edition.Default, "ship", "GH-1", nil, runplan.ShipFlow{}, false)
			fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+ship, "{}")
			fx.f.Script("herdr agent read "+testkit.AgentOf("GH-1")+" --source visible", tc.screen)

			turns := 0
			fx.agent(t, func(string) {
				turns++

				if turns == tc.reports {
					fx.writeRun(t, "done", "", "", "")

					return
				}

				fx.writeRun(t, "running", "implement", "", "")

				if tc.wait == "" {
					return
				}

				if err := os.WriteFile(state.WaitPath(fx.in.StateDir, "s-GH-1"), []byte(tc.wait), 0o600); err != nil {
					t.Fatal(err)
				}
			})

			err := fx.drive(t)
			out := fx.out.String()

			if tc.halts == "" && err != nil {
				t.Fatalf("err = %v\n%s", err, out)
			}

			if tc.halts != "" && (testkit.ExitCode(err) != ui.ExitHalted || !strings.Contains(out, tc.halts)) {
				t.Errorf("err = %v, want a halt naming %q\n%s", err, tc.halts, out)
			}

			if tc.output != "" && !strings.Contains(out, tc.output) {
				t.Errorf("output lacks %q:\n%s", tc.output, out)
			}

			prompts := 0
			for _, c := range fx.f.Calls {
				if c == "herdr agent prompt "+testkit.AgentOf("GH-1")+" "+ship {
					prompts++
				}
			}

			if prompts != tc.prompts {
				t.Errorf("prompted ship %d times, want %d\n%s", prompts, tc.prompts, out)
			}
		})
	}
}
