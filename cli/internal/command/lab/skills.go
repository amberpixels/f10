package lab

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/doctor"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lab"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/skilldiff"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

// skillsRun is the run folder's name: before/ holds the release's side,
// after/ the build's, and skillsRun.json beside it the summary rows.
const skillsRun = "skills"

func skillsCommand() *cli.Command {
	return &cli.Command{
		Name: "skills",
		Usage: "compare each built skill with what a release loaded at run time, source file by source file, " +
			"in the lab; --print prints a row per skill and exits 1 when the build dropped a file the release loaded",
		ArgsUsage: "[<release tag>] [<plugin dir>]",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "print", Usage: "print the summary rows instead of opening the lab"},
			&cli.IntFlag{Name: "port", Usage: "listen on this `PORT` instead of a free one"},
			render.LinkFlag(),
		},
		Action: runSkills,
	}
}

func runSkills(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 2 {
		return ui.Refuse(
			ui.ExitUsage,
			"pass a release tag, then optionally a plugin dir",
			"lab skills: takes at most a release tag and a plugin dir",
		)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	lay := layout.Locate(ctx, cwd)

	tmp, err := os.MkdirTemp("", "f10-lab-skills-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	oldRoot, tag, err := releaseTree(ctx, lay, cmd.Args().Get(0), tmp)
	if err != nil {
		return fmt.Errorf("lab skills: %w", err)
	}

	newRoot, err := filepath.Abs(cmp.Or(cmd.Args().Get(1), filepath.Join(lay.CheckoutRoot, "dist", "f10")))
	if err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	c := collector{run: runIn, cwd: lay.CheckoutRoot, tmp: tmp, anchors: workbookAnchors()}

	rows, err := c.collect(
		ctx,
		sides{oldRoot: oldRoot, oldBin: filepath.Join(oldRoot, "bin", "f10"), newRoot: newRoot, newBin: self},
	)
	if err != nil {
		return fmt.Errorf("lab skills: %w", err)
	}

	if cmd.Bool("print") {
		fmt.Fprintf(cmd.Writer, "%s (%s) against %s\n", tag, oldRoot, newRoot)
		fmt.Fprint(cmd.Writer, skilldiff.Render(rows))

		if slices.ContainsFunc(rows, skilldiff.Row.Failing) {
			return cli.Exit("", 1)
		}

		return nil
	}

	src, err := lab.OpenPath(filepath.Join(tmp, skillsRun))
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	open := func(ctx context.Context, url string) error { return ui.Open(ctx, "", url) }
	if cmd.Bool("link") {
		open = nil
	}

	return serve(ctx, cmd.Writer, cmd.ErrWriter, src, cmd.Int("port"), open)
}

// releaseTree is the release's plugin tree and its tag. With no tag named,
// the tag is the installed version's. The install's own tree serves its tag,
// because it is what runs, and any other tag is exported from this repo.
func releaseTree(ctx context.Context, lay *layout.Layout, tag, tmp string) (string, string, error) {
	install, version, why := doctor.InstallPath(claudeConfigDir(), lay.MainRoot)

	installTag := ""
	if install != "" && version != "" {
		installTag = releaseTag(version)
	}

	if tag == "" {
		if installTag == "" {
			return "", "", ui.Refuse(
				ui.ExitUsage,
				"pass a release tag, such as f10--v0.77.0",
				"the installed version is unknown (%s)",
				cmp.Or(why, install+" records no version"),
			)
		}

		tag = installTag
	}

	if tag == installTag {
		if _, err := os.Stat(filepath.Join(install, "skills")); err == nil {
			return install, tag, nil
		}
	}

	tree := filepath.Join(tmp, "release")
	archive := filepath.Join(tmp, "release.tar")

	if strings.HasPrefix(tag, "-") {
		return "", "", fmt.Errorf("%s is not a tag", tag)
	}

	args := []string{"-C", lay.CheckoutRoot, "archive", "-o", archive, tag}

	git := exec.CommandContext(ctx, "git", args...)
	if out, err := git.CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("git archive %s: %s", tag, bytes.TrimSpace(out))
	}

	if err := os.MkdirAll(tree, 0o750); err != nil {
		return "", "", err
	}

	if out, err := exec.CommandContext(ctx, "tar", "-xf", archive, "-C", tree).CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("unpacking %s: %s", tag, bytes.TrimSpace(out))
	}

	// a release that ships its built edition installs from dist/f10
	if built := filepath.Join(tree, "dist", "f10"); isDir(filepath.Join(built, "skills")) {
		return built, tag, nil
	}

	return tree, tag, nil
}

