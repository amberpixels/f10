package edition

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// stableBranch is the branch teammates install from, so a publish on the
// default branch reaches them only once it is promoted.
const stableBranch = "stable"

func publishCommand(reference func(io.Writer, []string), sets func() ([]string, []string)) *cli.Command {
	return &cli.Command{
		Name: "publish",
		Usage: "build the edition a manifest describes and make its repo a marketplace its users install from; " +
			"--push versions, commits and pushes it",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "manifest", Required: true, Usage: "the edition's manifest `FILE`"},
			&cli.BoolFlag{
				Name:  "push",
				Usage: "bump the version, commit the edition's files and push the current branch to origin",
			},
			&cli.BoolFlag{
				Name:  "stable",
				Usage: "with --push, move origin's " + stableBranch + " branch to the published commit",
			},
			&cli.StringFlag{
				Name:  "bump",
				Usage: "with --push, the `PART` of the version to raise: patch, minor or major; patch when absent",
			},
			&cli.StringFlag{Name: "version", Usage: "with --push, publish as `X.Y.Z` in place of a bump"},
			&cli.StringFlag{
				Name:  "source",
				Usage: "the plugin source `DIR`, a checkout at the pinned release, for a development build",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return runPublish(ctx, cmd, reference, sets)
		},
	}
}

// A publish is one run of the command: the manifest, the marketplace root
// its repo is, and what the build wrote.
type publish struct {
	build     manifestBuild
	reference func(io.Writer, []string)
	sets      func() ([]string, []string)

	m    edition.Manifest
	root string
	out  string
	mkt  edition.Published
}

func runPublish(
	ctx context.Context,
	cmd *cli.Command,
	reference func(io.Writer, []string),
	sets func() ([]string, []string),
) error {
	push := cmd.Bool("push")

	for _, f := range []string{"stable", "bump", "version"} {
		if cmd.IsSet(f) && !push {
			return ui.Refuse(ui.ExitUsage, "add --push, or drop --"+f,
				"--%s without --push: a local publish commits nothing and needs no version", f)
		}
	}

	if cmd.IsSet("bump") && cmd.IsSet("version") {
		return ui.Refuse(ui.ExitUsage, "pass one of them", "--bump with --version: each names the next version")
	}

	// checked before anything is built, so a bad flag never leaves a build behind
	if v := cmd.String("version"); cmd.IsSet("version") && !edition.IsRelease(v) {
		return ui.Refuse(ui.ExitUsage, "write it as X.Y.Z", "--version %q is not a version", v)
	}

	if b := cmd.String("bump"); cmd.IsSet("bump") && !slices.Contains([]string{"patch", "minor", "major"}, b) {
		return ui.Refuse(ui.ExitUsage, "pass patch, minor or major", "--bump %q is no part of a version", b)
	}

	// git names the repo by its real path, so the manifest is read by its
	// own: a path through a symlink would put every file outside the repo
	path := cmd.String("manifest")
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}

	p := publish{
		build:     manifestBuild{path: path, source: cmd.String("source"), report: io.Discard},
		reference: reference, sets: sets,
	}

	m, err := edition.ReadManifest(p.build.path)
	if err != nil {
		return err
	}

	if err := m.CheckMarketplace(); err != nil {
		return err
	}

	// The repo is the marketplace, since Claude Code reads marketplace.json
	// at a repo's root. A manifest in no repo makes its own directory one.
	dir := filepath.Dir(m.Path)
	top, gitErr := gitx.Toplevel(ctx, dir)
	p.root = cmp.Or(top, dir)

	if push && (gitErr != nil || top == "") {
		return ui.Refuse(ui.ExitUsage, "run `git init` there and add an origin remote, or publish without --push",
			"--push: %s is in no git repository", dir)
	}

	if err := p.make(ctx); err != nil {
		return err
	}

	w := cmd.Root().Writer
	if !push {
		return render.WriteReport(w, p.rows(), []string{
			"Published to this directory. Claude Code loads it in place, so a later publish needs no version bump.",
			"Install: `/plugin marketplace add " + p.root + "`, then " + p.install() + ".",
		})
	}

	return p.push(ctx, w, cmd.Bool("stable"), cmd.String("bump"), cmd.String("version"))
}

