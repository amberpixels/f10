package finish

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

var errOnlyAPerson = errors.New("only a person merges in this project")

// changed is every call a finish makes once it acts. A refusal or a preview
// makes none of them.
var changed = []string{"gh pr merge", "gh pr close", "git worktree remove", "git branch -D", "herdr workspace close"}

func assertUnchanged(t *testing.T, fx *finishFixture) {
	t.Helper()

	for _, never := range changed {
		if fx.f.Called(never) {
			t.Errorf("ran %q:\n%s", never, strings.Join(fx.f.Calls, "\n"))
		}
	}
}

// Where only a person merges, an open PR is refused before anything changes
// and before its checks are read.
func TestNoLandingRefusesAnOpenPR(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.NoLanding = errOnlyAPerson

	if _, err := fx.run(t); !errors.Is(err, errOnlyAPerson) {
		t.Fatalf("err = %v, want the landing refusal", err)
	}

	assertUnchanged(t, fx)

	if fx.f.Called(testkit.GhChecks) {
		t.Error("the checks were read for a finish that may not land")
	}
}

// A branch never pushed would land in the local default branch, which is a
// merge too.
func TestNoLandingRefusesABranchNeverPushed(t *testing.T) {
	fx := newFinishFixture(t)
	fx.noPull()
	fx.in.Method, fx.in.NoLanding = "squash", errOnlyAPerson

	if _, err := fx.run(t); !errors.Is(err, errOnlyAPerson) {
		t.Fatalf("err = %v, want the landing refusal", err)
	}

	assertUnchanged(t, fx)
}

// A PR a person merged on the forge is only cleaned up, so the refusal does
// not reach it.
func TestNoLandingCleansUpAMergedPR(t *testing.T) {
	fx := newFinishFixture(t)
	fx.f.Script(testkit.GhView, testkit.PrMerged)
	fx.in.NoLanding = errOnlyAPerson

	if out, err := fx.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if fx.f.Called("gh pr merge") || !fx.f.Called("git worktree remove "+fx.wt) {
		t.Errorf("merged, or did not clean up:\n%s", strings.Join(fx.f.Calls, "\n"))
	}
}

// --local leaves the PR open and a won't-do closes it unmerged: neither lands.
func TestNoLandingLetsThroughWhatLandsNothing(t *testing.T) {
	fx := newFinishFixture(t)
	fx.f.Script(testkit.GhView, prOpenBy("alice"))
	fx.f.Script(unpushed, "")
	fx.in.NoLanding, fx.in.Flags.LeaveOpen = errOnlyAPerson, true

	if out, err := fx.run(t); err != nil || fx.f.Called("gh pr merge") {
		t.Errorf("--local: err %v, calls %v\n%s", err, fx.f.Calls, out)
	}

	fx, _ = wontDoDuplicate(t)
	fx.plan(t, "# GH-1: the thing\n\nbody\n")
	fx.in.NoLanding = errOnlyAPerson

	if out, err := fx.run(t); err != nil || fx.f.Called("gh pr merge") || !fx.f.Called(closeAsDuplicate) {
		t.Errorf("won't-do: err %v, calls %v\n%s", err, fx.f.Calls, out)
	}
}

// A confirmed finish merges the head the person was shown, pinned to it.
func TestConfirmedHeadPinsTheMerge(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.ConfirmHead = "h3ad"
	fx.f.Script(checks9, headChecks(testGreen))
	fx.f.Script(pinnedMerge, "")

	if out, err := fx.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if !fx.f.Called(pinnedMerge) {
		t.Errorf("merge not pinned to the confirmed head:\n%s", strings.Join(fx.f.Calls, "\n"))
	}
}

// With the checks ignored the pin still holds, so the host refuses a head
// that moved, where an unconfirmed --ignore-checks merges whatever is there.
func TestConfirmedHeadPinsUnderIgnoreChecks(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.ConfirmHead, fx.in.Flags.IgnoreChecks = "h3ad", true
	fx.f.Script(pinnedMerge, "")

	if out, err := fx.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if fx.f.Called(testkit.GhChecks) || !fx.f.Called(pinnedMerge) {
		t.Errorf("read the checks, or merged unpinned:\n%s", strings.Join(fx.f.Calls, "\n"))
	}
}

// A head pushed since the person looked is refused, green or not.
func TestConfirmedHeadRefusesAMovedHead(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.ConfirmHead = "0ldh3ad"
	fx.f.Script(checks9, headChecks(testGreen))

	_, err := fx.run(t)

	var moved HeadMovedError
	if !errors.As(err, &moved) || moved.Confirmed != "0ldh3ad" || moved.Now != "h3ad" {
		t.Fatalf("err = %v, want the moved head", err)
	}

	assertUnchanged(t, fx)
}

