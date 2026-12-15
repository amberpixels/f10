package config

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	statecmd "github.com/amberpixels/f10/cli/internal/command/state"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/preamble"
	"github.com/amberpixels/f10/cli/internal/projectload"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

// The units one flow entry can take, in the order they run. A unit is one
// step's text, so each fits a single Bash call: an entry whose steps
// together would pass the inline cap is split across units.
const (
	unitPlan    = "plan"    // the plan step before the first entry, when no plan is saved
	unitCI      = "ci"      // red checks on the open PR, read before an entry after the first pr
	unitCatchup = "catchup" // the catchup guard, when it has something to bring in
	unitStep    = "step"    // the entry's own step
	unitResolve = "resolve" // after a review
)

var unitOrder = []string{unitCI, unitCatchup, unitStep, unitResolve}

// shipSkill is the skill whose entry files flow next prints.
const shipSkill = "ship"

func flowNextCommand() *cli.Command {
	return &cli.Command{
		Name:  "next",
		Usage: "print the next unit of ship's flow: its step, overlay and procedure; move the badge to it",
		Description: "The first call names the flow with --start and declares the badge's pipeline. Each later call " +
			"moves past the unit printed last, reading the PR's checks and running the catchup guard's check where an " +
			"entry needs them, and prints `flow: done` after the last. A ship stopped failed, partial or blocked is " +
			"never moved on. --again and --show print without moving.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "start",
				Usage: "start the flow `NAME`: declare the pipeline and print its first unit",
			},
			runplan.PaceFlag(),
			&cli.StringFlag{Name: "task", Usage: "the task `ID` the run ships, else the one the run records"},
			&cli.StringFlag{
				Name:  "kind",
				Usage: "the task's `KIND` when no saved plan records it, such as spike for a planless run's inline plan",
			},
			&cli.StringFlag{Name: "resume-at", Usage: "with --start, begin at `ENTRY`, the daemon's resume steering"},
			&cli.IntFlag{Name: "entry", Usage: "with --resume-at, the `N`th entry, where the flow names it twice"},
			&cli.BoolFlag{Name: "driven", Usage: "the procedures for a driven run: questions become asks"},
			&cli.BoolFlag{Name: "again", Usage: "print the current unit again, moving nothing"},
			&cli.StringFlag{
				Name:  "show",
				Usage: "print one of ship's units by `NAME` (catchup, ci, judge...), moving nothing",
			},
			&cli.StringFlag{Name: "root", Usage: "the plugin root, else F10_PLUGIN_ROOT or CLAUDE_PLUGIN_ROOT"},
		},
		Action: runFlowNext,
	}
}

// nextRunner runs the binary itself for the reads an entry needs (pr checks,
// pr catchup), its output and exit code kept. Tests swap it.
var nextRunner = func(ctx context.Context, dir string, args ...string) (string, int) {
	self, err := os.Executable()
	if err != nil {
		return err.Error(), -1
	}

	return runIn(ctx, dir, self, args...)
}

// nextGit runs git for the tree check a change judge's guard needs.
var nextGit = func(ctx context.Context, dir string, args ...string) (string, int) {
	return runIn(ctx, dir, "git", args...)
}

func runIn(ctx context.Context, dir, name string, args ...string) (string, int) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir

	var out bytes.Buffer

	c.Stdout, c.Stderr = &out, &out

	err := c.Run()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), exitErr.ExitCode()
	}

	if err != nil {
		return out.String() + err.Error(), -1
	}

	return out.String(), 0
}

// A nextEnv is what one flow next call reads.
type nextEnv struct {
	t      *target.Target
	root   string // the plugin root, holding skills/ship/entries
	dir    string // the checkout, where the reads run
	driven bool
}

// A shown unit is one unit as printed.
type shownUnit struct {
	Entry  flow.Entry
	Index  int // the entry's place in the pipeline from 1, or 0 for the plan unit
	Of     int
	Unit   string
	Notes  []string // what the reads printed, and why the unit runs
	Judge  string   // "plan judge" or "change judge" for a judge entry
	Reread bool
}

