package daemon

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ownbinary"
)

// A custom edition runs the release its manifest pins, so a restart would
// load the same one: the message names the pin. Not parallel: it sets the
// process edition.
func TestLockMessageNamesTheEditionsPin(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })

	edition.SetProcess(edition.Of("acme"))

	for _, place := range []ownbinary.Place{ownbinary.Session, ownbinary.Terminal} {
		got := lockMessage("0.100.0", "0.101.0", ownbinary.Own{Place: place, Kind: ownbinary.Plugin})
		for _, want := range []string{"the acme edition runs f10 0.100.0", "pin to 0.101.0", "edition build --manifest"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q has no %q", got, want)
			}
		}
	}
}

// Only a session that runs the plugin's own copy is helped by a restart. Any
// other copy is named by its path, with the command that updates it when one is
// known, and a caller nobody types at gets the two versions alone.
func TestLockMessageFitsThePlaceAndTheCopy(t *testing.T) {
	const (
		session = "restart this Claude Code session to load 0.117.0 (/exit, then claude --continue)"
		path    = "/home/me/go/bin/f10"
		pkg     = "github.com/amberpixels/f10/cli/cmd/f10"
	)

	checkout := ownbinary.Own{Kind: ownbinary.Checkout, Path: path, From: "/src/f10"}
	goInstall := ownbinary.Own{Kind: ownbinary.GoInstall, Path: path, From: pkg}
	unknown := ownbinary.Own{Path: path}
	plugin := ownbinary.Own{Kind: ownbinary.Plugin, Path: path}

	for name, c := range map[string]struct {
		place ownbinary.Place
		own   ownbinary.Own
		want  string
	}{
		"session":                 {ownbinary.Session, plugin, session},
		"session, another copy":   {ownbinary.Session, checkout, "once /src/f10 is at 0.117.0, run `just install` there"},
		"session, unknown copy":   {ownbinary.Session, unknown, "this copy has to be 0.117.0 too"},
		"terminal, checkout":      {ownbinary.Terminal, checkout, "once /src/f10 is at 0.117.0, run `just install` there"},
		"terminal, go install":    {ownbinary.Terminal, goInstall, "run `go install " + pkg + "@v0.117.0`"},
		"terminal, unknown":       {ownbinary.Terminal, unknown, "this copy has to be 0.117.0 too"},
		"terminal, plugin's copy": {ownbinary.Terminal, plugin, "this copy has to be 0.117.0 too"},
		"neither":                 {ownbinary.Elsewhere, checkout, "this f10 is 0.116.0 and the f10 daemon runs 0.117.0"},
	} {
		c.own.Place = c.place

		got := lockMessage("0.116.0", "0.117.0", c.own)
		if !strings.Contains(got, c.want) || !strings.Contains(got, "0.116.0") {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}

		if (c.want == session) != strings.Contains(got, "Claude Code") {
			t.Errorf("%s: %q", name, got)
		}

		if named := strings.Contains(got, path); named != (c.want != session && c.place != ownbinary.Elsewhere) {
			t.Errorf("%s: names the path = %v: %q", name, named, got)
		}

		if c.place == ownbinary.Elsewhere && strings.Contains(got, "`") {
			t.Errorf("%s: a command nobody can type: %q", name, got)
		}
	}
}

// A daemon whose API is newer names the same fix.
func TestAPIErrorNamesTheCopysFix(t *testing.T) {
	own := ownbinary.Own{Place: ownbinary.Terminal, Kind: ownbinary.Checkout, Path: "/go/bin/f10", From: "/src/f10"}

	got := apiError(Info{Version: "2.0.0", API: APIVersion + 1}, "1.0.0", own).Error()
	if !strings.Contains(got, "/go/bin/f10") || !strings.Contains(got, "once /src/f10 is at 2.0.0") {
		t.Errorf("%q", got)
	}
}