// releaseTag is the plugin's release tag for a version, such as
// f10--v0.77.0. A release commit also carries the CLI's cli/v tag, which is
// not the plugin's.
func releaseTag(version string) string {
	return edition.Process().Name() + "--v" + strings.TrimPrefix(version, "v")
}

// A runner runs name in dir with env, and returns its output and exit code.
// err is only for a command that could not start.
type runner func(ctx context.Context, dir string, env []string, name string, args ...string) (string, int, error)

func runIn(ctx context.Context, dir string, env []string, name string, args ...string) (string, int, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir, c.Env = dir, env

	var out bytes.Buffer

	c.Stdout, c.Stderr = &out, &out

	err := c.Run()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), exitErr.ExitCode(), nil
	}

	if err != nil {
		return out.String(), -1, err
	}

	return out.String(), 0, nil
}

type sides struct {
	oldRoot, oldBin string
	newRoot, newBin string
}

// A collector reads both sides of every skill and brief and writes them as
// one run folder under tmp.
type collector struct {
	run runner
	cwd string
	tmp string
	// anchors are the prose the workbook's procedures produce, marked on
	// the built side
	anchors []skilldiff.Anchor
}

// parallel bounds the preambles in flight, because each runs the project
// loader.
const parallel = 8

func (c collector) collect(ctx context.Context, s sides) ([]skilldiff.Row, error) {
	skills := union(dirNames(filepath.Join(s.oldRoot, "skills")), dirNames(filepath.Join(s.newRoot, "skills")))

	// the steps a release's ship loaded one at a time, past its first pr
	flow, code, err := c.run(ctx, c.cwd, c.env("flow"), s.oldBin, "flow", "default")
	flowErr := ""

	if err != nil || code != 0 {
		flowErr = fmt.Sprintf("the release's flow default failed (exit %d): %s", code, firstLine(flow, err))
	}

	rows := make([]skilldiff.Row, len(skills))
	errs := make([]error, len(skills))
	sem := make(chan struct{}, parallel)

	var wg sync.WaitGroup

	for i, skill := range skills {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			var extra []string
			if skill == "ship" && flowErr == "" {
				extra = skilldiff.FlowSteps(flow)
			}

			old, onDemand, oldErrs := c.oldSkill(ctx, s, skill, extra)
			built, newErrs := c.newSkill(ctx, s, skill)

			rows[i] = skilldiff.Compare(skill, old, built, onDemand)
			rows[i].Errors = slices.Concat(oldErrs, newErrs)

			if md, ok := readFile(filepath.Join(s.newRoot, "skills", skill, "SKILL.md")); ok {
				rows[i].Built, rows[i].Cap = edition.SkillSize([]byte(md)).Words, edition.SkillCap(skill)
			}

			if skill == "ship" && flowErr != "" {
				rows[i].Errors = append(rows[i].Errors, flowErr)
			}

			errs[i] = errors.Join(c.write(skill, old, built), c.writeCovered(skill, built, &rows[i]))
		})
	}

	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	briefRows, err := c.briefs(ctx, s)
	if err != nil {
		return nil, err
	}

	all := slices.Concat(rows, briefRows)

	carried := builtSections(s.newRoot)
	inSource := func(name string) bool {
		_, err := os.Stat(filepath.Join(c.cwd, filepath.FromSlash(name)))
		return err == nil
	}

	for i := range all {
		all[i] = all[i].Retire(carried, inSource)
	}

	return all, c.report(all)
}

// builtSections names every section some built skill or brief carries.
func builtSections(root string) map[string]bool {
	out := map[string]bool{}

	add := func(preface, path string) {
		if md, ok := readFile(path); ok {
			for name := range skilldiff.SplitBuilt(preface, md) {
				out[name] = true
			}
		}
	}

	for _, skill := range dirNames(filepath.Join(root, "skills")) {
		add("SKILL.md", filepath.Join(root, "skills", skill, "SKILL.md"))
	}

	for _, name := range fileNames(filepath.Join(root, "subagents")) {
		add("brief.md", filepath.Join(root, "subagents", name))
	}

	return out
}