// make builds the edition and writes or checks the marketplace file.
func (p *publish) make(ctx context.Context) error {
	m, out, err := p.build.run(ctx, p.reference, p.sets)
	if err != nil {
		return err
	}

	p.m, p.out = m, out

	// The pinned release wrote the build, and one that wrote no bin/<name>
	// leaves a plugin whose skills cannot run their own CLI.
	if bin := edition.LauncherPath(out, m.Name); bin != "" {
		if info, err := os.Stat(bin); err != nil || info.Mode().Perm()&0o111 == 0 {
			return ui.Refuse(ui.ExitUsage, "move the manifest's `f10:` pin to a release that writes it",
				"the build at %s has no executable bin/%s, so its skills could not run `%s`: f10 %s predates it",
				out, m.Name, m.Name, m.F10)
		}
	}

	if p.mkt, err = edition.WriteMarketplace(p.root, m, out); err != nil {
		return ui.Refuse(ui.ExitUsage, "fix the marketplace file, or the manifest's `out:`", "%v", err)
	}

	return nil
}

func (p *publish) version() string { return cmp.Or(p.m.Version, p.m.F10) }

func (p *publish) install() string { return "`/plugin install " + p.m.Name + "@" + p.mkt.Name + "`" }

func (p *publish) rows() []render.Fact {
	return []render.Fact{
		{Label: "edition", Value: p.m.Name},
		{Label: "version", Value: p.version()},
		{Label: "runtime", Value: p.m.F10},
		{Label: "marketplace", Value: p.mkt.Path},
	}
}

// paths are the edition's own files, which a publish commits and nothing
// else. The repo's .gitignore is one of them while it holds a keep rule the
// commit lacks, because the build it keeps would be ignored again in a
// teammate's clone without it. Once the rule is committed the file is the
// repo's own again, so a later edit to it is left alone.
func (p *publish) paths(ctx context.Context) []string {
	paths := append(p.m.Files(), p.out, p.mkt.Path)

	ignore := filepath.Join(p.root, ".gitignore")
	if data, err := os.ReadFile(ignore); err == nil && p.keeps(string(data)) &&
		!p.keeps(gitx.Out(ctx, p.root, "show", "HEAD:.gitignore")) {
		paths = append(paths, ignore)
	}

	return paths
}

// keeps reports whether a .gitignore's text holds the keep rule.
func (p *publish) keeps(ignore string) bool {
	for line := range strings.Lines(ignore) {
		if strings.TrimSpace(line) == p.keepRule() {
			return true
		}
	}

	return false
}

// keepRule is the .gitignore line that keeps the build from a rule that
// would ignore part of it.
func (p *publish) keepRule() string { return "!/" + filepath.ToSlash(p.rel(p.out)) + "/**" }

