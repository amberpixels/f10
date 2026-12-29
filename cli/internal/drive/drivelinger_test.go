package drive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

const leftShell = `until tail -n 1 out | grep -q end_turn; do sleep 5; done`

// readsPane is the plain screen read that shows whether a dialog is drawn.
var readsPane = "herdr agent read " + testkit.AgentOf("GH-1") + " --source visible"

// writeTurnEnd leaves what the Stop hook does: a turn wait opened at, by the
// turn of prompt, with the tasks left running.
func (fx *driveFixture) writeTurnEnd(t *testing.T, reason, prompt string, at time.Time, left ...state.LeftTask) {
	t.Helper()

	raw, err := json.Marshal(state.Wait{Reason: reason, At: at, PromptID: prompt, Left: left})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(state.WaitPath(fx.in.StateDir, "s-GH-1"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// prompted leaves what the prompt hook does: the open wait closed, and the
// session's mark.
func (fx *driveFixture) prompted(t *testing.T, id string) {
	t.Helper()

	_ = os.Remove(state.WaitPath(fx.in.StateDir, "s-GH-1"))

	if err := state.MarkPrompt(fx.in.StateDir, "s-GH-1", "/code/repo.GH-1", id, fx.clock); err != nil {
		t.Fatal(err)
	}
}

// lingers plays GH-1's agent with Herdr showing it as working from first to
// last: a prompt's turn runs a tick after the hook saw it. turn ends it.
func (fx *driveFixture) lingers(t *testing.T, turn func(prompt, id string)) {
	t.Helper()

	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "working"))
	fx.f.Script(readsPane, testkit.ScreenWith("❯ "))

	seen, pending := 0, ""

	fx.onTick[121] = func() { t.Fatalf("the drive never ended, prompts %q\n%s", fx.prompts(), fx.out.String()) }

	for tick := 1; tick <= 120; tick++ {
		fx.onTick[tick] = func() {
			if pending != "" {
				p := pending
				pending = ""
				turn(p, "p"+strconv.Itoa(seen))

				return
			}

			if sent := fx.prompts(); len(sent) > seen {
				pending = sent[seen]
				seen++
				fx.prompted(t, "p"+strconv.Itoa(seen))
			}
		}
	}
}

func (fx *driveFixture) prompts() []string {
	var out []string

	for _, c := range fx.f.Calls {
		if p, ok := strings.CutPrefix(c, "herdr agent prompt "+testkit.AgentOf("GH-1")+" "); ok {
			out = append(out, p)
		}
	}

	return out
}

// guardStopped is a fixture whose ship is under way in a turn prompted as p0
// before the drive came, with the clean catchup the guard's stop asks for.
func guardStopped(t *testing.T) (*driveFixture, *binaryCatchupFake) {
	t.Helper()

	fx := newDriveFixture(t, "GH-1", "ship")
	fx.adoptsGH1()

	clean := &binaryCatchupFake{stops: []bool{false}}
	fx.binaryCatchup(t, clean, t.TempDir())
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+resumeGH1, "{}")

	return fx, clean
}

// FT-989's batch: ship recorded the guard's stop and ended its turn, and a
// shell it left running kept Herdr showing the agent as working. The drive
// catches up and resumes ship all the same.
func TestDriveHandlesAStopUnderALeftoverShell(t *testing.T) {
	fx, clean := guardStopped(t)
	ship := "/f10:ship GH-1 --driven"
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+ship, "{}")
	fx.f.Meta.Seed("GH-1", branchmeta.Landed, "")

	fx.lingers(t, func(prompt, id string) {
		if prompt == resumeGH1 {
			fx.writeRun(t, "done", "", "", "")
		} else {
			fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
			fx.f.Meta.Seed("GH-1", branchmeta.Landed, "main")
		}

		fx.writeTurnEnd(t, "turn", id, fx.clock, state.LeftTask{Type: "shell", Command: leftShell})
	})

	// at rest until the first prompt goes out
	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"))

	err := fx.drive(t)
	out := fx.out.String()

	if err != nil || clean.integrals == 0 || !strings.Contains(out, "GH-1:    done: ship") ||
		!strings.Contains(out, "shell `"+leftShell[:20]) {
		t.Errorf("err = %v, %d catchups, prompts %q\n%s", err, clean.integrals, fx.prompts(), out)
	}
}

