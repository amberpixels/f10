package regression

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
)

// minute is a fixed time n minutes into the fixture's history.
func minute(n int) time.Time {
	return time.Date(2026, 1, 1, 0, n, 0, 0, time.UTC)
}

// commitAt is commit with its dates set, since Backfill picks its base by time.
func (f fixture) commitAt(n int, msg, content string) string {
	f.t.Helper()

	if err := os.WriteFile(filepath.Join(f.dir, "calc.go"), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}

	f.git("add", "-A")

	when := minute(n).Format(time.RFC3339)
	cmd := exec.CommandContext(f.t.Context(), "git", "commit", "-q", "-m", msg)
	cmd.Dir = f.dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when)

	if out, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("git commit: %v\n%s", err, out)
	}

	return f.git("rev-parse", "HEAD")
}

// oldRow is FT-414's fault as a row from before the pattern and the reason
// existed: the faulty line landed at minute 1 and was numbered there.
func oldRow(f fixture) *ledger.RegressionFoundPayload {
	f.commitAt(0, "init", good)
	sha := f.commitAt(1, "change Last\n\nTask: FT-414", bad)

	return &ledger.RegressionFoundPayload{
		OriginTask: "FT-414", Origin: OriginTask, Commit: sha, Lines: []string{"calc.go:3-3"},
		FoundBy: "blame", Confidence: "likely", Class: Unreviewed, Repro: "full",
	}
}

func (f fixture) backfill(old *ledger.RegressionFoundPayload, cut int, stated string) *ledger.RegressionFoundPayload {
	return Backfill(f.t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT",
		FaultType: "checking", FaultQualifier: "missing", FaultTrigger: "logic-flow",
		Question: "What does Last return for n?\nsecond line", UnreviewedReason: stated,
		Flow: func(context.Context, string) (FlowFacts, bool) {
			return FlowFacts{Ran: true, Entries: []string{"implement", "pr"}}, true
		},
	}, old, minute(cut))
}

// A backfilled row is the old one with the pattern added, and the reason
// the evidence gives when the lines are placed again.
func TestBackfillCopiesTheRowAndAddsThePattern(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	old := oldRow(f)
	got := f.backfill(old, 2, "")

	if got.GetOriginTask() != "FT-414" || got.GetCommit() != old.GetCommit() || got.GetClass() != Unreviewed ||
		got.GetConfidence() != "likely" || got.GetRepro() != "full" || got.GetLines()[0] != "calc.go:3-3" {
		t.Errorf("the row was not copied: %+v", got)
	}

	if got.GetFaultType() != "checking" || got.GetFaultQualifier() != "missing" ||
		got.GetFaultTrigger() != "logic-flow" || got.GetReviewerQuestion() != "What does Last return for n?" {
		t.Errorf("pattern %+v", got)
	}

	if got.GetUnreviewedReason() != NoReviewStep || got.GetNote() != BriefNote || !Backfilled(got) {
		t.Errorf("reason %q note %q", got.GetUnreviewedReason(), got.GetNote())
	}

	if old.GetFaultType() != "" || Backfilled(old) {
		t.Errorf("the old row changed: %+v", old)
	}
}

// The lines were numbered where the bug's worktree was cut, so a commit
// between the cut and the row must not move them; a base whose line history
// lacks the commit gives no reason from the evidence.
func TestBackfillPlacesTheLinesAtTheWorktreesCut(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	old := oldRow(f)
	f.commitAt(3, "add a comment", "package calc\n\n// Last is the last index.\nfunc Last(n int) int { return n }\n")

	if got := f.backfill(old, 2, ""); got.GetUnreviewedReason() != NoReviewStep || got.GetNote() != BriefNote {
		t.Errorf("at the cut: reason %q note %q", got.GetUnreviewedReason(), got.GetNote())
	}

	got := f.backfill(old, 4, "")
	if got.GetUnreviewedReason() != "" || got.GetNote() != unplacedNote+"; "+BriefNote {
		t.Errorf("at the row's time: reason %q note %q", got.GetUnreviewedReason(), got.GetNote())
	}

	stated := f.backfill(old, 4, NoFlow)
	if stated.GetUnreviewedReason() != NoFlow ||
		stated.GetNote() != unplacedNote+"; "+StatedNote+"; "+BriefNote {
		t.Errorf("stated: reason %q note %q", stated.GetUnreviewedReason(), stated.GetNote())
	}
}

// A second run that reads another class means the base guess is off: the
// stored class stays, and the evidence gives no reason.
func TestBackfillKeepsTheStoredClass(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	old := oldRow(f)
	f.roundOn("FT-414", old.GetCommit(), 0)

	got := f.backfill(old, 2, "")
	if got.GetClass() != Unreviewed || got.GetUnreviewedReason() != "" || got.GetNote() != unplacedNote+"; "+BriefNote {
		t.Errorf("class %q reason %q note %q", got.GetClass(), got.GetUnreviewedReason(), got.GetNote())
	}
}

// Only an unreviewed row takes a reason, and an old note is kept.
func TestBackfillOfAnotherClassTakesThePatternOnly(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	old := oldRow(f)
	old.Class, old.Note = Missed, "cannot read calc.go:9-9 at HEAD"

	got := f.backfill(old, 2, NoFlow)
	if got.GetClass() != Missed || got.GetUnreviewedReason() != "" || got.GetFaultType() != "checking" ||
		got.GetNote() != "cannot read calc.go:9-9 at HEAD; "+BriefNote {
		t.Errorf("row %+v", got)
	}
}

// A later commit that edits the faulty line is the one plain blame names,
// and the base is still the true one: the line's history holds the commit.
func TestBackfillAcceptsABaseWhoseLinesWereEditedAgain(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	old := oldRow(f)
	f.commitAt(2, "note the bound", "package calc\n\nfunc Last(n int) int { return n } // last index\n")

	if got := f.backfill(old, 3, ""); got.GetUnreviewedReason() != NoReviewStep || got.GetNote() != BriefNote {
		t.Errorf("reason %q note %q", got.GetUnreviewedReason(), got.GetNote())
	}
}