// push versions, commits and pushes what make built.
func (p *publish) push(ctx context.Context, w io.Writer, stable bool, bump, version string) error {
	branch, err := gitx.Branch(ctx, p.root)
	if err != nil {
		return err
	}

	if branch == "" {
		return ui.Refuse(ui.ExitUsage, "check out the branch to publish from",
			"--push: %s is on no branch, so there is none to push", p.root)
	}

	// A rule that matches one file of the build, such as `bin/`, would leave
	// it out of the commit with no error, and the plugin would install broken.
	if ignored, err := gitx.IgnoredUnder(ctx, p.root, p.out); err != nil {
		return err
	} else if len(ignored) > 0 {
		return ui.Refuse(
			ui.ExitUsage,
			"add `"+p.keepRule()+"` to the repo's .gitignore, which keeps a rule from elsewhere such as a global ignore file, "+
				"or take the rule out (`git check-ignore -v <file>` names it): the marketplace installs the committed build",
			"--push: git ignores %s of the build at %s: %s",
			textx.Plural(len(ignored), "a file", "files"),
			p.out,
			strings.Join(few(ignored), ", "),
		)
	}

	committed := p.committedVersion(ctx, "HEAD")
	// origin and not HEAD says whether teammates have it: a run whose push
	// failed already committed, and its rerun still owes the install line
	first := p.committedVersion(ctx, "origin/"+branch) == ""
	// stable has its own first time: a team may publish for weeks before it promotes
	firstStable := stable && p.committedVersion(ctx, "origin/"+stableBranch) == ""

	dirty, err := gitx.StatusPaths(ctx, p.root, p.paths(ctx)...)
	if err != nil {
		return err
	}

	var notes []string

	if len(dirty) > 0 {
		want, err := p.nextVersion(committed, bump, version)
		if err != nil {
			return err
		}

		if want != p.version() {
			if err := edition.BumpVersion(p.m.Path, want); err != nil {
				return err
			}

			// the committed plugin carries the version, so it is built again
			if err := p.make(ctx); err != nil {
				return err
			}
		}

		msg := fmt.Sprintf("%s %s (f10 %s)", p.m.Name, p.version(), p.m.F10)
		if _, err := gitx.CommitPaths(ctx, p.root, msg, p.paths(ctx)...); err != nil {
			return fmt.Errorf("committing the edition: %w", err)
		}
	} else {
		// a version the run could not make is refused, never dropped
		if bump != "" || version != "" {
			return ui.Refuse(
				ui.ExitUsage,
				"drop the flag, or change the edition first",
				"--push: the edition is as committed at %s, so there is nothing to version",
				cmp.Or(committed, p.version()),
			)
		}

		notes = append(notes, "The edition is as committed, so no new version was made.")
	}

	if err := gitx.Push(ctx, p.root, branch, ""); err != nil {
		if has, hasErr := gitx.HasOrigin(ctx, p.root); hasErr == nil && !has {
			return ui.Refuse(ui.ExitUsage, "add one with `git remote add origin <url>`; the commit is made",
				"--push: %s has no origin remote", p.root)
		}

		return fmt.Errorf("pushing %s: %w", branch, err)
	}

	sha := gitx.Out(ctx, p.root, "rev-parse", "--short", "HEAD")
	rows := append(p.rows(), render.Fact{Label: "commit", Value: sha}, render.Fact{Label: "branch", Value: branch})

	if stable {
		if err := gitx.Push(ctx, p.root, stableBranch, ""); err != nil {
			held := gitx.Out(ctx, p.root, "ls-remote", "origin", "refs/heads/"+stableBranch)

			return ui.Refuse(ui.ExitDeclined,
				"origin's "+stableBranch+" is not behind this commit; move it by hand once you know why",
				"%s is pushed at %s, and %s did not move (it holds %s): %v",
				branch, sha, stableBranch, cmp.Or(firstField(held), "nothing readable"), err)
		}

		rows = append(rows, render.Fact{Label: stableBranch, Value: sha})
	}

	if other := p.leftDirty(ctx); len(other) > 0 {
		notes = append(notes, fmt.Sprintf("Left uncommitted, as not the edition's: %s.", strings.Join(other, ", ")))
	}

	return render.WriteReport(w, rows, append(notes, p.teammateLines(ctx, first, stable, firstStable)...))
}

// rel is path as the repo names it, from the marketplace root.
func (p *publish) rel(path string) string {
	rel, err := filepath.Rel(p.root, path)
	if err != nil {
		return path
	}

	return rel
}

// committedVersion is the plugin version ref holds, "" when it holds no
// build: before the first publish, or a ref that does not exist.
func (p *publish) committedVersion(ctx context.Context, ref string) string {
	file := filepath.ToSlash(p.rel(filepath.Join(p.out, ".claude-plugin", "plugin.json")))
	v, _ := edition.PluginVersion([]byte(gitx.Out(ctx, p.root, "show", ref+":"+file)))

	return v
}

