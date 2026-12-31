package finish_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A tracker with no finished status can close no parent and states none
// closed, so the janitor leaves its parents alone instead of naming the same
// one on every pass. With a status declared it closes the parent and is done.
func TestJanitorNeedsAFinishedStatus(t *testing.T) {
	for status, want := range map[string]string{"": "", ", status: {finished: Done}": "DM-5 marked finished"} {
		repo := testkit.TracedRepo(t, "main", "on")
		testkit.Git(t, repo, "remote", "remove", "origin") // no host to ask for requests

		write := func(path, text string, mode os.FileMode) {
			t.Helper()

			if err := os.WriteFile(filepath.Join(repo, ".f10", path), []byte(text), mode); err != nil {
				t.Fatal(err)
			}
		}

		write("instructions/project.md", "---\ntracker: {kind: notion, id: DM-###"+status+"}\n---\n", 0o600)
		write("driver", `#!/bin/sh
case "$1" in
children) echo '[{"id":"DM-1","title":"one","state":"closed"}]' ;;
read) echo '# Parent' ;;
update) ;;
*) exit 3 ;;
esac
`, 0o700)

		row := ledger.MustEvent(ledger.ParentDelivered, &ledger.ParentDeliveredPayload{Parent: "DM-5"})
		place := ledger.Where(t.Context(), repo)
		row.At, row.Task, row.Project, row.Checkout = time.Now(), "DM-5", place.Project, place.Checkout
		row.ProjectLocal = place.ProjectLocal
		ledger.Record(t.Context(), row)

		tg, err := target.At(t.Context(), repo, false, "janitor")
		if err != nil {
			t.Fatal(err)
		}

		pass := finish.JanitorFor(tg).Parents

		got := strings.Join(pass(t.Context(), false), "\n")
		if !strings.Contains(got, want) || (want == "" && got != "") {
			t.Errorf("status %q: %q, want %q", status, got, want)
		}

		if again := pass(t.Context(), false); len(again) != 0 {
			t.Errorf("status %q: a second pass said %q", status, again)
		}
	}
}
