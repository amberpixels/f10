package start

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/testkit"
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
