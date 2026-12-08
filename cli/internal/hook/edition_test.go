package hook

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// Under acme the hook takes acme's skills as its own and f10's as another
// plugin's. Not parallel: it sets the process edition.
func TestSkillMatchUnderAnEdition(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	if got := skillOf("acme:plan"); got != "plan" {
		t.Errorf("skillOf(acme:plan) = %q, want plan", got)
	}

	if got := skillOf("acme:debug"); got != "debug" {
		t.Errorf("skillOf(acme:debug) = %q, want debug", got)
	}

	if got := skillOf("f10:debug"); got != "" {
		t.Errorf("skillOf(f10:debug) = %q, want none: another plugin's", got)
	}

	if _, ok := statusToken("acme:status", "GH-1"); !ok {
		t.Error("acme:status is not read as the status skill")
	}

	if _, ok := statusToken("f10:status", "GH-1"); ok {
		t.Error("f10:status is read as acme's status skill")
	}

	if obs := skillStarted("f10:ship", "GH-1"); obs != nil {
		t.Errorf("f10:ship starts an acme skill: %v", obs)
	}
}
