package observe

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// An acme agent types acme's CLI, which the observer reads as f10's.
// Not parallel: it sets the process edition.
func TestBashReadsTheEditionsCLI(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	obs := FromBash("acme task create < body.md", "GH-9\n", "")
	if len(obs) != 1 {
		t.Fatalf("observations = %v, want the created issue", obs)
	}

	if c, ok := obs[0].(*IssueCreated); !ok || c.ID != "GH-9" {
		t.Errorf("observation = %#v, want IssueCreated GH-9", obs[0])
	}
}