func runFlowNext(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	root := cmp.Or(cmd.String("root"), os.Getenv("F10_PLUGIN_ROOT"), os.Getenv("CLAUDE_PLUGIN_ROOT"))
	if root == "" {
		return ui.Refuse(
			ui.ExitUsage,
			"pass --root, or run it through the plugin's bin/"+edition.CLI(),
			"flow next needs the plugin root",
		)
	}

	env := nextEnv{t: t, root: root, dir: t.Layout.CheckoutRoot, driven: cmd.Bool("driven")}

	if show := cmd.String("show"); show != "" {
		return env.print(cmd, nil, show, shownUnit{})
	}

	sid := state.Session()
	if sid == "" {
		return ui.Refuse(ui.ExitUsage, "run it inside an agent session, or set F10_SESSION_ID",
			"flow next keeps its place in the session's run state, and this call has no session")
	}

	if name := cmd.String("start"); name != "" {
		return env.start(ctx, cmd, name)
	}

	run, err := state.Load(state.Path(state.Dir(ctx), sid))
	if err != nil || run.Flow == "" || len(run.Pipeline) == 0 {
		return ui.Refuse(ui.ExitUsage, edition.CLI()+" flow next --start <flow> --task <id>",
			"flow next: no flow started in this session")
	}

	if cmd.Bool("again") {
		return env.again(cmd, run)
	}

	return env.advance(ctx, cmd, run)
}

// start resolves the flow under the pace, declares the pipeline and prints
// its first unit: the plan step when the flow plans and no plan is saved.
func (env nextEnv) start(ctx context.Context, cmd *cli.Command, name string) error {
	name = strings.ToLower(strings.TrimSpace(name))

	resolved, paceName, err := resolveEntries(ctx, env.t, name, cmd.String("pace"))
	if err != nil {
		return err
	}

	task := strings.ToUpper(cmd.String("task"))
	if task == "" {
		if r, err := state.Load(state.Path(state.Dir(ctx), state.Session())); err == nil {
			task = r.Task
		}
	}

	plans, entries := false, []facts.ResolvedEntry{}

	for i, e := range resolved {
		step := e.Parsed().Step

		switch {
		case step == "plan" && i == 0:
			plans = true
		case step == "finish" && i == len(resolved)-1:
		default:
			entries = append(entries, e)
		}
	}

	if cmd.String("kind") == "spike" || task != "" && planKind(env.t, task) == "spike" {
		if k := slices.IndexFunc(
			entries,
			func(e facts.ResolvedEntry) bool { return e.Parsed().Step == "implement" },
		); k >= 0 {
			entries = entries[:k+1]
		}
	}

	if len(entries) == 0 {
		return fmt.Errorf("flow %s runs no entry ship takes", name)
	}

	written := make([]string, len(entries))
	for i, e := range entries {
		written[i] = e.Parsed().Written()
	}

	at := 0

	if want := cmd.String("resume-at"); want != "" {
		if at, err = resumeIndex(written, want, cmd.Int("entry")); err != nil {
			return err
		}
	}

	planFirst := plans && task != "" && !env.t.Layout.StorageRoot.PlanLive(task) && at == 0

	run, err := statecmd.Write(ctx, "pipeline", written, func(r *state.Run) error {
		if err := r.SetPipeline(written); err != nil {
			return err
		}

		r.Flow, r.Pace = name, paceName
		if task != "" && r.Task == "" {
			r.Task = task
		}

		if planFirst {
			r.Unit = unitPlan
		}

		return nil
	})
	if err != nil {
		return err
	}

	if planFirst {
		return env.print(cmd, run, unitPlan, shownUnit{
			Unit: unitPlan,
			Of:   len(written),
			Notes: []string{
				"no plan is saved for " + task + ", so the flow's leading plan runs before its first entry",
			},
		})
	}

	// the badge walks to the resume point, each entry before it counted done
	for i := range at {
		if _, err := setRunning(ctx, written[i], ""); err != nil {
			return err
		}
	}

	return env.enter(ctx, cmd, run, at, nil)
}

// spikeCut is a pipeline cut after its implement entry, because a spike's
// code never leaves the machine.
func spikeCut(written []string) []string {
	if k := slices.IndexFunc(written, func(e string) bool { return flow.Parse(e).Step == "implement" }); k >= 0 {
		return written[:k+1]
	}

	return written
}

// resumeIndex is the place of the daemon's `resume at <entry> (entry n)`.
func resumeIndex(written []string, want string, n int) (int, error) {
	match := func(i int) bool {
		return written[i] == want || flow.Parse(written[i]).String() == flow.Parse(want).String()
	}

	if n > 0 {
		if n <= len(written) && match(n-1) {
			return n - 1, nil
		}

		return 0, fmt.Errorf("--resume-at %s --entry %d: entry %d of the flow is not %s", want, n, n, want)
	}

	for i := range written {
		if match(i) {
			return i, nil
		}
	}

	return 0, fmt.Errorf("--resume-at %s: the flow has no such entry (%s)", want, strings.Join(written, " "))
}