// A daemon restarted while the shell still runs attaches the catchup the
// mark asks for to the ship's own ended turn: that turn's stop counts as its
// report, so the catchup and then ship go out.
func TestDriveRestartedUnderALeftoverShell(t *testing.T) {
	fx, clean := guardStopped(t)
	fx.lingers(t, func(_, id string) {
		fx.writeRun(t, "done", "", "", "")
		fx.writeTurnEnd(t, "turn", id, fx.clock, state.LeftTask{Type: "shell", Command: leftShell})
	})

	fx.clock = fx.clock.Add(-time.Hour)
	fx.prompted(t, "p0")
	fx.clock = fx.clock.Add(10 * time.Minute)
	fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
	fx.stoppedAt(t, fx.clock)
	fx.writeTurnEnd(t, "turn", "p0", fx.clock, state.LeftTask{Type: "shell", Command: leftShell})
	fx.clock = fx.clock.Add(50 * time.Minute)

	err := fx.drive(t)
	if out := fx.out.String(); err != nil || clean.integrals != 1 || !strings.Contains(out, "GH-1:    done: ship") {
		t.Errorf("err = %v, %d catchups, prompts %q\n%s", err, clean.integrals, fx.prompts(), out)
	}
}

// stoppedAt dates the stop in GH-1's run file.
func (fx *driveFixture) stoppedAt(t *testing.T, at time.Time) {
	t.Helper()

	f, err := os.OpenFile(filepath.Join(fx.in.StateDir, "s-GH-1.state"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if _, err := f.WriteString("stopped_at " + strconv.FormatInt(at.Unix(), 10) + "\n"); err != nil {
		t.Fatal(err)
	}
}

// lookAt polls GH-1 once at clock, its skill sent an hour before, its agent
// showing as working.
func (fx *driveFixture) lookAt(t *testing.T, change func(r *DriveRun)) (*DriveRun, error) {
	t.Helper()

	r := &DriveRun{Task: DriveTask{Ref: ref.Ref{ID: "GH-1"}}}
	openRun(r)
	r.turn = turn{Skill: "ship", SentAt: fx.clock.Add(-time.Hour), begun: true}

	if change != nil {
		change(r)
	}

	fx.in.view().Wss = []agentctl.Workspace{{ID: r.O.Ws.ID, Path: r.O.Path, Status: agentctl.StatusWorking}}
	live, err := state.List(fx.in.StateDir, fx.clock, fx.in.TTL)
	if err != nil {
		t.Fatal(err)
	}

	fx.in.view().live = live

	return r, fx.in.poll(t.Context(), r)
}

// A turn that may still run is never typed into: anything short of a report,
// an end the hooks saw for the last prompt, and the input box on screen
// leaves a working agent alone.
func TestDriveLeavesAWorkingAgentAlone(t *testing.T) {
	shell := state.LeftTask{Type: "shell", Command: leftShell}

	for name, tc := range map[string]struct {
		change func(r *DriveRun)
		left   func(fx *driveFixture, t *testing.T)
		screen string
	}{
		"no stop recorded, a verify parked": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeRun(t, "running", "implement", "", "")
			fx.writeTurnEnd(t, "turn", "p1", fx.clock.Add(-time.Minute), shell)
		}},
		"the turn goes on after the stop": {left: func(fx *driveFixture, t *testing.T) {
			_ = os.Remove(state.WaitPath(fx.in.StateDir, "s-GH-1"))
		}},
		"a permission dialog": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeTurnEnd(t, "permission", "p1", fx.clock.Add(-time.Minute), shell)
		}},
		"a question": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeTurnEnd(t, "question", "p1", fx.clock.Add(-time.Minute), shell)
		}},
		"no input box": {screen: "Do you want to proceed?\n ❯ 1. Yes\n"},
		"a wait older than the prompt": {
			change: func(r *DriveRun) { r.SentAt = r.SentAt.Add(59*time.Minute + 30*time.Second) },
		},
		"a wait just opened": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeTurnEnd(t, "turn", "p1", fx.clock.Add(-time.Second), shell)
		}},
		// the Stop hook is async: it wrote after the next prompt was handled
		"a late Stop under a newer prompt": {left: func(fx *driveFixture, t *testing.T) {
			at := fx.clock.Add(-time.Minute)
			if err := state.MarkPrompt(fx.in.StateDir, "s-GH-1", "/code/repo.GH-1", "p2", at); err != nil {
				t.Fatal(err)
			}

			fx.writeTurnEnd(t, "turn", "p1", at.Add(20*time.Millisecond), shell)
		}},
		"no prompt mark": {left: func(fx *driveFixture, t *testing.T) {
			_ = os.Remove(state.PromptedPath(fx.in.StateDir, "s-GH-1"))
		}},
		"a wait with no time": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeTurnEnd(t, "turn", "p1", time.Time{}, shell)
		}},
		"a subagent still running": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeTurnEnd(t, "turn", "p1", fx.clock.Add(-time.Minute), shell, state.LeftTask{Type: "subagent"})
		}},
		"no list, background work marked": {left: func(fx *driveFixture, t *testing.T) {
			fx.writeTurnEnd(t, "turn", "p1", fx.clock.Add(-time.Minute))

			mark := state.Background{At: fx.clock.Add(-2 * time.Minute), Parked: true}
			if err := state.MarkBackground(fx.in.StateDir, "s-GH-1", mark); err != nil {
				t.Fatal(err)
			}
		}},
		// a restarted drive attached to a catchup parked on its verify: the
		// guard's stop it runs under is older than its prompt
		"an attached catchup parked on its verify": {
			change: func(r *DriveRun) {
				r.Skill, r.attached, r.SentAt = "catchup", true, r.SentAt.Add(30*time.Minute)
			},
			left: func(fx *driveFixture, t *testing.T) { fx.stoppedAt(t, fx.clock.Add(-40*time.Minute)) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newDriveFixture(t, "GH-1", "ship")
			fx.f.Script(readsPane, testkit.ScreenWith("❯ "))

			if tc.screen != "" {
				fx.f.Script(readsPane, tc.screen)
			}

			now := fx.clock
			fx.clock = now.Add(-50 * time.Minute)
			fx.prompted(t, "p1")
			fx.clock = now.Add(-2 * time.Minute)
			fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
			fx.clock = now
			fx.writeTurnEnd(t, "turn", "p1", now.Add(-time.Minute), shell)

			if tc.left != nil {
				tc.left(fx, t)
			}

			r, err := fx.lookAt(t, tc.change)
			if err != nil || r.Phase != atRunning || !r.begun || len(fx.prompts()) != 0 || fx.out.Len() != 0 {
				t.Errorf("err = %v, phase %v, begun %v, prompts %q\n%s",
					err, r.Phase, r.begun, fx.prompts(), fx.out.String())
			}
		})
	}
}

