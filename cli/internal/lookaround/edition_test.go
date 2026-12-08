package lookaround

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// A row's next command names the caller's edition.
func TestNextCommandsUnderAnEdition(t *testing.T) {
	t.Parallel()

	r := &row{}
	r.Key, r.Stage = "GH-1", StagePROpen
	r.next(edition.Of("acme"))

	if r.Next.Command != "/acme:review GH-1" {
		t.Errorf("next = %q, want /acme:review GH-1", r.Next.Command)
	}

	r.Stage = StageReady
	r.next(edition.Of("acme"))

	if r.Next.Command != "acme finish GH-1" {
		t.Errorf("next = %q, want acme finish GH-1", r.Next.Command)
	}
}