// advance moves past the unit printed last.
func (env nextEnv) advance(ctx context.Context, cmd *cli.Command, run *state.Run) error {
	if run.Unit == unitPlan {
		if run.Task != "" && !env.t.Layout.StorageRoot.PlanLive(run.Task) {
			return ui.Refuse(ui.ExitUsage, "save the plan as the plan step says, then run flow next again",
				"flow next: no plan is saved for %s yet", run.Task)
		}

		// the plan this run just wrote may make the task a spike, which
		// ends after implement
		if run.Task != "" && planKind(env.t, run.Task) == "spike" {
			if cut := spikeCut(run.Entries().Written()); len(cut) < len(run.Pipeline) {
				var err error
				if run, err = statecmd.Write(ctx, "pipeline", cut, func(r *state.Run) error {
					unit := r.Unit
					if err := r.SetPipeline(cut); err != nil {
						return err
					}

					r.Unit = unit

					return nil
				}); err != nil {
					return err
				}
			}
		}

		return env.enter(ctx, cmd, run, 0, nil)
	}

	i := run.At - 1
	if run.Ship != "running" || i < 0 || i >= len(run.Pipeline) {
		return ui.Refuse(
			ui.ExitUsage,
			"settle the stop first (the daemon's resume, or the step's next); "+edition.CLI()+" flow next --again reprints the unit",
			"flow next: ship is %s at %s, so the flow does not move on",
			cmp.Or(run.Ship, "not started"),
			cmp.Or(run.Leaf, "no entry"),
		)
	}

	entries := run.Entries()

	from := slices.Index(unitOrder, cmp.Or(run.Unit, unitStep)) + 1
	if u, notes, ok := env.nextUnit(ctx, entries, i, from); ok {
		run, err := statecmd.Write(ctx, "unit", []string{u}, func(r *state.Run) error {
			r.Unit = u

			return nil
		})
		if err != nil {
			return err
		}

		return env.print(cmd, run, u, env.shown(entries, i, u, notes))
	}

	return env.enter(ctx, cmd, run, i+1, nil)
}

// enter starts entry i: its badge, then the first unit that applies.
// Past the last entry, the flow is done.
func (env nextEnv) enter(ctx context.Context, cmd *cli.Command, run *state.Run, i int, notes []string) error {
	entries := run.Entries()
	if i >= len(entries) {
		return env.done(cmd, run)
	}

	u, unitNotes, _ := env.nextUnit(ctx, entries, i, 0)

	run, err := setRunning(ctx, entries[i].Written(), u)
	if err != nil {
		return err
	}

	return env.print(cmd, run, u, env.shown(entries, i, u, append(notes, unitNotes...)))
}

func setRunning(ctx context.Context, entry, unit string) (*state.Run, error) {
	return statecmd.Write(ctx, "set", []string{"ship", "running", entry}, func(r *state.Run) error {
		if err := r.Set("ship", "running", entry); err != nil {
			return err
		}

		r.Unit = unit

		return nil
	})
}

// nextUnit is the first unit of entry i from unitOrder[from:] that applies,
// with what the reads printed on the way. The step itself always applies, so
// only a start past it finds none.
func (env nextEnv) nextUnit(ctx context.Context, entries flow.Flow, i, from int) (string, []string, bool) {
	var notes []string

	for _, u := range unitOrder[min(from, len(unitOrder)):] {
		ok, note := env.applies(ctx, entries, i, u)
		if note != "" {
			notes = append(notes, note)
		}

		if ok {
			return u, notes, true
		}
	}

	return "", notes, false
}

