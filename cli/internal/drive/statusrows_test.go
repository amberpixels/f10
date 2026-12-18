package drive

import (
	"context"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// A halt drive records reads back through the ledger's readers.
func TestHaltPayloadReadsBack(t *testing.T) {
	p := haltPayload(driveResult{Skill: "ship", Reason: "stalled"})

	e := ledger.MustEvent(ledger.TaskHalted, p)
	if e.Skill() != "ship" || e.Reason() != "stalled" {
		t.Errorf("halt %+v", p)
	}
}

// A halt names its batch and where the router finds the batch's record.
func TestHaltRecordsItsBatch(t *testing.T) {
	var got []ledger.Event

	in := &DriveInput{
		Root: "/root", Main: "/main", Now: time.Now, Rec: &drivestore.Record{Number: 7},
		Record: func(_ context.Context, _ string, e ledger.Event) { got = append(got, e) },
	}
	in.recordHalt(t.Context(), capRuns(1)[0], halted("GH-1", "ship", "red"))

	if len(got) != 1 {
		t.Fatalf("recorded %d rows", len(got))
	}

	p, err := ledger.Decode[*ledger.TaskHaltedPayload](got[0])
	if err != nil || p.GetBatch() != 7 || p.GetRoot() != "/root" || p.GetMain() != "/main" {
		t.Errorf("halt %+v, %v", p, err)
	}
}
