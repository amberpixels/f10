package board

import (
	"bytes"
	"testing"

	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// A source over the network says how it is read again. The checkout does
// not, since trying again mends nothing there.
func TestRenderSourcesSaysWhatToDoNext(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	renderSources(&buf, lookaround.Board{Sources: []lookaround.Source{
		{Name: lookaround.SourceHost, Error: "gh did not answer in time"},
		{Name: lookaround.SourceLocal, Error: "no git"},
	}}, "")

	want := "host  failed  gh did not answer in time; a later `f10 board` reads it again\nlocal  failed  no git\n"
	if got := buf.String(); got != want {
		t.Errorf("sources =\n%s\nwant\n%s", got, want)
	}
}
