// Package projectload prints the project load: what a run reads about a repo
// before any step.
package projectload

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/target"
)

// The load only concatenates and probes. Absence is a result, so it never
// fails.

// OverlaysFlag prints the steps' overlays alone.
const OverlaysFlag = "--overlays"

// Args is the load's command line as it reads it.
type Args struct {
	Steps []string
	// Overlays prints the steps' overlays alone, for a step that reads
	// another checkout's (standup, per project).
	Overlays bool
	// Ignored are flags a stale caller passed. A flag is never a step name,
	// so each is noted and dropped.
	Ignored []string
}

func ParseArgs(args []string) Args {
	var a Args

	for _, arg := range args {
		switch {
		case arg == OverlaysFlag:
			a.Overlays = true
		case strings.HasPrefix(arg, "-"):
			a.Ignored = append(a.Ignored, arg)
		case arg != "":
			a.Steps = append(a.Steps, arg)
		}
	}

	return a
}

// Render is the load for the checkout cwd is in. Loading is anchored to the
// checkout root, so a run from a subdirectory prints what one from the top
// does.
func Render(ctx context.Context, cwd string, a Args) string {
	if a.Overlays {
		lay := layout.Locate(ctx, cwd)
		l := load{ctx: ctx, cwd: cwd, lay: lay, steps: a.Steps, layers: lay.ProjectLayers()}

		return l.overlaysOnly()
	}

	// resolved once, as `config` resolves it: facts declared wrong are shown, never refused
	t, err := target.At(ctx, cwd, false, "config")
	if err != nil {
		return "note: the project load could not be resolved: " + err.Error() + "\n"
	}

	lay := t.Layout
	l := load{ctx: ctx, cwd: cwd, lay: lay, t: t, steps: a.Steps, layers: lay.ProjectLayers()}

	// only a layer with a project.md to print: an edition that bakes no file prints nothing
	if len(lay.Layers) > len(l.layers) && fsx.IsFile(filepath.Join(lay.Layers[0].Dir, "project.md")) {
		l.edition = lay.Layers[0].Dir
	}

	l.header(a.Ignored)
	l.instructions()
	l.resolved()
	l.signals()
	l.line("=== end f10 project (nothing was fetched, written, or created) ===")

	return l.b.String()
}

type load struct {
	ctx     context.Context //nolint:containedctx // one render, never stored past it
	cwd     string
	lay     *layout.Layout
	t       *target.Target // nil for the overlays alone, which read no facts
	steps   []string
	layers  []layout.Layer // the project's own, main's before the worktree's
	edition string         // the edition's baked instructions dir, "" for none
	b       strings.Builder
}

func (l *load) line(format string, args ...any) {
	fmt.Fprintf(&l.b, format+"\n", args...)
}

// file prints a file as it is, then a newline.
func (l *load) file(path string) {
	data, _ := os.ReadFile(path)
	l.b.Write(data)
	l.b.WriteByte('\n')
}

func (l *load) overlaysOnly() string {
	l.line("=== f10 overlays @ %s (%s) ===", l.lay.CheckoutRoot, l.lay.Source)

	WriteOverlays(&l.b, l.layers, l.steps, true)

	var absent []string

	for _, s := range l.steps {
		if !l.supplied(s + ".md") {
			absent = append(absent, s+".md")
		}
	}

	l.line("absent: %s", orNone(absent))
	l.line("=== end f10 overlays ===")

	return l.b.String()
}

func (l *load) header(ignored []string) {
	storage := l.lay.StorageRoot.Path()

	l.line("=== f10 project @ %s ===", l.cwd)
	l.line("checkout root: %s", l.lay.CheckoutRoot)

	if len(l.steps) > 0 {
		l.line("steps requested: %s", strings.Join(l.steps, " "))
	} else {
		l.line("steps requested: none - facts only, no overlays")
	}

	if len(ignored) > 0 {
		l.line("note: ignoring unknown flag(s): %s - name the steps instead", strings.Join(ignored, " "))
	}

	l.line("instructions source: %s", l.lay.Source)

	if len(l.layers) > 0 {
		var files []string
		for _, layer := range l.layers {
			files = append(files, layer.Label+": "+orNone(mdFiles(layer.Dir)))
		}

		l.line("instructions files: %s", strings.Join(files, " | "))
	}

	l.line("storage root: %s  (plans -> %s/plans/)", storage, storage)
	l.inProgress()

	// a config below the root is not a per-directory config, so it is said, not passed over
	if l.lay.NestedIgnored != "" {
		l.line("note: ignoring nested %s/.f10/instructions - loading is anchored to the checkout root", l.cwd)
	}

	l.line("")
}

