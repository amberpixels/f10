package drive

import (
	"bytes"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
)

const stackedAB = "B-1 is stacked on A-1 (the comma); A-1 B-1 runs them side by side\n"

// A start typed with a comma says what it stacked before anything else; the
// daemon's --foreground child runs the same start and says nothing more.
func TestStartSaysWhatACommaStacks(t *testing.T) {
	t.Setenv(daemon.ResumeEnv, "")

	a, err := drivectl.ParseDriveArgs([]string{"A-1,B-1", "C-1"})
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	sayStacked(&out, a)

	if out.String() != stackedAB {
		t.Errorf("a comma start printed %q, want %q", out.String(), stackedAB)
	}

	out.Reset()

	plain, err := drivectl.ParseDriveArgs([]string{"A-1", "C-1@A-1"})
	if err != nil {
		t.Fatal(err)
	}

	sayStacked(&out, plain)

	if out.Len() != 0 {
		t.Errorf("an @ start printed %q, want nothing", out.String())
	}

	t.Setenv(daemon.ResumeEnv, "1")

	sayStacked(&out, a)

	if out.Len() != 0 {
		t.Errorf("the daemon's child printed %q, want nothing", out.String())
	}
}

// --propose --hint over a comma prints the stacking line first, and only it,
// because a typed order leaves nothing to propose.
func TestHintSaysWhatACommaStacks(t *testing.T) {
	for _, argv := range [][]string{{"A-1,B-1", "--hint"}, {"A-1,B-1", "--propose", "--hint"}} {
		sa, err := drivectl.ParseStart(argv)
		if err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		if err := runPropose(t.Context(), &cli.Command{Writer: &out}, sa.Drive); err != nil {
			t.Fatalf("%v: %v", argv, err)
		}

		if out.String() != stackedAB {
			t.Errorf("%v printed %q, want %q", argv, out.String(), stackedAB)
		}
	}
}
