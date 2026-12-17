package drive

import (
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// FT-826: in GH-1@GH-2, GH-2 merged and its branch went while GH-1 waited on
// an ask, and finish cleared GH-1's record. The resumed batch reopens GH-1
// on its own branch, GH-2 being finished, and runs to the end.
func TestDriveResumesAfterATypedBaseLanded(t *testing.T) {
	fx, _ := inboxFixture(t, "GH-2", "GH-1@GH-2", "judge")
	fx.task("GH-2", tasksource.TaskInfo{Body: "base", Stated: true, Closed: true}, "")
	fx.resumedOnAsk(t)

	a, _, _ := asks.Raise(fx.in.InboxDir, asks.Ask{
		Task: "GH-1", Root: fx.in.Root, Drive: 1,
		Worktree: "/code/repo.GH-1", Text: "1. Rethink: [proceed | stop]",
	}, time.Now())
	if _, err := asks.Claim(fx.in.InboxDir, a.Key(), asks.ByPane, "proceed", true, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	out := fx.out.String()
	for _, want := range []string{"GH-1:    done: judge", "--after GH-2 is finished"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
