package edition

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/buildinfo"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// runManifest builds the edition a manifest describes and reports it.
func runManifest(
	ctx context.Context,
	cmd *cli.Command,
	reference func(io.Writer, []string),
	sets func() ([]string, []string),
) error {
	for _, f := range []string{"name", "skills", "commands"} {
		if cmd.IsSet(f) {
			return ui.Refuse(ui.ExitUsage, "drop --"+f+" and set it in the manifest",
				"--%s with --manifest: the manifest declares the edition whole", f)
		}
	}

	_, _, err := manifestBuild{
		path: cmd.String("manifest"), source: cmd.String("source"), out: cmd.String("out"),
		report: cmd.Root().Writer,
	}.run(ctx, reference, sets)

	return err
}

// A manifestBuild is one build from a manifest: the build command's own, or
// the one a publish runs, which prints its own report.
type manifestBuild struct {
	path, source, out string
	report            io.Writer
}

// args is the build as a command line, for the pinned release's binary.
func (b manifestBuild) args(manifest string) []string {
	args := []string{"edition", "build", "--manifest", manifest}
	if b.source != "" {
		args = append(args, "--source", b.source)
	}

	if b.out != "" {
		args = append(args, "--out", b.out)
	}

	return args
}

// run builds the edition on the release its manifest pins, and returns the
// manifest and the directory built. Another release's binary hands the build
// to the pinned one, because the command reference and the command checks
// come from the binary itself.
func (b manifestBuild) run(
	ctx context.Context,
	reference func(io.Writer, []string),
	sets func() ([]string, []string),
) (edition.Manifest, string, error) {
	m, err := edition.ReadManifest(b.path)
	if err != nil {
		return m, "", err
	}

	out := cmp.Or(b.out, m.Out, filepath.Join(filepath.Dir(m.Path), "dist", m.Name))
	if out, err = filepath.Abs(out); err != nil {
		return m, "", err
	}

	// A release binary of another version hands the build over even with
	// --source, since its own command reference would not match the pin. A
	// development build cannot be ordered, so --source is its way to build.
	src, own := b.source, buildinfo.Version()
	if own != m.F10 && (src == "" || edition.IsRelease(own)) {
		if edition.OlderRelease(m.F10, edition.FirstManifestRelease) {
			return m, "", ui.Refuse(ui.ExitUsage,
				"move the manifest's `f10:` pin to "+edition.FirstManifestRelease+" or later",
				"the manifest pins %s, and releases before %s cannot build from a manifest",
				m.F10, edition.FirstManifestRelease)
		}

		return m, out, runPinned(ctx, m.F10, b.args(m.Path), b.report)
	}

	scratch, err := os.MkdirTemp("", "edition-source-")
	if err != nil {
		return m, "", err
	}

	defer os.RemoveAll(scratch)

	if err := fillSource(src, scratch, m.F10); err != nil {
		return m, "", err
	}

	var added []string

	for _, step := range m.Steps {
		name, err := edition.AddTeamStep(scratch, step)
		if err != nil {
			return m, "", err
		}

		added = append(added, name)
	}

	for _, f := range m.Files() {
		if inside(f, out) {
			return m, "", ui.Refuse(ui.ExitUsage, "pick an out that holds none of the manifest's files",
				"out %s holds %s, which the build would replace", out, f)
		}
	}

	e, err := edition.New(scratch, m.Name, orNil(m.Skills))
	if err != nil {
		return m, "", err
	}

	e.Runtime, e.PluginVersion = m.F10, m.Version

	if err := bake(m, &e); err != nil {
		return m, "", err
	}

	var notes []string
	if len(added) > 0 {
		notes = append(notes, "Team steps: "+strings.Join(added, ", ")+", each a ship flow entry.")
	}

	if e.Project != nil {
		notes = append(notes, "Baked facts: instructions/project.md, the layer under every repo's own.")
	}

	if len(e.Overlays) > 0 {
		notes = append(notes, "Baked overlays: "+strings.Join(slices.Sorted(maps.Keys(e.Overlays)), ", ")+".")
	}

	return m, out, build(b.report, scratch, out, e, orNil(m.Commands), reference, sets, notes)
}

