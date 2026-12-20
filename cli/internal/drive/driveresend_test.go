package drive

import (
	"os"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/drivestore"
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
		wait    string   // the wait each stalled turn leaves, "" for none
		screens []string // the plain screen reads in order, the last repeating
		draft   bool     // a draft holds the resend back once
		reports int      // the turn that reports, 0 for none
		resent  string   // the task's resend label once the drive ends
		halts   string
		prompts int
		output  string
	}{
		"ended, then reports": {
			wait: `{"reason":"turn"}`, screens: []string{ready}, reports: 2, prompts: 2,
			output: "ended its turn without a report",
		},
		"ended on an API error, then reports": {
			wait: `{"reason":"failed","tool":"rate_limit"}`, screens: []string{ready}, reports: 2, prompts: 2,
			output: "ended its turn on an API error (rate_limit)",
		},
		"ended three times with nothing changed": {
			wait: `{"reason":"turn"}`, screens: []string{ready}, prompts: 3,
			halts: "ship failed 3 times in a row with nothing changed",
		},
		"a permission dialog": {
			wait: `{"reason":"permission","tool":"Bash"}`, screens: []string{ready}, prompts: 1,
			halts: "stopped without reporting",
		},
		"no recorded end": {screens: []string{ready}, prompts: 1, halts: "stopped without reporting"},
		"a dialog drawn before the resend goes out": {
			wait: `{"reason":"turn"}`, screens: []string{ready, dialog}, prompts: 1,
			halts: "it is waiting on something in its own pane",
		},
		"a resend a draft held back": {
			wait: `{"reason":"turn"}`, screens: []string{ready}, draft: true, reports: 2, prompts: 2,
			resent: "resent: it ended its turn without a report, 1 of 3",
		},
		"a turn end with no input box drawn": {
			wait: `{"reason":"turn"}`, screens: []string{dialog}, prompts: 1,
			halts: "stopped without reporting",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newDriveFixture(t, "GH-1", "ship")
			fx.in.Root = t.TempDir() // the record keeps the resend label
			fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
			fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
			fx.opens("GH-1", "ws:GH-1", "pane:1")

			ship := skillPrompt(edition.Default, "ship", "GH-1", nil, runplan.ShipFlow{}, false)
			fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+ship, "{}")
			fx.f.Script("herdr agent read "+testkit.AgentOf("GH-1")+" --source visible", tc.screens...)

			if tc.draft {
				// the first send starts the agent; the resend's draft check finds a draft once
				fx.f.Script("herdr agent read "+testkit.AgentOf("GH-1")+" --source visible --format ansi",
					testkit.ScreenWith("❯ what about the tests"), testkit.ScreenWith("❯ "))
			}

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

			if tc.resent != "" {
				rec, err := drivestore.Read(fx.in.Root, 1)
				if err != nil {
					t.Fatal(err)
				}

				if got := rec.Task("GH-1").Resent; got != tc.resent {
					t.Errorf("resent = %q, want %q\n%s", got, tc.resent, out)
				}
				if !strings.Contains(out, "a draft is in the input box") {
					t.Errorf("the resend was not held:\n%s", out)
				}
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
