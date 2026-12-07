package config

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/runplan"
)

// An entry rewritten for a checkout with no origin keeps its pace dials on
// its line, since ship passes a step only the dials printed after its entry.
func TestWriteFlowEntriesShowsDialsOnAReplacedEntry(t *testing.T) {
	v := runplan.FlowView{
		Flows: []runplan.FlowRow{{Name: "default", Resolved: &facts.Resolved{Entries: []facts.ResolvedEntry{
			{Entry: "commit", Declared: "pr", Step: "commit", Replaces: "pr (no origin remote)"},
			{
				Entry:    "review:local",
				Declared: "review:host",
				Step:     "review",
				Replaces: "review:host (no origin remote)",
				Dials:    []facts.Dial{{Name: "depth", Value: "light", Origin: "pace ultra (built-in)"}},
			},
		}}}},
	}

	var b strings.Builder
	if err := writeFlowEntries(&b, v); err != nil {
		t.Fatal(err)
	}

	out := b.String()
	for _, want := range []string{
		"commit        in place of pr (no origin remote)\n",
		"review:local  in place of review:host (no origin remote); depth light (pace ultra (built-in))\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
