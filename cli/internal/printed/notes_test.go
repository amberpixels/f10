package printed

import (
	"fmt"
	"slices"
	"testing"
)

func TestNotesAreTheWarningsALineEach(t *testing.T) {
	t.Parallel()

	o := New(false)
	fmt.Fprintln(&o.Stdout, "batch 4 started")

	if got := o.Notes(); len(got) != 0 {
		t.Errorf("notes = %q with no warning", got)
	}

	fmt.Fprint(&o.Stderr, "f10: FT-9 has no kind\n\n  map it  \n")

	if got := o.Notes(); !slices.Equal(got, []string{"f10: FT-9 has no kind", "  map it"}) {
		t.Errorf("notes = %q", got)
	}
}