// applies reports whether unit u runs for entry i, and the line that says why.
func (env nextEnv) applies(ctx context.Context, entries flow.Flow, i int, u string) (bool, string) {
	step := entries[i].Step

	switch u {
	case unitCI:
		if !slices.ContainsFunc(entries[:i], func(e flow.Entry) bool { return e.Step == "pr" }) {
			return false, ""
		}

		out, _ := nextRunner(ctx, env.dir, "pr", "checks", "--brief")
		line := firstLine(out, "checks:")

		if line == "" {
			// no open PR, or no host answer: only finish waits on checks
			return false, "checks: not read (" + strings.TrimSpace(
				strings.TrimPrefix(strings.TrimSpace(out), "f10:"),
			) + ")"
		}

		// the state is the line's second word, and a job's name only follows it
		words := strings.Fields(line)

		return len(words) > 1 && words[1] == forge.Red, line
	case unitCatchup:
		guarded := step == "implement" || step == "pr" || changeJudge(entries, i)
		if !guarded {
			return false, ""
		}

		if step == "judge" {
			if out, _ := nextGit(ctx, env.dir, "status", "--porcelain"); strings.TrimSpace(out) != "" {
				return false, "guard: skipped, the tree holds uncommitted work; a later pr entry's guard brings the base in"
			}
		}

		out, _ := nextRunner(ctx, env.dir, "pr", "catchup", "--guard", step)
		method := keyValue(out, "method")
		note := "guard: " + strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(out), "\n", "; ")), " ")

		switch {
		case method == "merge" || method == "rebase" || method == "onto":
			return true, note
		case step == "implement" && keyValue(out, "code") == "none":
			return true, note + " (the base has no code yet: the catchup unit's wait-or-proceed applies)"
		}

		return false, note
	case unitStep:
		return true, ""
	case unitResolve:
		return step == "review", ""
	}

	return false, ""
}

// changeJudge reports a judge entry after implement.
func changeJudge(entries flow.Flow, i int) bool {
	return entries[i].Step == "judge" &&
		slices.ContainsFunc(entries[:i], func(e flow.Entry) bool { return e.Step == "implement" })
}

func (env nextEnv) shown(entries flow.Flow, i int, u string, notes []string) shownUnit {
	s := shownUnit{Entry: entries[i], Index: i + 1, Of: len(entries), Unit: u, Notes: notes}

	if entries[i].Step == "judge" {
		s.Judge = "plan judge (before implement): blind, its yellow verdict revises the plan file"
		if changeJudge(entries, i) {
			s.Judge = "change judge (after implement): inline, it builds a yellow verdict's changes"
		}
	}

	return s
}

// again prints the unit the run is on, running no read and moving nothing.
func (env nextEnv) again(cmd *cli.Command, run *state.Run) error {
	if run.Unit == unitPlan {
		return env.print(cmd, run, unitPlan, shownUnit{Unit: unitPlan, Of: len(run.Pipeline), Reread: true})
	}

	i := run.At - 1
	if i < 0 || i >= len(run.Pipeline) {
		return ui.Refuse(ui.ExitUsage, edition.CLI()+" flow next", "flow next --again: the run is on no entry yet")
	}

	u := cmp.Or(run.Unit, unitStep)
	s := env.shown(run.Entries(), i, u, nil)
	s.Reread = true

	return env.print(cmd, run, u, s)
}

func (env nextEnv) done(cmd *cli.Command, run *state.Run) error {
	var b strings.Builder

	fmt.Fprintf(&b, "=== %s flow next: done ===\n", edition.CLI())
	fmt.Fprintf(
		&b,
		"flow: done - %s ran its %d entries (%s)\n",
		run.Flow,
		len(run.Pipeline),
		strings.Join(run.Entries().Written(), " "),
	)

	if run.Task != "" && planKind(env.t, run.Task) == "spike" {
		b.WriteString("spike: the flow ends after implement; the shipment is the spike report\n")
	}

	b.WriteString(
		"next: the ship skill's Lore and Report back, then `" + edition.Script("state.sh") +
			" set ship done`, then the final report (its Exit)\n",
	)

	_, err := fmt.Fprint(cmd.Root().Writer, b.String())

	return err
}