// inProgress is one fact line for a merge or a rebase in progress, so the
// catchup step reads the tree's state before any of its rules. The other
// side is named only by a ref pointing exactly at it.
func (l *load) inProgress() {
	op, err := gitx.InProgress(l.ctx, l.cwd)
	if err != nil || op.Kind == "" || op.Onto == "" {
		return
	}

	verb := "merge with"
	if op.Kind == "rebase" {
		verb = "rebase onto"
	}

	short := gitx.Out(l.ctx, l.cwd, "rev-parse", "--short", op.Onto)
	if short == "" {
		short = op.Onto[:min(len(op.Onto), 7)]
	}

	name := short
	if ref := gitx.PointsAt(l.ctx, l.cwd, op.Onto); ref != "" {
		name = ref + " (" + short + ")"
	}

	unmerged, _ := gitx.Unmerged(l.ctx, l.cwd)

	files := "files"
	if len(unmerged) == 1 {
		files = "file"
	}

	l.line("in progress: %s %s, %d unmerged %s", verb, name, len(unmerged), files)
}

// instructions prints the layers in precedence order: later wins.
func (l *load) instructions() {
	if len(l.layers) == 0 {
		l.editionLayer()
		l.line("--- instructions ---")
		l.line("ABSENT - no .f10/instructions/ found. Infer from the signals below; suggest `f10 init`,")
		l.line("which writes %s/.f10/instructions/project.md from these same probes.", l.lay.CheckoutRoot)
		l.line("")

		return
	}

	first := l.layers[0].Label

	if len(l.layers) > 1 {
		l.line("layering: %s -> worktree, later wins (%s/project.md ->", first, first)
		l.line("  %s/<step>.md -> worktree/project.md -> worktree/<step>.md)", first)
	} else {
		l.line("layering: single layer - %s/project.md -> %s/<step>.md, later wins", first, first)
	}

	if l.edition != "" {
		l.line("  under them all: the edition's baked project.md, which no layer overrides")
	}

	l.line("")
	l.editionLayer()

	for _, layer := range l.layers {
		l.layer(layer)
	}

	var absent []string
	if !l.supplied("project.md") {
		absent = append(absent, "project.md")
	}

	for _, s := range l.steps {
		if !l.supplied(s + ".md") {
			absent = append(absent, "overlay: "+s+".md")
		}
	}

	l.line("absent: %s", orNone(absent))
	l.line("")
}

// editionLayer prints the project.md a team's edition bakes in, read under
// every project layer. Its overlays are not here, because the build wrote
// them into the steps.
func (l *load) editionLayer() {
	if l.edition == "" {
		return
	}

	l.line("--- layer: edition (%s) ---", l.edition)
	l.line("--- project.md ---")
	l.file(filepath.Join(l.edition, "project.md"))
	l.line("note: the edition bakes these facts in for every repo; " +
		"a layer below that sets one of them to another value is an error, not an override")
	l.line("")
}

func (l *load) layer(layer layout.Layer) {
	l.line("--- layer: %s (%s) ---", layer.Label, layer.Dir)

	if p := filepath.Join(layer.Dir, "project.md"); fsx.IsFile(p) {
		l.line("--- project.md ---")
		l.file(p)

		if !opensFrontmatter(p) {
			l.line("note: this project.md has no frontmatter, " +
				"so the binary reads none of its facts and takes every default")
		}
	}

	WriteOverlays(&l.b, []layout.Layer{layer}, l.steps, false)
}

// WriteOverlays prints each layer's overlay of each step, layer by layer,
// and returns their paths. withDir names the layer in each overlay's header,
// for a print that does not open each layer with a header of its own.
func WriteOverlays(w io.Writer, layers []layout.Layer, steps []string, withDir bool) []string {
	var paths []string

	for _, layer := range layers {
		for _, s := range steps {
			p := filepath.Join(layer.Dir, s+".md")
			if !fsx.IsFile(p) {
				continue
			}

			if withDir {
				fmt.Fprintf(w, "--- overlay: %s.md (%s) ---\n", s, layer.Dir)
			} else {
				fmt.Fprintf(w, "--- overlay: %s.md ---\n", s)
			}

			data, _ := os.ReadFile(p)
			_, _ = w.Write(append(data, '\n'))
			paths = append(paths, p)
		}
	}

	return paths
}

