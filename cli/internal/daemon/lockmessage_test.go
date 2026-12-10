package daemon

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// A custom edition runs the release its manifest pins, so a restart would
// load the same one: the message names the pin. Not parallel: it sets the
// process edition.
func TestLockMessageNamesTheEditionsPin(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })

	if got := lockMessage("0.100.0", "0.101.0"); !strings.Contains(got, "restart this Claude Code session") {
		t.Errorf("default edition: %q", got)
	}

	edition.SetProcess(edition.Of("acme"))

	got := lockMessage("0.100.0", "0.101.0")
	for _, want := range []string{"the acme edition runs f10 0.100.0", "pin to 0.101.0", "edition build --manifest"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q has no %q", got, want)
		}
	}
}
