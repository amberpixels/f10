package lookaround

import (
	"encoding/json"
	"os"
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
