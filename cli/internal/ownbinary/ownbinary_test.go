package ownbinary_test

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ownbinary"
)

const pkg = "github.com/amberpixels/f10/cli/cmd/f10"

func touch(t *testing.T, path string) string {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestTellTheCopy(t *testing.T) {
	t.Parallel()

	home, checkout := t.TempDir(), t.TempDir()
	touch(t, filepath.Join(checkout, "justfile"))
	touch(t, filepath.Join(checkout, "cli", "go.mod"))

	source := touch(t, filepath.Join(checkout, "cli", "internal", "ownbinary", "ownbinary.go"))
	gobin := touch(t, filepath.Join(home, "go", "bin", "f10"))
	cached := touch(t, filepath.Join(home, ".claude", "f10", "bin", "f10-0.116.0"))
	trimmed := "github.com/amberpixels/f10/cli/internal/ownbinary/ownbinary.go"

	built := func(version string) *debug.BuildInfo {
		return &debug.BuildInfo{Path: pkg, Main: debug.Module{Version: version}}
	}

	for name, c := range map[string]struct {
		in   ownbinary.Inputs
		env  map[string]string
		kind ownbinary.Kind
		from string
		fix  string
	}{
		"the shim's cache": {
			in:   ownbinary.Inputs{Exe: cached, Source: source, Build: built("(devel)")},
			kind: ownbinary.Plugin,
		},
		"the shim's cache, moved": {
			in:   ownbinary.Inputs{Exe: gobin, Source: trimmed, Build: built("(devel)")},
			env:  map[string]string{"F10_BIN_DIR": filepath.Dir(gobin)},
			kind: ownbinary.Plugin,
		},
		"the pinned binary": {
			in:   ownbinary.Inputs{Exe: gobin, Source: source, Build: built("(devel)")},
			env:  map[string]string{"F10_SHIM_BIN": gobin},
			kind: ownbinary.Plugin,
		},
		"a checkout's build": {
			in:   ownbinary.Inputs{Exe: gobin, Source: source, Build: built("(devel)")},
			kind: ownbinary.Checkout, from: checkout,
			fix: "once " + checkout + " is at 0.117.0, run `just install` there",
		},
		"a checkout since removed": {
			in: ownbinary.Inputs{Exe: gobin, Source: "/gone/cli/internal/ownbinary/ownbinary.go", Build: built("(devel)")},
		},
		"go install": {
			in: ownbinary.Inputs{
				Exe: gobin, Build: built("v0.116.0"),
				Source: home + "/go/pkg/mod/github.com/amberpixels/f10/cli@v0.116.0/internal/ownbinary/ownbinary.go",
			},
			kind: ownbinary.GoInstall, from: pkg,
			fix: "run `go install " + pkg + "@v0.117.0`",
		},
		"a release binary put by hand": {in: ownbinary.Inputs{Exe: gobin, Source: trimmed, Build: built("(devel)")}},
		"no build info":                {in: ownbinary.Inputs{Exe: gobin, Source: trimmed}},
	} {
		c.in.Home, c.in.Getenv = home, func(k string) string { return c.env[k] }

		own := ownbinary.Tell(c.in)
		if own.Kind != c.kind || own.From != c.from || own.Path != c.in.Exe {
			t.Errorf("%s: %+v, want kind %d from %q", name, own, c.kind, c.from)
		}

		if got := own.Update("0.117.0"); got != c.fix {
			t.Errorf("%s: fix %q, want %q", name, got, c.fix)
		}
	}
}

func TestTellThePlace(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		session  string
		terminal bool
		want     ownbinary.Place
	}{
		"a session":                {"1", false, ownbinary.Session},
		"a session's terminal":     {"1", true, ownbinary.Session},
		"a terminal":               {"", true, ownbinary.Terminal},
		"neither, as from f10 web": {"", false, ownbinary.Elsewhere},
	} {
		own := ownbinary.Tell(ownbinary.Inputs{
			Getenv:   func(k string) string { return map[string]string{"CLAUDECODE": c.session}[k] },
			Terminal: c.terminal,
		})
		if own.Place != c.want {
			t.Errorf("%s: place %d, want %d", name, own.Place, c.want)
		}
	}
}
