package hostops_test

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/callout"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

// The two readers of an After: line must name one base for a rewritten task,
// whose original keeps a line of its own.
func TestReadersAgreeOnARewrittenTask(t *testing.T) {
	t.Parallel()

	for _, plain := range []bool{false, true} {
		body, err := callout.Compose("Old.\n\nAfter: FT-1", "New.\n\nAfter: FT-1", plain)
		if err != nil {
			t.Fatal(err)
		}

		for name, c := range map[string]struct{ body, want string }{
			"rewritten": {body, "FT-1"},
			"moved":     {hostops.WithAfter(body, "FT-2"), "FT-2"},
			"dropped":   {hostops.WithAfter(body, ""), ""},
			"added":     {hostops.WithAfter(hostops.WithAfter(body, ""), "FT-3"), "FT-3"},
		} {
			doc := "# FT-9: T\n\nOPEN · https://x/9\n\n" + c.body
			read := ready.ParseRead(doc+"\n\n"+"# FT-10: U\n\nOPEN\n\n"+c.body, taskid.IsWord)

			if len(read) != 2 {
				t.Fatalf("%s: read %d tasks", name, len(read))
			}

			for reader, got := range map[string]string{
				"AfterIn":         hostops.AfterIn(c.body),
				"ParseRead":       read[0].After,
				"ParseRead rider": read[1].After,
				"Untitled":        ready.Untitled("FT-9", doc).After,
			} {
				if got != c.want {
					t.Errorf("%s (plain %v): %s = %q, want %q", name, plain, reader, got, c.want)
				}
			}

			if got, _, _ := callout.Split(c.body); got.Original != "Old.\n\nAfter: FT-1" {
				t.Errorf("%s: the original became %q", name, got.Original)
			}
		}
	}
}