// bake reads what the manifest bakes into e. The facts and shared headings
// become the plugin's own project.md, checked as a repo's would be. The
// overlays are the ones the build writes after their steps.
func bake(m edition.Manifest, e *edition.Spec) error {
	var project bytes.Buffer

	if m.HasFacts() {
		block, err := m.FactsYAML()
		if err != nil {
			return err
		}

		bakesDefault, err := facts.CheckBaked(block, e.Cut())
		if err != nil {
			return fmt.Errorf("%s: facts: %w", m.Path, err)
		}

		e.BakesDefaultFlow = bakesDefault

		project.WriteString("---\n")
		project.Write(block)
		project.WriteString("---\n")
	}

	if m.Project != "" {
		body, err := os.ReadFile(m.Project)
		if err != nil {
			return err
		}

		if err := facts.CheckBakedProject(body); err != nil {
			return fmt.Errorf("%s: %w", m.Project, err)
		}

		project.Write(body)
	}

	if project.Len() > 0 {
		e.Project = project.Bytes()
	}

	for step, file := range m.Overlays {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}

		if e.Overlays == nil {
			e.Overlays = map[string][]byte{}
		}

		e.Overlays[step] = data
	}

	return nil
}

// fillSource puts the plugin source of release pin into dir: from src, a
// checkout at that release, else from the source this binary carries.
func fillSource(src, dir, pin string) error {
	if src != "" {
		v, err := edition.SourceVersion(src)
		if err != nil {
			return err
		}

		if v != pin {
			return ui.Refuse(
				ui.ExitUsage,
				"check out the cli/v"+pin+" tag in "+src+", or move the manifest's `f10:` pin to "+v,
				"--source %s is f10 %s and the manifest pins %s",
				src,
				v,
				pin,
			)
		}

		return edition.CopySource(src, dir)
	}

	fsys, ok := edition.EmbeddedSource()
	if !ok {
		return ui.Refuse(ui.ExitUsage, "pass --source with a source checkout at the cli/v"+pin+" tag",
			"this %s binary carries no plugin source: it is a development build, or a release before manifest builds",
			edition.CLI())
	}

	return edition.MaterializeSource(fsys, dir)
}

// runPinned runs args on release pin's binary, downloading it into the
// shim's cache first. The binary's report goes to stdout.
func runPinned(ctx context.Context, pin string, args []string, stdout io.Writer) error {
	cache := os.Getenv("F10_BIN_DIR")
	if cache == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}

		cache = filepath.Join(edition.Process().StateHome(home), "bin")
	}

	base := edition.ReleaseBase(os.Getenv(edition.ReleaseRepoEnv), pin)

	bin, err := edition.PinnedBinary(ctx, http.DefaultClient, base, pin, cache)
	if err != nil {
		return ui.Refuse(
			ui.ExitUsage,
			"pass --source with a source checkout at the cli/v"+pin+" tag, built with that release",
			"the manifest pins f10 %s, this binary is %s, and the %s binary is not available: %v",
			pin,
			buildinfo.Version(),
			pin,
			err,
		)
	}

	fmt.Fprintf(os.Stderr, "%s: the manifest pins %s; building with %s\n", edition.CLI(), pin, bin)

	c := exec.CommandContext(ctx, bin, args...) //nolint:gosec // the checked release binary
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, stdout, os.Stderr

	if err := c.Run(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return cli.Exit("", exitErr.ExitCode())
		}

		return err
	}

	return nil
}

// inside reports whether path is dir or lies under it.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// orNil reads an empty list as absent, which keeps everything, as the flags do.
func orNil(list []string) []string {
	if len(list) == 0 {
		return nil
	}

	return list
}
