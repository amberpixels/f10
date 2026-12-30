// Package ownbinary tells where this process runs and which copy of the binary
// it is, so a message about an old copy says how to update that one.
package ownbinary

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Place is where the process was started from.
type Place int

const (
	Elsewhere Place = iota // the daemon's child, a cron job: nobody to type a command
	Session                // a Claude Code session
	Terminal               // a person's terminal
)

// A Kind is how a copy of the binary got to where it is.
type Kind int

const (
	Unknown   Kind = iota
	Plugin         // the plugin's shim fetched or built it
	Checkout       // built from a checkout that is still there
	GoInstall      // `go install <package>@<version>`
)

// Own is this process's copy of the binary and where it runs.
type Own struct {
	Place Place
	Kind  Kind
	Path  string // the executable
	From  string // the checkout, or the package `go install` takes
}

// InSession reports a process a Claude Code session started.
func InSession(getenv func(string) string) bool { return getenv("CLAUDECODE") == "1" }

// Inputs is what Tell reads, so a test hands it a place of its own.
type Inputs struct {
	Getenv   func(string) string
	Home     string
	Exe      string
	Source   string // this package's source file, as the compiler recorded it
	Build    *debug.BuildInfo
	Terminal bool
}

// Here is this process.
func Here() Own {
	in := Inputs{
		Getenv:   os.Getenv,
		Terminal: ui.StdinTerminal() || ui.IsTerminal(os.Stdout) || ui.IsTerminal(os.Stderr),
	}
	in.Home, _ = os.UserHomeDir()
	in.Exe, _ = os.Executable()
	in.Build, _ = debug.ReadBuildInfo()
	_, in.Source, _, _ = runtime.Caller(0)

	return Tell(in)
}

// Tell settles the place and the copy in describes.
func Tell(in Inputs) Own {
	own := Own{Path: in.Exe}

	switch {
	case InSession(in.Getenv):
		own.Place = Session
	case in.Terminal:
		own.Place = Terminal
	}

	switch dir := checkoutOf(in.Source); {
	case in.Exe == "":
	case fromShim(in):
		own.Kind = Plugin
	case dir != "":
		own.Kind, own.From = Checkout, dir
	case in.Build != nil && in.Build.Path != "" && released(in.Build.Main.Version):
		own.Kind, own.From = GoInstall, in.Build.Path
	}

	return own
}

// Update is what brings this copy to version, "" when no command is known.
func (o Own) Update(version string) string {
	switch o.Kind {
	case Checkout:
		return "once " + o.From + " is at " + version + ", run `just install` there"
	case GoInstall:
		return "run `go install " + o.From + "@v" + strings.TrimPrefix(version, "v") + "`"
	case Unknown, Plugin:
	}

	return ""
}

// fromShim reports the binary the plugin's bin/ shim runs: one in its cache, or
// the one F10_SHIM_BIN pins.
func fromShim(in Inputs) bool {
	exe := resolved(in.Exe)
	if pin := in.Getenv("F10_SHIM_BIN"); pin != "" && resolved(pin) == exe {
		return true
	}

	cache := cmp.Or(in.Getenv("F10_BIN_DIR"), filepath.Join(in.Home, ".claude", edition.Process().Name(), "bin"))

	return resolved(filepath.Dir(exe)) == resolved(cache)
}

// checkoutOf is the root of the f10 checkout source was compiled from, "" when
// it is gone or the build trimmed its paths, as a release's does.
func checkoutOf(source string) string {
	if !filepath.IsAbs(source) {
		return ""
	}

	root := filepath.Join(filepath.Dir(source), "..", "..", "..")
	if fsx.Exists(filepath.Join(root, "justfile")) && fsx.Exists(filepath.Join(root, "cli", "go.mod")) {
		return root
	}

	return ""
}

// released reports a version `go install <package>@<version>` recorded.
func released(version string) bool { return version != "" && version != "(devel)" }

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