// oldSkill is what a release loaded. A built release, whose SKILL.md carries
// labels, reads as the build does. One from before the build is its SKILL.md
// and its preamble's output, plus the step and mode files the SKILL.md or
// extra named for loading as the run went, read from the release's tree.
func (c collector) oldSkill(
	ctx context.Context,
	s sides,
	skill string,
	extra []string,
) (skilldiff.Sections, []string, []string) {
	md, ok := readFile(filepath.Join(s.oldRoot, "skills", skill, "SKILL.md"))
	if !ok {
		return skilldiff.Sections{}, nil, nil
	}

	if skilldiff.HasLabels(md) {
		secs, errs := c.builtSkill(ctx, "old", s.oldRoot, s.oldBin, skill, md)

		return secs, nil, errs
	}

	secs := skilldiff.SplitBuilt("SKILL.md", md)
	errs := c.preamble(ctx, "old", s.oldRoot, s.oldBin, skill, md, secs)

	var onDemand []string

	for _, p := range union(skilldiff.OnDemand(md), extra) {
		if _, loaded := secs[p]; loaded {
			continue
		}

		if text, ok := readFile(filepath.Join(s.oldRoot, filepath.FromSlash(p))); ok {
			secs[p] = strings.Trim(text, "\n")
			onDemand = append(onDemand, p)
		}
	}

	return secs, onDemand, errs
}

// newSkill is the built skill, read as builtSkill reads either side.
func (c collector) newSkill(ctx context.Context, s sides, skill string) (skilldiff.Sections, []string) {
	md, ok := readFile(filepath.Join(s.newRoot, "skills", skill, "SKILL.md"))
	if !ok {
		return skilldiff.Sections{}, nil
	}

	return c.builtSkill(ctx, "new", s.newRoot, s.newBin, skill, md)
}

// builtSkill is a built skill split by its labels, its entry files, which
// load one unit at a time through flow next, and what its preamble still
// prints at run time.
func (c collector) builtSkill(ctx context.Context, side, root, bin, skill, md string) (skilldiff.Sections, []string) {
	secs := skilldiff.SplitBuilt("SKILL.md", md)

	entries, _ := filepath.Glob(filepath.Join(root, "skills", skill, edition.EntriesDir, "*.md"))
	for _, f := range entries {
		if text, ok := readFile(f); ok {
			for name, sec := range skilldiff.SplitBuilt(edition.EntriesDir+"/"+filepath.Base(f), text) {
				if _, seen := secs[name]; !seen && strings.TrimSpace(sec) != "" {
					secs[name] = sec
				}
			}
		}
	}

	return secs, c.preamble(ctx, side, root, bin, skill, md, secs)
}

// preamble runs bin's preamble for skill into secs when the SKILL.md runs
// one, and returns what failed. Each run gets its own state dir, because a
// release loads the conventions once per session and spills long text there.
func (c collector) preamble(ctx context.Context, side, root, bin, skill, md string, secs skilldiff.Sections) []string {
	if !skilldiff.RunsPreamble(md) {
		return nil
	}

	// --driven loads the driven mode a release printed at run time, because a
	// built skill carries it inline. A skill that never takes it gets none.
	args := []string{"preamble", "--root", root, skill}
	if strings.Contains(md, "--driven") {
		args = append(args, "--", "--driven")
	}

	out, code, err := c.run(ctx, c.cwd, c.env(side+"-"+skill), bin, args...)
	if err != nil || code != 0 {
		return []string{fmt.Sprintf("%s preamble exited %d: %s", side, code, firstLine(out, err))}
	}

	full, err := skilldiff.ExpandParts(out, os.ReadFile)
	if err != nil {
		return []string{side + " " + err.Error()}
	}

	maps.Copy(secs, skilldiff.SplitPreamble(full))

	return nil
}

// briefs compares each built subagent brief with what a release's subagent
// read. That is the release's own built brief, else each file the new brief
// carries as the release holds it.
func (c collector) briefs(ctx context.Context, s sides) ([]skilldiff.Row, error) {
	var (
		rows     []skilldiff.Row
		commands *string
	)

	for _, name := range union(fileNames(filepath.Join(s.oldRoot, "subagents")), fileNames(filepath.Join(s.newRoot, "subagents"))) {
		brief := strings.TrimSuffix(name, ".md")

		built := skilldiff.Sections{}
		if md, ok := readFile(filepath.Join(s.newRoot, "subagents", name)); ok {
			built = skilldiff.SplitBuilt("brief.md", md)
		}

		// a built release's brief is what its subagent read. Before built briefs
		// the subagent read each file itself, so a dropped file cannot show.
		if md, ok := readFile(filepath.Join(s.oldRoot, "subagents", name)); ok {
			old := skilldiff.SplitBuilt("brief.md", md)
			key := "subagents/" + brief
			rows = append(rows, skilldiff.Compare(key, old, built, nil))

			if err := c.write(key, old, built); err != nil {
				return nil, err
			}

			continue
		}

		old := skilldiff.Sections{}

		var errs []string

		for sec := range built {
			switch sec {
			case "brief.md":
			case skilldiff.Commands:
				if commands == nil {
					out, code, err := c.run(ctx, c.cwd, c.env("help"), s.oldBin, "help", "--agent")
					if err != nil || code != 0 {
						errs = append(errs, fmt.Sprintf("old help --agent exited %d: %s", code, firstLine(out, err)))

						continue
					}

					out = strings.Trim(out, "\n")
					commands = &out
				}

				old[sec] = *commands
			default:
				if text, ok := readFile(filepath.Join(s.oldRoot, filepath.FromSlash(sec))); ok {
					old[sec] = strings.Trim(text, "\n")
				}
			}
		}

		key := "subagents/" + brief
		row := skilldiff.Compare(key, old, built, nil)
		row.Errors = errs
		rows = append(rows, row)

		if err := c.write(key, old, built); err != nil {
			return nil, err
		}
	}

	return rows, nil
}