// print writes one unit: its header, then the overlays of the steps its
// entry file carries. The file's text and each step's procedure follow.
func (env nextEnv) print(cmd *cli.Command, run *state.Run, u string, s shownUnit) error {
	// a unit names its entry file, and the step unit the entry's own step
	file := u
	if u == unitStep {
		file = s.Entry.Step
	}

	text, err := os.ReadFile(filepath.Join(env.root, "skills", shipSkill, edition.EntriesDir, file+".md"))
	projectStep := errors.Is(err, os.ErrNotExist) && u == unitStep

	switch {
	case projectStep:
		text = nil
	case err != nil:
		return ui.Refuse(ui.ExitUsage, "pass one of: "+strings.Join(entryNames(env.root), ", "),
			"flow next: ship has no unit %s in %s", file, env.root)
	}

	steps := edition.CarriedSteps(text)
	if projectStep {
		steps = []string{file}
	}

	var head strings.Builder

	fmt.Fprintf(&head, "=== %s flow next: %s ===\n", edition.CLI(), unitTitle(s, file))

	if run != nil && s.Index > 0 {
		fmt.Fprintf(&head, "entry: %s (%d of %d)\n", s.Entry.Written(), s.Index, s.Of)
	}

	if dials := env.dials(run, s); dials != "" {
		fmt.Fprintf(&head, "dials: %s\n", dials)
	}

	if s.Judge != "" && u == unitStep {
		fmt.Fprintf(&head, "judge: %s\n", s.Judge)
	}

	for _, n := range s.Notes {
		fmt.Fprintln(&head, n)
	}

	if s.Reread {
		fmt.Fprintln(&head, "reprinted: nothing was read or moved")
	}

	overlays, paths := env.overlays(steps)
	if projectStep && overlays == "" {
		return fmt.Errorf("flow next: %s has no step in ship and no overlay in %s, so nothing says how to run it",
			file, strings.Join(layerDirs(env.t), ", "))
	}

	procedures := env.profiles(run, steps) + env.procedures(run, s, steps)

	tail := fmt.Sprintf("=== end %s flow next ===\nnext: do this unit's work, then run `%s flow next%s`.\n",
		edition.CLI(), edition.CLI(), drivenFlag(env.driven))
	if run == nil || s.Reread {
		tail = fmt.Sprintf("=== end %s flow next ===\n", edition.CLI())
	}

	parts := []string{head.String(), overlays, string(text), procedures, tail}
	if len(strings.Join(parts, "\n")) > preamble.InlineLimit && overlays != "" {
		parts[1] = "--- overlays not printed ---\nThe unit is too long to print with its overlays. Read each before the step: " +
			strings.Join(
				paths,
				", ",
			) + "\n"
	}

	if len(strings.Join(parts, "\n")) > preamble.InlineLimit {
		parts[3] = "--- procedure not printed ---\nRun `" + edition.CLI() + " workbook " + workbook.StepPrefix + "<step>` for: " +
			strings.Join(
				steps,
				", ",
			) + "\n"
	}

	_, err = fmt.Fprint(
		cmd.Root().Writer,
		strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "\n"),
	)

	return err
}

func drivenFlag(driven bool) string {
	if driven {
		return " --driven"
	}

	return ""
}

func unitTitle(s shownUnit, file string) string {
	switch s.Unit {
	case unitPlan:
		return "plan (before the flow's first entry)"
	case unitCatchup:
		return "catchup guard before " + s.Entry.Written()
	case unitCI:
		return "ci on red checks before " + s.Entry.Written()
	case unitResolve:
		return "resolve after " + s.Entry.Written()
	case unitStep:
		return s.Entry.Written()
	}

	return file
}

// dials are the entry's pace dials as `f10 flow <name>` prints them.
func (env nextEnv) dials(run *state.Run, s shownUnit) string {
	if run == nil || s.Unit != unitStep || run.Flow == "" {
		return ""
	}

	resolved, _, err := resolveEntries(context.Background(), env.t, run.Flow, run.Pace)
	if err != nil {
		return ""
	}

	for _, e := range resolved {
		if e.Parsed().String() == s.Entry.String() && len(e.Dials) > 0 {
			return dialsShown(e.Dials)
		}
	}

	return ""
}

// overlays are each layer's overlay of each step, main's first, and their
// paths for a unit too long to print them.
func (env nextEnv) overlays(steps []string) (string, []string) {
	var (
		b     strings.Builder
		paths []string
	)

	for _, dir := range layerDirs(env.t) {
		for _, s := range steps {
			p := filepath.Join(dir, s+".md")

			data, err := os.ReadFile(p) //nolint:gosec // a project's own instructions file
			if err != nil {
				continue
			}

			paths = append(paths, p)
			fmt.Fprintf(&b, "--- overlay: %s.md (%s) ---\n%s\n", s, dir, strings.TrimRight(string(data), "\n"))
		}
	}

	return b.String(), paths
}

func layerDirs(t *target.Target) []string {
	var dirs []string
	// an edition's overlays are inlined in the step, so its layer holds none
	for _, l := range t.Layout.ProjectLayers() {
		dirs = append(dirs, l.Dir)
	}

	return dirs
}

