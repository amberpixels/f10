package drive

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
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

// A halt the run reported itself writes no ledger row, so the drive shows
// and notifies it when it happens. A batch the user stopped is no halt.
func TestARowlessHaltIsToldByTheDrive(t *testing.T) {
	t.Setenv(daemon.NumberFileEnv, filepath.Join(t.TempDir(), "n"))

	var told []asknotify.Event

	in := &DriveInput{
		Root: "/root", Main: "/main", Now: time.Now, Out: io.Discard, InboxDir: t.TempDir(),
		Rec: &drivestore.Record{Number: 7},
		Tell: func(_ context.Context, ev asknotify.Event) error {
			told = append(told, ev)

			return nil
		},
	}

	res := halted("GH-1", "ship", "verify stayed red")
	res.fromRun = true
	in.tellHalt(t.Context(), capRuns(1)[0], res)

	want := asknotify.Event{Task: "GH-1", What: asknotify.Halted, Text: "verify stayed red"}
	if len(told) != 1 || told[0] != want {
		t.Fatalf("told %+v, want %+v", told, want)
	}

	name := asks.ProjectHash("/root") + ".7.halt.GH-1"
	if text, err := os.ReadFile(filepath.Join(asks.NoticesDir(in.InboxDir), name)); err != nil ||
		string(text) != "GH-1 halted\n" {
		t.Errorf("notice %q, %v", text, err)
	}

	in.tellHalt(t.Context(), capRuns(1)[0], driveResult{Row: rowCancelled, Code: 5, Drives: true})

	if len(told) != 1 {
		t.Errorf("a stopped task notified: %+v", told)
	}
}