// A prompt mark of another id counts when it is clearly older than the turn's
// end: a message the agent took mid-turn leaves one.
func TestTurnOverWithAPromptTakenMidTurn(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "ship")
	fx.f.Script(readsPane, testkit.ScreenWith("❯ "))

	now := fx.clock
	fx.clock = now.Add(-3 * time.Minute)
	fx.prompted(t, "p2")
	fx.clock = now
	fx.writeRun(t, "partial", "implement", "", "1. Which way? [left | right]")
	fx.writeTurnEnd(t, "turn", "p1", now.Add(-time.Minute), state.LeftTask{Type: "monitor", Description: "ci"})

	_, err := fx.lookAt(t, nil)
	if res, ok := endOf(err); !ok || res.ask == "" {
		t.Errorf("err = %v, want the ask of the ended turn\n%s", err, fx.out.String())
	}
}

// The prompt a draft held goes out again while the shell still runs, and
// one a new turn overtook does not.
func TestDriveSendsAHeldPromptUnderALeftoverShell(t *testing.T) {
	for name, tc := range map[string]struct {
		overtaken bool
		prompts   int
	}{"the draft cleared": {prompts: 1}, "a turn began meanwhile": {overtaken: true}} {
		t.Run(name, func(t *testing.T) {
			fx, _ := guardStopped(t)
			fx.f.Script(readsPane, testkit.ScreenWith("❯ "))
			fx.f.Meta.Seed("GH-1", branchmeta.Landed, "")

			now := fx.clock
			fx.clock = now.Add(-30 * time.Minute)
			fx.prompted(t, "p1")
			fx.clock = now
			fx.writeShipStop(t, "partial", "pr", 4, catchupNext)

			ended := now.Add(-20 * time.Minute)
			fx.writeTurnEnd(t, "turn", "p1", ended, state.LeftTask{Type: "shell", Command: leftShell})

			if tc.overtaken {
				fx.prompted(t, "p2")
			}

			r, err := fx.lookAt(t, func(r *DriveRun) {
				r.O.Branch = "GH-1"
				r.SentAt, r.begun = now.Add(-time.Minute), false
				r.held = "waiting: a draft is in the input box"
				r.rested = &restMark{session: "s-GH-1", at: ended}
			})
			if err != nil || len(fx.prompts()) != tc.prompts || (r.held == "") != (tc.prompts == 1) {
				t.Errorf("err = %v, held %q, prompts %q\n%s", err, r.held, fx.prompts(), fx.out.String())
			}
		})
	}
}