// profiles are the agent profile lines of the unit's steps that spawn a
// subagent, as the project load prints them. The steps read the model and
// effort for their Agent tool call from these lines.
func (env nextEnv) profiles(run *state.Run, steps []string) string {
	pace, kind := "", ""
	if run != nil {
		pace = run.Pace
		if run.Task != "" {
			kind = planKind(env.t, run.Task)
		}
	}

	m, err := projectload.AgentMap(context.Background(), env.t, pace, "")
	if err != nil {
		return ""
	}

	var b strings.Builder

	for _, l := range projectload.StepAgentLines(m, steps, kind) {
		if l.Reach != projectload.AgentReachNone {
			b.WriteString(l.String() + "\n")
		}
	}

	if b.Len() == 0 {
		return ""
	}

	return "--- agent profiles ---\n" + b.String() + "\n"
}

// procedures are the workbook's procedure for each step, filled in for this
// run. A project-defined step has none.
func (env nextEnv) procedures(run *state.Run, s shownUnit, steps []string) string {
	f := workbook.FromEffective(edition.Process(), env.t.Effective, env.t.Layout.StorageRoot.Path())

	a := workbook.Args{Driven: env.driven}
	if run != nil {
		a.Task, a.Flow, a.Pace = run.Task, run.Flow, run.Pace
		// a reread outside a walk has no entry to name
		if s.Index > 0 {
			a.Entry = s.Entry.Written()
		}
		if a.Task != "" {
			a.Kind = planKind(env.t, a.Task)
		}
	}

	var parts []string

	for _, s := range steps {
		p, err := workbook.Lookup(workbook.StepPrefix+s, f, a)
		if err != nil {
			continue
		}

		parts = append(parts, workbook.Render(p, f))
	}

	if len(parts) == 0 {
		return ""
	}

	return "--- procedure ---\n" + strings.Join(parts, "\n")
}

func entryNames(root string) []string {
	found, _ := filepath.Glob(filepath.Join(root, "skills", shipSkill, edition.EntriesDir, "*.md"))

	names := make([]string, 0, len(found))
	for _, f := range found {
		names = append(names, strings.TrimSuffix(filepath.Base(f), ".md"))
	}

	return names
}

// resolveEntries is the named flow under the run's pace, each entry with its
// dials and the entries the pace skips left out, as `f10 flow <name>` lists it.
func resolveEntries(ctx context.Context, t *target.Target, name, pace string) ([]facts.ResolvedEntry, string, error) {
	run, err := runplan.ResolveRun(ctx, t.Effective, runplan.RunInput{
		Pace:   pace,
		Main:   cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Branch: gitx.CurrentBranch(ctx, t.Layout.CheckoutRoot),
	})
	if err != nil {
		return nil, "", err
	}

	if _, err := runplan.PacedFlow(t.Effective, "", name); err != nil {
		return nil, "", err
	}

	v := runplan.PacedFlowsView(t.Effective, t.Effective.PaceSet, run.Pace)

	i := slices.IndexFunc(v.Flows, func(r runplan.FlowRow) bool { return strings.EqualFold(r.Name, name) })
	if i < 0 {
		return nil, "", fmt.Errorf("no flow %s", name)
	}

	row := v.Flows[i]
	if row.Broken != "" {
		return nil, "", errors.New(row.Broken)
	}

	var out []facts.ResolvedEntry

	if row.Resolved == nil {
		for _, e := range flow.Zip(row.Entries, row.Labels) {
			out = append(
				out,
				facts.ResolvedEntry{Entry: e.String(), Declared: e.String(), Step: e.Step, Label: e.Label},
			)
		}

		return out, v.Pace, nil
	}

	for _, e := range row.Resolved.Entries {
		if e.Skipped == "" {
			out = append(out, e)
		}
	}

	return out, v.Pace, nil
}

// planKind is the saved plan's Kind line, "" for a feature or no plan.
func planKind(t *target.Target, task string) string {
	h, err := storage.ReadPlanHeader(t.Layout.StorageRoot.Plan(task))
	if err != nil {
		return ""
	}

	return h.Kind
}

// firstLine is the first line of out that starts with prefix.
func firstLine(out, prefix string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return strings.TrimSpace(line)
		}
	}

	return ""
}

// keyValue is a `key: value` line's value.
func keyValue(out, key string) string {
	v, _ := strings.CutPrefix(firstLine(out, key+":"), key+":")

	return strings.TrimSpace(v)
}
