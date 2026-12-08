package drive

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A pass watches every edition's sessions: a run in acme's dir that names no
// edition is acme's, and its background marks are read from the dir it was
// read from, whatever edition its file names.
func TestWatchReadsEveryEditionsRuns(t *testing.T) {
	f10Dir, acmeDir := t.TempDir(), t.TempDir()
	acme := edition.Of("acme")
	now := time.Now()

	for dir, sid := range map[string]string{f10Dir: "f", acmeDir: "a"} {
		r := state.Fresh(sid)
		r.Root, r.Edition = "/code/"+sid, ""

		if err := r.Save(t.Context(), dir, now); err != nil {
			t.Fatal(err)
		}
	}

	in := WatchInput{
		StateDirs: []state.EditionDir{{Dir: f10Dir, Edition: edition.Default}, {Dir: acmeDir, Edition: acme}},
		TTL:       time.Hour, Now: func() time.Time { return now },
	}

	runs, dirs, err := in.liveRuns()
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, r := range runs {
		got[r.Session] = WatchedTask{Run: r}.Edition().Name()
	}

	if len(got) != 2 || got["f"] != "f10" || got["a"] != "acme" {
		t.Fatalf("runs by edition = %v, want f as f10 and a as acme", got)
	}

	for _, r := range runs {
		if want := map[string]string{"f": f10Dir, "a": acmeDir}[r.Session]; dirs[r] != want {
			t.Errorf("%s's dir = %s, want %s", r.Session, dirs[r], want)
		}
	}
}

// A report on an acme session's task goes to acme's ledger, not the pass's.
func TestWatchReportsGoToTheTasksLedger(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(ledger.PathEnv, "")
	t.Setenv(storage.UserDirEnv, "")

	acme := edition.Of("acme")

	var told []watchReport

	in := WatchInput{Out: &collected{}, Record: func(r watchReport) { told = append(told, r) }}
	task := WatchedTask{ID: "FT-1", Run: &state.Run{Session: "a", Edition: "acme"}}
	in.tell(map[string]watchReport{}, task, watchNow, &watchReport{Kind: watchStopped, Key: "s"})

	if len(told) != 1 || told[0].Edition != acme {
		t.Fatalf("told = %+v, want one report in acme", told)
	}

	LedgerReports(t.Context(), t.TempDir())(told[0])

	for _, e := range []edition.Edition{edition.Default, acme} {
		if err := ledger.SyncAt(t.Context(), ledger.PathOf(e)); err != nil {
			t.Fatal(err)
		}
	}

	events, err := ledger.ReadEvents(t.Context(), ledger.PathOf(acme), ledger.Filter{Kind: ledger.WatchReported})
	if err != nil || len(events) != 1 {
		t.Errorf("acme's ledger holds %d reports (%v), want 1", len(events), err)
	}

	reported := ledger.Filter{Kind: ledger.WatchReported}
	f10Events, _ := ledger.ReadEvents(t.Context(), ledger.PathOf(edition.Default), reported)
	if len(f10Events) != 0 {
		t.Errorf("f10's ledger holds %d reports, want none", len(f10Events))
	}
}
