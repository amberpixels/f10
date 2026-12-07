package hostops_test

import (
	"errors"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Start and finish take a local host where there is no origin, so a branch
// lands here. A remote whose CLI is unknown still refuses. So does every
// other command, because it keeps HostOf.
func TestLandingHostOf(t *testing.T) {
	at := func(remote, cli, evidence string) *target.Target {
		return &target.Target{
			Dir:       t.TempDir(),
			Effective: &facts.Effective{},
			Probes:    &probe.Probes{RemoteURL: remote, CLI: probe.Signal{Value: cli, Evidence: evidence}},
		}
	}

	if h, err := hostops.LandingHostOf(
		at("git@github.com:o/r.git", "gh", ""),
	); err != nil || h.Local ||
		h.Name != "gh" {
		t.Errorf("with origin: %+v, %v", h, err)
	}

	noOrigin := at("", "none", "no origin remote")

	h, err := hostops.LandingHostOf(noOrigin)
	if err != nil || !h.Local {
		t.Fatalf("no origin: %+v, %v", h, err)
	}

	if _, err := hostops.HostOf(noOrigin); err == nil {
		t.Error("HostOf took a checkout with no origin")
	}

	if _, err := hostops.LandingHostOf(at("git@x.io:o/r.git", "unknown", "neither")); err == nil {
		t.Error("an unknown CLI on a real remote read as local")
	}

	if _, err := hostops.LandingHostOf(at("/srv/repo.git", "none", "local path remote")); err == nil {
		t.Error("a local-path remote read as no origin")
	}
}

// A local host runs no CLI: every request reads as not found, and an
// undeclared merge method is squash.
func TestLocalHostAnswersNotFound(t *testing.T) {
	f := testkit.NewFakes(t)

	h := hostops.NewHost("", t.TempDir())
	h.Local = true

	if _, err := h.BranchPR(t.Context(), "GH-1"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("BranchPR = %v, want not found", err)
	}

	if m, note, err := h.MergeMethod(t.Context(), ""); err != nil || m != "--squash" || note == "" {
		t.Errorf("MergeMethod = %q, %q, %v", m, note, err)
	}

	if len(f.Calls) > 0 {
		t.Errorf("a local host ran %q", f.Calls)
	}
}
