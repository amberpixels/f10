package drive

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A finish refused on a sign-off holds the task waiting with no budget,
// since no host poll ends this wait: days later it still waits, and finish
// is not run again until the sign-off is given. Its status row names the
// task and the person.
func TestDriveHoldsAFinishOnASignOff(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	owed := []finish.OwedSignOff{{Task: "GH-2", Who: "Ann"}}
	ran := 0

	in := &DriveInput{
		Now: func() time.Time { return now },
		Finish: func(context.Context, io.Writer, DriveFinish) error {
			ran++

			if len(owed) > 0 {
				return finish.SignOffError{Task: "GH-1", Owed: owed}
			}

			return nil
		},
		SignOffsOwed: func(context.Context, []string) []finish.OwedSignOff { return owed },
		Answers:      NewAnswerBook(),
	}
	in.Out = io.Discard

	run := &DriveRun{Task: DriveTask{Ref: testkit.Bundle12}, Phase: atRunning}

	if err := in.finishOrHold(t.Context(), run); err != nil || run.Phase != atWaiting || run.signWait == nil {
		t.Fatalf("finishOrHold = %v, phase %v, hold %+v; want held on the sign-off", err, run.Phase, run.signWait)
	}

	if !strings.Contains(run.signWait.note, "GH-2 (Ann)") {
		t.Errorf("the hold's note = %q, want the task and the person", run.signWait.note)
	}

	now = now.Add(72 * time.Hour)

	if err := in.finishOrHold(t.Context(), run); err != nil || run.Phase != atWaiting || ran != 1 {
		t.Fatalf("three days later = %v, phase %v, finish ran %d times; want still waiting, finish not rerun",
			err, run.Phase, ran)
	}

	owed = nil

	res, ok := endOf(in.finishOrHold(t.Context(), run))
	if !ok || res.Code != 0 || run.signWait != nil || ran != 2 {
		t.Errorf("after the sign-off = %+v, hold %+v, finish ran %d times; want finished", res, run.signWait, ran)
	}
}
