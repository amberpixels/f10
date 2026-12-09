package asks

import (
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

func TestDirOfNamesTheEdition(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(dirEnv, "")

	acme := edition.Of("acme")

	if got, want := DirOf(edition.Default), filepath.Join(home, ".claude", "f10", "inbox"); got != want {
		t.Errorf("f10's inbox = %s, want %s", got, want)
	}

	if got, want := DirOf(acme), filepath.Join(home, ".claude", "acme", "inbox"); got != want {
		t.Errorf("acme's inbox = %s, want %s", got, want)
	}

	// an inbox's events go to its own edition's ledger
	if got := editionOf(DirOf(acme)); got != acme {
		t.Errorf("acme's inbox is edition %s", got.Name())
	}

	if got := editionOf(t.TempDir()); got != edition.Process() {
		t.Errorf("an inbox elsewhere is edition %s, want the process's", got.Name())
	}

	t.Setenv(dirEnv, "/elsewhere")

	if got := DirOf(acme); got != "/elsewhere" {
		t.Errorf("acme's inbox under %s = %s, want the override", dirEnv, got)
	}
}
