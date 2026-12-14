package main

import (
	"strings"
	"testing"
)

// The load never fails: a flag a stale caller passes is noted in the text,
// which urfave would refuse, and -C names the checkout it prints.
func TestProjectLoadCommand(t *testing.T) {
	repo := paceRepo(t, "flows:\n  default: plan implement pr\n", "")

	out := runApp(t, "-C", repo, "project", "load", "--conventions", "plan").must(t)

	for _, want := range []string{
		"=== f10 project @ " + repo + " ===",
		"steps requested: plan",
		"note: ignoring unknown flag(s): --conventions - name the steps instead",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in:\n%s", want, out)
		}
	}

	if out := runApp(t, "-C", repo, "project", "load", "--overlays", "plan").must(t); !strings.HasPrefix(
		out,
		"=== f10 overlays @ ",
	) {
		t.Errorf("--overlays printed:\n%s", out)
	}

	if out := runApp(t, "project", "load", "--help").must(t); !strings.Contains(out, "project load [--overlays]") {
		t.Errorf("--help printed:\n%s", out)
	}
}