// A confirmed finish never waits on running checks: a push during the wait
// would put a head nobody saw under the merge.
func TestConfirmedHeadRefusesAPendingHeadAtOnce(t *testing.T) {
	seam.Swap(t, &interactiveChecksWait, time.Hour)
	seam.Swap(t, &ChecksPoll, time.Hour)

	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.ConfirmHead = "h3ad"
	fx.f.Script(checks9, headChecks(testRunning))

	_, err := fx.run(t)

	var ce ChecksError
	if !errors.As(err, &ce) || !ce.Pending() || ce.Waited != 0 {
		t.Fatalf("err = %v, want the pending refusal with no wait", err)
	}

	assertUnchanged(t, fx)
}

// A confirmed finish of a branch never pushed refuses a tip that moved.
func TestConfirmedTipOfABranchNeverPushed(t *testing.T) {
	fx := newFinishFixture(t)
	fx.noPull()
	fx.in.Method, fx.in.ConfirmHead = "squash", "0ld"

	_, err := fx.run(t)

	var moved HeadMovedError
	if !errors.As(err, &moved) || moved.Now != "t1" {
		t.Fatalf("err = %v, want the moved tip", err)
	}

	assertUnchanged(t, fx)
}

// A preview reads what the finish would do, the head and its checks, red
// ones as data, and changes nothing.
func TestPreviewOfAnOpenPR(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.f.Script(checks9, headChecks(lintRed))

	p, err := preview(t.Context(), fx.in)
	if err != nil {
		t.Fatal(err)
	}

	if p.Does != DoesMerge || p.Head != "h3ad" || p.Checks.State != forge.Red || len(p.Checks.Failed) != 1 ||
		p.Number != 9 || len(p.Choices) != 0 {
		t.Errorf("preview = %+v", p)
	}

	assertUnchanged(t, fx)
}

// A pending head is data too, read once and never waited on.
func TestPreviewNeverWaits(t *testing.T) {
	seam.Swap(t, &interactiveChecksWait, time.Hour)
	seam.Swap(t, &ChecksPoll, time.Hour)

	fx := newFinishFixture(t)
	fx.openPR()
	fx.f.Script(checks9, headChecks(testRunning))

	p, err := preview(t.Context(), fx.in)
	if err != nil || p.Checks.State != forge.Pending {
		t.Errorf("preview = %+v, %v", p, err)
	}
}

// The questions a finish would ask come back as data, the parent's among
// them, and the parent is left as it was.
func TestPreviewListsTheChoices(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.f.Script(checks9, headChecks(testGreen))
	parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
	rec := &trackerRec{}
	rec.wire(&fx.in)

	p, err := preview(t.Context(), fx.in)
	if err != nil {
		t.Fatal(err)
	}

	if len(p.Choices) != 1 || !strings.Contains(p.Choices[0], "GH-5") {
		t.Errorf("choices = %q, want the parent question", p.Choices)
	}

	if len(rec.moves) > 0 {
		t.Errorf("a preview moved a task: %v", rec.moves)
	}

	assertUnchanged(t, fx)
}

// What a preview says for each finish that lands nothing or lands here.
func TestPreviewDoes(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(fx *finishFixture)
		does  string
		head  string
	}{
		{"a merged PR", func(fx *finishFixture) {
			fx.f.Script(testkit.GhView, testkit.PrMerged)
			fx.f.Script(testkit.GhRepo, testkit.AllowAll)
		}, DoesCleanup, ""},
		{"a branch never pushed", func(fx *finishFixture) {
			fx.noPull()
			fx.in.Method = "squash"
		}, DoesLandLocal, "t1"},
		{"a won't-do of a task never started", func(fx *finishFixture) {
			fx.f.Script(testkit.RefsLocal, "")
			fx.f.Script("git fetch origin", "")
			fx.f.Script(testkit.GhOpenAll, "[]")
			fx.in.Flags.WontDo = WontDoPlain
		}, DoesClose, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := newFinishFixture(t)
			c.setup(fx)

			p, err := preview(t.Context(), fx.in)
			if err != nil || p.Does != c.does || p.Head != c.head {
				t.Errorf("preview = %+v, %v", p, err)
			}

			assertUnchanged(t, fx)
		})
	}
}

// A refusal is the finish's own, so the dialog shows it in place of a
// confirm button. The landing refusal is one of them.
func TestPreviewReturnsTheFinishsRefusal(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.NoLanding = errOnlyAPerson

	if _, err := preview(t.Context(), fx.in); !errors.Is(err, errOnlyAPerson) {
		t.Errorf("err = %v, want the landing refusal", err)
	}
}

// A merge preview always names a head, because the confirmation sends it
// back. A head the host did not give is refused, since an empty value would
// confirm and pin nothing.
func TestPreviewRefusesAHeadItCannotName(t *testing.T) {
	fx := newFinishFixture(t)
	fx.openPR()
	fx.f.Script(checks9, testkit.NoChecks)

	_, err := preview(t.Context(), fx.in)
	if err == nil || !strings.Contains(err.Error(), "head commit of https://gh/pr/9 could not be read") {
		t.Fatalf("err = %v, want the unread head refused", err)
	}

	assertUnchanged(t, fx)
}
