package ledger

import (
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func TestPathOfNamesTheEdition(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(PathEnv, "")
	t.Setenv(storage.UserDirEnv, "")

	if got, want := PathOf(edition.Default), filepath.Join(home, ".f10", "f10.db"); got != want {
		t.Errorf("f10's ledger = %s, want %s", got, want)
	}

	if got, want := PathOf(edition.Of("acme")), filepath.Join(home, ".f10", "acme.db"); got != want {
		t.Errorf("acme's ledger = %s, want %s", got, want)
	}

	t.Setenv(PathEnv, "/elsewhere/x.db")

	if got := PathOf(edition.Of("acme")); got != "/elsewhere/x.db" {
		t.Errorf("acme's ledger under %s = %s, want the override", PathEnv, got)
	}
}

// f10.db keeps the spool it had before editions, so a pending one still
// replays. Another database spools beside it under its own name.
func TestSpoolIsNamedForItsDatabase(t *testing.T) {
	t.Parallel()

	if got := spoolPath("/u/.f10/f10.db"); got != "/u/.f10/ledger.spool" {
		t.Errorf("f10.db spools to %s", got)
	}

	if got := spoolPath("/u/.f10/acme.db"); got != "/u/.f10/acme.db.spool" {
		t.Errorf("acme.db spools to %s", got)
	}

	// an edition named ledger never takes f10's spool
	if got := spoolPath("/u/.f10/ledger.db"); got == spoolPath("/u/.f10/f10.db") {
		t.Errorf("ledger.db spools to f10's %s", got)
	}
}

// Two editions' ledgers share a dir: replaying f10's never takes acme's rows.
func TestEditionsNeverReplayEachOthersRows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(PathEnv, "")
	t.Setenv(storage.UserDirEnv, "")

	acme := edition.Of("acme")

	RecordAs(acme, Event{Session: "a1", Kind: RunStarted, Source: Observed})
	RecordAs(edition.Default, Event{Session: "f1", Kind: RunStarted, Source: Observed})

	if err := SyncAt(t.Context(), PathOf(edition.Default)); err != nil {
		t.Fatal(err)
	}

	if got := list(t, PathOf(edition.Default), Filter{Session: "a1"}); len(got) != 0 {
		t.Errorf("f10.db took acme's rows: %+v", got)
	}

	if got := list(t, PathOf(edition.Default), Filter{Session: "f1"}); len(got) != 1 {
		t.Errorf("f10.db holds %d of its own rows, want 1", len(got))
	}

	if err := SyncAt(t.Context(), PathOf(acme)); err != nil {
		t.Fatal(err)
	}

	if got := list(t, PathOf(acme), Filter{Session: "a1"}); len(got) != 1 {
		t.Errorf("acme.db holds %d of its rows, want 1", len(got))
	}
}