// supplied says whether any project layer holds the file.
func (l *load) supplied(name string) bool {
	for _, layer := range l.layers {
		if fsx.IsFile(filepath.Join(layer.Dir, name)) {
			return true
		}
	}

	return false
}

// resolved prints what the facts decide: the agent profile each requested
// step runs on, and verify. Facts declared wrong stop the profiles, as they
// stop `agents`, and verify is still read from them, as `config` reads it.
func (l *load) resolved() {
	if len(l.steps) > 0 {
		l.line("--- agent profiles (f10 agents; a step with a kind-scoped key prints a line per kind) ---")
		l.agents()
		l.line("")
	}

	l.line("--- verify (run these, keeping project.md's \"never run X\" rules; " +
		"a judgment or absent line is yours to settle) ---")
	l.b.WriteString(ResolvedVerifyLine(l.ctx, l.lay, l.t.Effective))
	l.line("")
}

func (l *load) agents() {
	err := target.Refusal(l.t.Effective)
	if err == nil {
		m, mapErr := AgentMap(l.ctx, l.t, "", "")
		if err = mapErr; err == nil {
			for _, line := range StepAgentLines(m, l.steps, "") {
				l.line("%s", line.String())
			}

			return
		}
	}

	// the error as the command prints it, so the reader sees which fact to fix
	l.line("%s: %v", edition.CLI(), err)
	l.line("note: f10 agents failed (above); every step runs on the kind's default")
}

// signals are the inference probes, for use only where project.md is silent.
func (l *load) signals() {
	pb := l.t.Probes
	storage := l.lay.StorageRoot.Path()

	l.line("--- inferred signals (deterministic; use only where project.md is silent) ---")

	// the host only: naming a CLI would steer agents past the pr and task commands
	switch {
	case pb.RemoteURL == "":
		l.line("remote: none (no origin)")
	case pb.Host == "":
		l.line("remote: %s", pb.RemoteURL)
		l.line("host: none (local path remote)")
	case pb.CLI.Value == "unknown":
		l.line("remote: %s", pb.RemoteURL)
		l.line("host: %s  (no gh or glab login covers it, so f10's pr and task commands cannot reach it)"+
			" - confirm with user", pb.Host)
	default:
		l.line("remote: %s", pb.RemoteURL)
		l.line("host: %s", pb.Host)
	}

	// the prefix names plan files and finds a branch's task, so once used it
	// should be declared rather than move with a rename
	if prefix := facts.ProjectPrefix(l.lay.Project); prefix != "" {
		l.line("task id prefix: %s  (derived from the project name %q; "+
			"applies where project.md declares no id format; `f10 init` freezes it)", prefix, l.lay.Project)
	}

	for _, f := range []string{"go.mod", "Gemfile", "package.json"} {
		if fsx.IsFile(filepath.Join(l.cwd, f)) {
			l.line("stack signal: %s present", f)
		}
	}

	if len(namesMatching(l.cwd, "*.gemspec")) > 0 {
		l.line("stack signal: *.gemspec present")
	}

	if plans := filepath.Join(storage, "plans"); fsx.IsDir(plans) {
		l.line("existing plans: %d file(s) in %s/", len(mdFiles(plans)), plans)
	}

	l.line("")
}

// mdFiles is every .md basename a dir holds. Listing them all shows an
// overlay nobody requested and a project-defined step.
func mdFiles(dir string) []string { return namesMatching(dir, "*.md") }

// namesMatching is the names in dir that match pattern, sorted. Dotfiles
// are left out, as a shell glob leaves them. Only the name is matched, so a
// glob character in the path is part of the path.
func namesMatching(dir, pattern string) []string {
	entries, _ := os.ReadDir(dir)

	var names []string

	for _, e := range entries {
		name := e.Name()
		if ok, _ := filepath.Match(pattern, name); ok && !strings.HasPrefix(name, ".") {
			names = append(names, name)
		}
	}

	return names
}

func orNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}

	return strings.Join(items, ", ")
}

// opensFrontmatter says whether the file's first line is the `---` fence.
func opensFrontmatter(path string) bool {
	data, _ := os.ReadFile(path)
	first, _, _ := strings.Cut(string(data), "\n")

	return strings.Join(strings.Fields(first), "") == "---"
}
