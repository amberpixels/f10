package lookaround

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/state"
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

// A task that runs outside its halted batch says so at every stage it can be
// at, with an open request as without one.
func TestARunOutsideItsBatchNamesTheWayBackIn(t *testing.T) {
	const want = "at review: it runs outside its halted batch; f10 resume FT-1 takes it back in"

	for _, stage := range []string{StageImplementing, StagePROpen, StageInReview} {
		r := &row{}
		r.Key, r.Stage = "FT-1", stage
		r.Run = &state.Run{
			Ship: "running", Leaf: "review", Note: "it runs outside its halted batch", Next: "f10 resume FT-1",
		}

		r.next(edition.Default)

		if r.Next.Text != want {
			t.Errorf("%s: next = %q, want %q", stage, r.Next.Text, want)
		}
	}
}