// A task whose agent goes on showing as working after its run reported says
// so once, in the log and on its record, and not before the limit.
func TestDriveSaysATaskIsStuck(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "ship")
	fx.in.Root = t.TempDir()
	fx.in.Rec = &drivestore.Record{Tasks: []drivestore.Task{{ID: "GH-1", Skill: "ship"}}}

	if err := drivestore.Create(fx.in.Root, fx.in.Rec); err != nil {
		t.Fatal(err)
	}

	fx.f.Script(readsPane, testkit.ScreenWith("❯ "))
	fx.prompted(t, "p1")
	fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
	fx.writeTurnEnd(t, "turn", "p1", fx.clock, state.LeftTask{Type: "subagent", Description: "review the change"})

	sent := fx.clock
	r := &DriveRun{}

	for _, tc := range []struct {
		after time.Duration
		lines int
	}{{lingerLimit - time.Second, 0}, {lingerLimit, 1}, {2 * lingerLimit, 1}} {
		fx.clock = sent.Add(tc.after)

		stuck := r.stuck

		var err error
		if r, err = fx.lookAt(t, func(r *DriveRun) { r.SentAt, r.stuck = sent, stuck }); err != nil {
			t.Fatal(err)
		}

		if got := strings.Count(fx.out.String(), "GH-1 ship: stuck: "); got != tc.lines {
			t.Errorf("%v after the stop: %d lines, want %d\n%s", tc.after, got, tc.lines, fx.out.String())
		}
	}

	rec, err := drivestore.Read(fx.in.Root, fx.in.Rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	standing := taskStanding(*rec.Task("GH-1"), true, nil, nil)
	stuck := "ship stuck: its agent still shows as working, though its run says ship partial at pr since "

	if !strings.HasPrefix(standing, stuck) ||
		!strings.HasSuffix(standing, "left running: subagent `review the change`") {
		t.Errorf("standing = %q", standing)
	}

	fx.in.unstick(r)

	if rec, err = drivestore.Read(fx.in.Root, fx.in.Rec.Number); err != nil || rec.Task("GH-1").Stuck != "" {
		t.Errorf("record after = %+v, %v", rec.Task("GH-1"), err)
	}
}

// A handed-back task waits for its pane's turn however long its shell runs,
// and says so once that turn has been over for the limit. The turn that hands
// back a ship halted long ago is not stuck.
func TestAHandedBackTaskSaysItIsStuck(t *testing.T) {
	for name, tc := range map[string]struct {
		ended time.Duration // how long ago the turn ended, 0 for still running
		stuck bool
	}{
		"the turn runs":                   {},
		"the turn just ended":             {ended: time.Minute},
		"the turn ended, a shell is left": {ended: lingerLimit, stuck: true},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newDriveFixture(t, "GH-1", "ship")
			now := fx.clock
			fx.clock = now.Add(-time.Hour)
			fx.writeShipStop(t, "partial", "pr", 4, "")
			fx.clock = now.Add(-10 * time.Minute)
			fx.prompted(t, "p1")
			fx.clock = now

			if tc.ended > 0 {
				fx.writeTurnEnd(t, "turn", "p1", now.Add(-tc.ended), state.LeftTask{Type: "shell", Command: leftShell})
			}

			r := &DriveRun{Task: DriveTask{Ref: ref.Ref{ID: "GH-1"}}}
			openRun(r)
			fx.in.stuckBehind(r, "ship")

			line := "GH-1 ship: stuck: its agent still shows as working, though its turn ended"
			if got := strings.Contains(fx.out.String(), line); got != tc.stuck {
				t.Errorf("stuck = %v, want %v\n%s", got, tc.stuck, fx.out.String())
			}
		})
	}
}

// A drive that comes to a turn already over under a leftover shell goes on as
// for an agent at rest: it sends an answer the ask waited for, and a ship
// that has not started after its plan.
func TestDriveTakesOverUnderALeftoverShell(t *testing.T) {
	const reply = "1. proceed"

	for name, tc := range map[string]struct {
		args   []string
		left   func(fx *driveFixture, t *testing.T)
		prompt string
	}{
		"an answered ask": {
			args: []string{"--answer", reply},
			left: func(fx *driveFixture, t *testing.T) {
				fx.writeRun(t, "blocked", "judge", "", "1. Go on? [proceed | stop]")
			},
			prompt: reply,
		},
		"a ship not started": {
			left:   func(fx *driveFixture, t *testing.T) { fx.writeRun(t, "upcoming", "", "", "") },
			prompt: "/f10:ship GH-1 --driven",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newDriveFixture(t, append([]string{"GH-1", "ship"}, tc.args...)...)
			fx.adoptsGH1()
			fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+tc.prompt, "{}")
			fx.lingers(t, func(_, id string) {
				fx.writeRun(t, "done", "", "", "")
				fx.writeTurnEnd(t, "turn", id, fx.clock)
			})

			now := fx.clock
			fx.clock = now.Add(-time.Hour)
			fx.prompted(t, "p0")
			fx.clock = now.Add(-50 * time.Minute)
			tc.left(fx, t)
			fx.writeTurnEnd(t, "turn", "p0", fx.clock, state.LeftTask{Type: "shell", Command: leftShell})
			fx.clock = now

			err := fx.drive(t)
			if got := fx.prompts(); err != nil || len(got) != 1 || got[0] != tc.prompt {
				t.Errorf("err = %v, prompts %q\n%s", err, got, fx.out.String())
			}
		})
	}
}
