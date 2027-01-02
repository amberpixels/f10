package lookaround

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/drivestore"
)

// A finish held for the reader's own sign-off is their move, and one held for
// anybody else's is a wait.
func TestAHeldSignOffIsTheReadersMove(t *testing.T) {
	raw, err := os.ReadFile("testdata/derive/sign-off-the-readers-own.facts.json")
	if err != nil {
		t.Fatal(err)
	}

	for _, viewer := range []bool{true, false} {
		var f Facts
		if err := json.Unmarshal(raw, &f); err != nil { //nolint:musttag // a fixture's keys are the field names
			t.Fatal(err)
		}

		want := Progress{Mover: MoverPerson, Move: "sign off FT-1", Viewer: true}

		if !viewer {
			f.Viewer = "someone-else"
			want = Progress{Mover: MoverBlocked, Move: "waiting for ann to accept FT-1"}
		}

		if f.Local == nil {
			f.Local = &Local{}
		}

		on := drivestore.DoingOn{Row: "FT-1"}
		on.By, on.Step, on.Since = drivestore.ByWait, drivestore.StepSignOff, fixedNow
		on.Text = "waiting for ann to accept FT-1"
		f.Local.Doing = []drivestore.DoingOn{on}

		for _, r := range Derive(f, fixedNow, fixedSince).Rows {
			if p := r.Progress; r.Key == "FT-1" &&
				(p.Mover != want.Mover || p.Move != want.Move || p.Viewer != want.Viewer) {
				t.Errorf("viewer %v: %s %q viewer %v", viewer, p.Mover, p.Move, p.Viewer)
			}
		}
	}
}

// A prompt the input box holds keeps its reason apart from what it is. A
// record with no parts is one text, colon and all.
func TestAHeldPromptsMoveHasItsParts(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		task drivestore.Task
		want About
	}{
		"held": {heldTask("waiting", "a draft is in the input box"), About{What: "waiting", Why: "a draft is in the input box"}},
		"held, a record from before": {
			drivestore.Task{Skill: "ship", Held: "waiting: a draft"}, About{What: "waiting: a draft"},
		},
		"settling a conflict": {
			drivestore.Task{Work: &drivestore.Work{Step: drivestore.StepSettle, On: "main"}},
			About{What: "settling a conflict with main", Hold: HoldConflict},
		},
	} {
		d, ok := c.task.Doing()
		if !ok {
			t.Fatalf("%s: nothing under way", name)
		}

		got := doingMove(d)
		if got != c.want || got.line() != d.Text {
			t.Errorf("%s: %+v, want %+v for %q", name, got, c.want, d.Text)
		}
	}
}

func heldTask(what, why string) drivestore.Task {
	t := drivestore.Task{Skill: "ship"}
	t.Hold(what, why)

	return t
}

// Every derived move is its two parts joined, and none goes without them.
func TestAMoveIsItsPartsJoined(t *testing.T) {
	t.Parallel()

	paths, _ := filepath.Glob("testdata/derive/*.facts.json")
	kinds := map[string]bool{}

	check := func(at string, p *Progress) {
		switch {
		case p == nil:
		case p.Move == "" && p.About == nil:
		case p.About == nil || p.About.line() != p.Move:
			t.Errorf("%s: %q is about %+v", at, p.Move, p.About)
		default:
			kinds[p.About.Kind] = true
		}
	}

	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		var f Facts
		if err := json.Unmarshal(raw, &f); err != nil { //nolint:musttag // a fixture's keys are the field names
			t.Fatal(err)
		}

		for _, r := range Derive(f, fixedNow, fixedSince).Rows {
			check(path+" "+r.Key, r.Progress)

			if r.Bundle != nil {
				for _, m := range r.Bundle.Members {
					check(path+" "+r.Key+"/"+m.Key, m.Progress)
				}
			}
		}
	}

	for _, k := range []string{KindAnswer, KindReview, KindReviewAgain} {
		if !kinds[k] {
			t.Errorf("no fixture has a move of the kind %q", k)
		}
	}
}

// A stopped run's note can name anything, so its move is about no hold.
func TestAStoppedRunsNoteIsNoHold(t *testing.T) {
	t.Parallel()

	f := waitFacts()
	f.Local.Workspaces = nil
	f.Local.Runs[0].Ship, f.Local.Runs[0].Note = "failed", "the checks are red after a conflict"

	a := rowOf(t, f).Progress.About
	if a == nil || a.Why != "the checks are red after a conflict" || a.Hold != "" || a.Kind != "" {
		t.Errorf("about = %+v", a)
	}
}