// env is this process's environment for one preamble, its session and state
// dir its own, so neither side reads the user's run state or writes to it.
func (c collector) env(name string) []string {
	drop := []string{
		"CLAUDE_CODE_SESSION_ID",
		"F10_SESSION_ID",
		"F10_STATE_DIR",
		"CLAUDE_PLUGIN_ROOT",
		"F10_PLUGIN_ROOT",
	}

	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")

		return slices.Contains(drop, k)
	})

	return append(env, "F10_STATE_DIR="+filepath.Join(c.tmp, "state", name), "F10_SESSION_ID=lab-skills")
}

// write puts each side's sections under before/<key>/ and after/<key>/.
func (c collector) write(key string, old, built skilldiff.Sections) error {
	for side, secs := range map[string]skilldiff.Sections{lab.BeforeDir: old, lab.AfterDir: built} {
		for name, text := range secs {
			p := filepath.Join(c.tmp, skillsRun, side, filepath.FromSlash(key), filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return err
			}

			if err := os.WriteFile(p, []byte(text+"\n"), 0o600); err != nil {
				return err
			}
		}
	}

	return nil
}

// writeCovered puts the passages the workbook produces beside the built
// side's sections, and counts their words on the row.
func (c collector) writeCovered(skill string, built skilldiff.Sections, row *skilldiff.Row) error {
	ps := skilldiff.Covered(skill, built, c.anchors)
	if len(ps) == 0 {
		return nil
	}

	row.Workbook = skilldiff.CoveredWords(ps)
	p := filepath.Join(c.tmp, skillsRun, lab.AfterDir, filepath.FromSlash(skill), skilldiff.CoveredFile)

	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}

	return os.WriteFile(p, []byte(skilldiff.RenderCovered(skill, ps, row.Workbook, row.NewWords)), 0o600)
}

// workbookAnchors is every anchor of every procedure, each with the
// procedures that produce it.
func workbookAnchors() []skilldiff.Anchor {
	var out []skilldiff.Anchor

	for a, by := range workbook.AllAnchors() {
		out = append(out, skilldiff.Anchor{File: a.File, Quote: a.Quote, By: by})
	}

	return out
}

// report writes the rows as the run's summary and its input, so the page
// shows the count beside the run and the rows in full.
func (c collector) report(rows []skilldiff.Row) error {
	body, err := json.MarshalIndent(struct {
		Note   string          `json:"note"`
		Skills []skilldiff.Row `json:"skills"`
	}{skilldiff.Note(rows), rows}, "", "  ")
	if err != nil {
		return err
	}

	run := filepath.Join(c.tmp, skillsRun)
	if err := os.WriteFile(run+".json", body, 0o600); err != nil {
		return err
	}

	inputs := filepath.Join(run, lab.InputsDir)
	if err := os.MkdirAll(inputs, 0o750); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(inputs, "summary.md"), []byte("```\n"+skilldiff.Render(rows)+"```\n"), 0o600)
}

func isDir(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

func readFile(path string) (string, bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}

	return string(body), true
}

func dirNames(dir string) []string {
	return entries(dir, func(e fs.DirEntry) bool { return e.IsDir() })
}

func fileNames(dir string) []string {
	return entries(dir, func(e fs.DirEntry) bool { return !e.IsDir() && strings.HasSuffix(e.Name(), ".md") })
}

func entries(dir string, keep func(fs.DirEntry) bool) []string {
	list, _ := os.ReadDir(dir)

	var names []string

	for _, e := range list {
		if keep(e) {
			names = append(names, e.Name())
		}
	}

	return names
}

// union is a and b sorted, each name once.
func union(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)

	return slices.Compact(out)
}

func firstLine(out string, err error) string {
	if err != nil {
		return err.Error()
	}

	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")

	return cmp.Or(line, "no output")
}