// nextVersion is the version a changed edition is committed as. Users get a
// new copy only when the version changes, so it must rise past the committed
// one: a manifest already above it stands, and otherwise it is bumped.
func (p *publish) nextVersion(committed, bump, version string) (string, error) {
	current := p.version()

	switch {
	case version != "":
		if committed != "" && !edition.OlderRelease(committed, version) {
			return "", ui.Refuse(ui.ExitUsage, "pass a version above "+committed,
				"--version %s is not above the published %s, so no user would get the update", version, committed)
		}

		return version, nil
	case committed == "" && bump != "":
		return "", ui.Refuse(ui.ExitUsage, "drop --bump, or name the first version with --version or `version:`",
			"--bump %s: nothing is published yet, so there is no version to raise", bump)
	case committed == "":
		return current, nil
	case bump != "":
		next, err := edition.NextVersion(committed, bump)
		if err != nil {
			return "", ui.Refuse(ui.ExitUsage, "pass patch, minor or major", "--bump: %v", err)
		}

		return next, nil
	case edition.OlderRelease(committed, current):
		return current, nil
	default:
		return edition.NextVersion(committed, "patch")
	}
}

// leftDirty names what the working tree still holds changed, up to a few.
func (p *publish) leftDirty(ctx context.Context) []string {
	lines, err := gitx.Status(ctx, p.root)
	if err != nil {
		return nil
	}

	var names []string

	for _, l := range lines {
		// gitx trims its output, so the first line may have lost the leading
		// space of its status column: cut at the status word, not at a column
		if _, name, ok := strings.Cut(strings.TrimSpace(l), " "); ok {
			names = append(names, strings.TrimSpace(name))
		}
	}

	return few(names)
}

// few is the first names of a list, with a count of the rest.
func few(names []string) []string {
	const shown = 5
	if len(names) <= shown {
		return names
	}

	rest := len(names) - shown

	return append(names[:shown:shown], fmt.Sprintf("and %d more %s", rest, textx.Plural(rest, "path", "paths")))
}

var (
	githubRemoteRe = regexp.MustCompile(
		`^(?:git@github\.com:|https://(?:[^@/]+@)?github\.com/|ssh://git@github\.com/)([^/]+/[^/]+?)(?:\.git)?/?$`,
	)
	// userinfoRe is a url's user or user:token part, which CI remotes carry
	userinfoRe = regexp.MustCompile(`^([a-z][a-z0-9+.-]*://)[^@/]+@`)
)

// addTarget is what a teammate passes to /plugin marketplace add for remote.
// A url loses any credential, because the line is pasted to the team.
func addTarget(remote string) string {
	if m := githubRemoteRe.FindStringSubmatch(remote); m != nil {
		return m[1]
	}

	if strings.HasPrefix(remote, "ssh://") {
		return remote
	}

	return userinfoRe.ReplaceAllString(remote, "$1")
}

// teammateLines are what a teammate types: the two install commands after a
// first publish, the update steps after a later one. A later publish that
// promotes to stable for the first time prints both, since nobody could have
// installed from stable before.
func (p *publish) teammateLines(ctx context.Context, first, stable, firstStable bool) []string {
	plugin := p.m.Name + "@" + p.mkt.Name
	target := addTarget(gitx.Out(ctx, p.root, "remote", "get-url", "origin"))

	if first {
		if stable {
			target += "#" + stableBranch
		}

		return []string{"Teammates install: `/plugin marketplace add " + target + "`, then " + p.install() + "."}
	}

	lines := []string{
		"Teammates update: `/plugin marketplace update " + p.mkt.Name + "` in a session, then `claude plugin update " +
			plugin + "` in a shell, then `/reload-plugins`.",
	}

	if firstStable {
		lines = append(
			lines,
			"Teammates install from "+stableBranch+": `/plugin marketplace add "+target+"#"+stableBranch+
				"`, then "+p.install()+".",
		)
	}

	return lines
}

func firstField(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}

	return ""
}
