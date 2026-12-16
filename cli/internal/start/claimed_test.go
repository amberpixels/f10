package start

import (
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A typed start in a repo another edition claims is refused with exit 3,
// naming that edition's start. The daemon's own child never is.
func TestClaimedStart(t *testing.T) {
	tg := testkit.ChildTarget(t, "gh")
	tg.Effective.Edition = "acme"

	parse := func(argv ...string) drivectl.DriveArgs {
		t.Helper()

		a, err := drivectl.ParseDriveArgs(argv)
		if err != nil {
			t.Fatal(err)
		}

		return a
	}

	err := ClaimedStart(tg, edition.Default, parse("FT-1"))

	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != ui.ExitDeclined ||
		!strings.Contains(err.Error(), "this repo uses the acme edition") ||
		!strings.Contains(err.Error(), "/acme:start") || !strings.Contains(err.Error(), edition.AnyEditionFlag) {
		t.Fatalf("a claimed start = %v", err)
	}

	for name, a := range map[string]drivectl.DriveArgs{
		"the daemon's child": parse("FT-1", "--foreground"),
		"a resume":           parse("--resume", "3", "--foreground"),
	} {
		if err := ClaimedStart(tg, edition.Default, a); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}

	acme, _ := edition.Parse("acme")
	if err := ClaimedStart(tg, acme, parse("FT-1")); err != nil {
		t.Errorf("its own edition refused: %v", err)
	}

	tg.Effective.Edition = ""
	if err := ClaimedStart(tg, edition.Default, parse("FT-1")); err != nil {
		t.Errorf("an unclaimed repo refused: %v", err)
	}

	tg.Effective.Edition = "acme"
	t.Setenv(daemon.ResumeEnv, "1")

	if err := ClaimedStart(tg, edition.Default, parse("FT-1")); err != nil {
		t.Errorf("in the drive process: %v", err)
	}
}
