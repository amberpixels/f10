package workbook

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// The tools a command line part runs. Only the binary's commands and the
// plugin's scripts are checked against what exists. Git and the host's CLI
// are the user's.
const (
	ToolCLI    = "cli"    // the f10 binary, under the edition's name
	ToolScript = "script" // a script under the plugin's bin/
	ToolShell  = "shell"  // anything else, written as is
)

// A Part is one command inside a line.
type Part struct {
	Tool  string   `json:"tool"`
	Path  []string `json:"path"`            // the command path, or the script's name, or the shell text
	Flags []Flag   `json:"flags,omitempty"` // CLI only
	Args  []string `json:"args,omitempty"`
	// Capture names the shell variable the part's output goes into:
	// trailers="$(f10 trace trailers ...)".
	Capture string `json:"capture,omitempty"`
}

// A Flag is a CLI flag and its value, "" for a bool.
type Flag struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

// A Line is one Bash call: parts joined by their separators.
type Line struct {
	Parts []Part   `json:"parts"`
	Seps  []string `json:"seps,omitempty"` // between parts, a semicolon or a double ampersand
}

// cli is a binary command: cli("task", "create").
func cli(path ...string) Part { return Part{Tool: ToolCLI, Path: path} }

// script is a plugin script with its arguments.
func script(name string, args ...string) Part {
	return Part{Tool: ToolScript, Path: []string{name}, Args: args}
}

// shell is a command the binary does not own, such as git.
func shell(text string) Part { return Part{Tool: ToolShell, Path: []string{text}} }

// F adds a flag with a value. A bool flag passes "".
func (p Part) F(name, value string) Part {
	p.Flags = append(p.Flags, Flag{Name: name, Value: value})
	return p
}

// A adds positional arguments.
func (p Part) A(args ...string) Part {
	p.Args = append(p.Args, args...)
	return p
}

// line is one part alone.
func line(p Part) Line { return Line{Parts: []Part{p}} }

// then joins parts with a semicolon, so each runs whatever the last returned.
func then(parts ...Part) Line { return joined("; ", parts) }

// and joins parts with " && ", so a failure stops the rest.
func and(parts ...Part) Line { return joined(" && ", parts) }

func joined(sep string, parts []Part) Line {
	l := Line{Parts: parts}
	for range max(len(parts)-1, 0) {
		l.Seps = append(l.Seps, sep)
	}

	return l
}

// Render writes the line under the edition's CLI name.
func (l Line) Render(e edition.Edition) string {
	var b strings.Builder

	for i, p := range l.Parts {
		if i > 0 {
			b.WriteString(l.Seps[i-1])
		}

		b.WriteString(p.Render(e))
	}

	return b.String()
}

// Render writes one part.
func (p Part) Render(e edition.Edition) string {
	var words []string

	switch p.Tool {
	case ToolCLI:
		words = append([]string{e.CLI()}, p.Path...)
	case ToolScript:
		// written by the source's file name, which a build renames
		words = []string{edition.BinName(p.Path[0], e.Name())}
	default:
		return p.Path[0]
	}

	// positional arguments first, as the docs write a command
	words = append(words, p.Args...)

	for _, f := range p.Flags {
		words = append(words, dashes(f.Name)+f.Name)
		if f.Value != "" {
			words = append(words, quoted(f.Value))
		}
	}

	out := strings.Join(words, " ")
	if p.Capture != "" {
		return p.Capture + `="$(` + out + `)"`
	}

	return out
}

// dashes is the prefix a flag is written with: -m for a one-letter alias.
func dashes(name string) string {
	if len(name) == 1 {
		return "-"
	}

	return "--"
}

// quoted wraps a value holding a space in double quotes, so the line runs as
// written. A placeholder (<...>) or a value already quoted stays as is.
func quoted(v string) string {
	if !strings.Contains(v, " ") || strings.ContainsAny(v[:1], "<'\"") {
		return v
	}

	return `"` + v + `"`
}
