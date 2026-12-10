// Package preamble builds what a skill's `!` facts line injects before the
// model's first turn: the forward check, the task, and the project load. The
// project load is the repo's facts and the overlays of the carried steps.
// The steps, conventions and modes are in the built skill itself.
package preamble

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

// InlineLimit keeps the injected text under Claude Code's 30,000-character
// cap, past which it spills to a file the model must read.
const InlineLimit = 29_000

// A Runner runs a command and returns its stdout and stderr together, and
// its exit code; err is only for a command that could not start.
type Runner func(ctx context.Context, dir, name string, args ...string) (string, int, error)

// Env is what one preamble reads.
type Env struct {
	Root     string // the plugin root: bin/ and the built skills
	Self     string // the f10 binary, for the verbs the preamble runs
	Cwd      string
	StateDir string
	Session  string
	Skill    string // without the f10: prefix
	Args     string
	Now      time.Time
	Run      Runner
	// Storage is the project's storage root, where saved plans are read. It
	// is empty when no project was found, which reads as no plan.
	Storage storage.Root
	// FlowByArea reports whether project.md maps areas to flows, so ship
	// cannot know its flow before investigate.
	FlowByArea bool
	// NoHandover is a call that got no arguments from the hook, which a
	// skill given arguments cannot tell from one given none.
	NoHandover bool
	// Claimed is the edition project.md's `edition:` names, "" for none.
	Claimed string
}

// anyEdition is the argument that runs a skill past another edition's claim.
const anyEdition = "--any-edition"

// forwarding are the skills modes/forward.md applies to.
var forwarding = []string{"plan", "ship", "ci"}

// Args is a skill's argument as the preamble reads it.
type Args struct {
	Raw     string
	Driven  bool
	Paced   bool // explain only: one beat per turn (modes/paced.md)
	Help    bool
	DryRun  bool
	Flow    string // a leading `name:` word
	Pace    string
	Subject string   // the first word left, the task id or the description's first word
	Words   []string // what is left, the subject first
	// Lead is the lead task's id as `f10 task read` printed it, so a number
	// or a url subject still finds its saved plan
	Lead string
	// Read is every member's id as the task read printed it, lead first. It
	// is nil when the read did not name each member once
	Read []string
	// AnyEdition is the user's go-ahead to run in a repo another edition
	// claims. Like --driven, it holds for the whole chain.
	AnyEdition bool
}

// ParseArgs reads the argument up to a chained `&&`; --driven counts anywhere,
// because driven mode holds for the whole chain.
func ParseArgs(raw string) Args {
	a := Args{Raw: strings.TrimSpace(raw)}
	head, _, _ := strings.Cut(a.Raw, "&&")
	a.Driven = slices.Contains(strings.Fields(a.Raw), "--driven")
	a.AnyEdition = slices.Contains(strings.Fields(a.Raw), anyEdition)

	fields := strings.Fields(head)
	for i := 0; i < len(fields); i++ {
		switch w := fields[i]; {
		case w == "--driven", w == anyEdition:
		case w == "--paced":
			a.Paced = true
		case w == "--help":
			a.Help = true
		case w == "--dry-run":
			a.DryRun = true
		case w == "--pace" && i+1 < len(fields):
			i++
			a.Pace = fields[i]
		case len(a.Words) == 0 && a.Flow == "" && strings.HasSuffix(w, ":") && len(w) > 1 && !strings.Contains(w, "/"):
			a.Flow = strings.TrimSuffix(w, ":")
		default:
			a.Words = append(a.Words, w)
		}
	}

	if len(a.Words) > 0 {
		a.Subject = a.Words[0]
	}

	return a
}

// TaskIDs are the subject's task ids when it names a task or a bundle, else
// nil. A first word reads as the hook's seed reads it (taskid.IsWord), so
// `x86-64 builds crash` stays a description.
func (a Args) TaskIDs() []string {
	if a.Subject == "" || a.PlanFile() {
		return nil
	}

	var ids []string

	for part := range strings.SplitSeq(a.Subject, "+") {
		number := strings.TrimPrefix(part, "#")
		if !taskid.IsWord(part) && !taskid.IsNumber(number) && !strings.HasPrefix(part, "https://") {
			return nil
		}

		ids = append(ids, part)
	}

	return ids
}

// PlanFile is a subject that names a saved plan, which ship runs with no fetch.
func (a Args) PlanFile() bool { return strings.HasSuffix(a.Subject, ".md") }

// freeText is an argument that is a description, which capture makes a task.
func (a Args) freeText() bool { return len(a.Words) > 0 && !a.PlanFile() && a.TaskIDs() == nil }

// Build is the injected text. It never fails: a failure is the failure
// block of conventions/core.md, which the skill stops on.
func Build(ctx context.Context, env Env) string {
	a := ParseArgs(env.Args)

	var b strings.Builder

	fmt.Fprintf(&b, "=== "+edition.CLI()+" preamble: "+edition.SkillPrefix()+"%s %s ===\n", env.Skill, a.Raw)

	if env.NoHandover {
		fmt.Fprintf(&b, "preamble: no arguments reached it, so it ran as for none and skipped the forward check. "+
			"If the skill was given arguments, run `"+edition.CLI()+" preamble %s -- <the arguments>` as your first call "+
			"and follow its text instead of this one.\n", env.Skill)
	}

	if a.Help || a.DryRun {
		b.WriteString("preamble: nothing loaded, because --help and --dry-run load only what " +
			"conventions/core.md says.\n")

		return b.String()
	}

	// before anything runs: a forward, a task read or a badge would act in a
	// repo the user may mean to work with its own edition
	if claimed, stop := editionGate(env, a, &b); stop {
		return claimed
	}

	ids := a.TaskIDs()

	if len(ids) > 0 && slices.Contains(forwarding, env.Skill) {
		out, code, err := env.Run(
			ctx,
			env.Cwd,
			env.Self,
			"forward",
			a.Subject,
			edition.SkillPrefix()+env.Skill+" "+a.Raw,
		)

		switch {
		case err == nil && code == 0:
			_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "clear")
			b.WriteString("forward: another worktree holds the task, and the command went to its agent.\n")
			b.WriteString("Print the output below in a fenced yaml block, then stop. Nothing else runs here.\n\n")
			b.WriteString(out)

			return b.String()
		case err == nil && code == 3:
			b.WriteString("forward: checked - the task is here, so the skill runs in this session.\n")
		default:
			return failure(
				ctx,
				env,
				&b,
				edition.CLI()+" forward "+a.Subject,
				errText(out, code, err),
				"nothing was loaded",
				"check the task's workspace with `"+edition.CLI()+" status "+a.Subject+"`, then run the skill again",
			)
		}
	}

	var sections []string

	if (env.Skill == "plan" || env.Skill == "ship") && len(ids) > 0 {
		// a bundle is read whole: separate ids would read only the first
		out, code, err := env.Run(ctx, env.Cwd, env.Self, "task", "read", strings.Join(ids, "+"))

		switch {
		case err == nil && code == 0:
			a.Lead = headerID(out)
			if read := headerIDs(out); len(read) == len(ids) {
				a.Read = read
			}
			if url := firstURL(out); url != "" {
				_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "task", cmpOr(a.Lead, ids[0]), url)
			}

			sections = append(sections, "=== "+edition.CLI()+" task (the fetch step's point 1, already run) ===\n"+out)

			if plans := bundlePlans(env, a, ids); plans != "" {
				sections = append(sections, plans)
			}
		default:
			// a tracker only the project's fetch adapter reads is not a failure
			sections = append(sections, "=== "+edition.CLI()+" task: not read ===\n"+
				"`"+edition.CLI()+" task read` could not read it ("+strings.TrimSpace(errText(out, code, err))+
				"), so run the fetch step's point 1 yourself.\n")
		}
	}

	steps := StepsFor(ctx, env, a)
	loader := filepath.Join(env.Root, "bin", "f10-load-project.sh")

	project, _, err := env.Run(ctx, env.Cwd, loader, steps...)
	if err != nil {
		return failure(ctx, env, &b, "f10-load-project.sh "+strings.Join(steps, " "), err.Error(),
			"the project load was not printed", "run `"+edition.CLI()+" doctor` and check the plugin install")
	}

	// the procedure counts toward the limit, because it prints in the same output
	proc := procedure(ctx, env, a, ids)

	if b.Len()+len(strings.Join(append(sections, project, proc), "\n")) > InlineLimit && len(steps) > 0 {
		// only overlays make it this long: print the facts, and name the files
		if facts, _, err := env.Run(ctx, env.Cwd, loader); err == nil {
			project = facts + overlaysNote(steps)
		}
	}

	sections = append(sections, project)

	if proc != "" {
		sections = append(sections, proc)
	}

	if status := planOpens(env, a, ids); status != "" {
		_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", "plan", status)
	}

	b.WriteString("preamble: the project load follows; do not run it again.\n\n")
	b.WriteString(strings.Join(sections, "\n"))
	b.WriteString("\n=== end " + edition.CLI() + " preamble ===\n")

	record(env, sections, nil)

	return b.String()
}

// editionGate stops a skill in a repo whose project.md names another
// edition, until the user confirms. A driven run never stops, because the
// start that launched it was the gate. A confirmation lasts the session.
func editionGate(env Env, a Args, b *strings.Builder) (string, bool) {
	running := edition.Process()

	claim, differs := edition.Claim(env.Claimed, running)
	if !differs || a.Driven {
		return "", false
	}

	if a.AnyEdition {
		_ = state.ConfirmEdition(env.StateDir, env.Session, claim.Name())
	}

	if a.AnyEdition || state.EditionConfirmed(env.StateDir, env.Session, claim.Name()) {
		fmt.Fprintf(b, "edition: this repo uses the %s edition; running as %s, as the user confirmed.\n",
			claim.Name(), running.Name())

		return "", false
	}

	// a chain's later skills move to the claim's prefix too, else they hit the gate again
	suggested := strings.ReplaceAll(a.Raw, running.SkillPrefix(), claim.SkillPrefix())

	// with no hand-over the arguments are unknown here, so the rerun names their place
	given := a.Raw
	if env.NoHandover && given == "" {
		given = "<the arguments>"
	}

	fmt.Fprintf(b, "edition: this repo uses the %s edition, and this is %s. Nothing was loaded and nothing ran.\n",
		claim.Name(), running.Name())
	fmt.Fprintf(b, "Ask the user once, with AskUserQuestion where this skill allows it, "+
		"else as one question in chat that ends the turn: "+
		"[use %s - stop here | go on with %s - the shared .f10/ format lets it continue the task].\n",
		strings.TrimSpace(claim.Skill(env.Skill)+" "+suggested), running.Name())
	// one quoted word, because the shell would run a chain's && itself
	args := "'" + strings.ReplaceAll(strings.TrimSpace(given+" "+anyEdition), "'", `'\''`) + "'"
	fmt.Fprintf(b, "On go on, run `%s preamble %s -- %s` as your next call "+
		"and follow its text instead of this one. Otherwise stop.\n",
		running.CLI(), env.Skill, args)

	return b.String(), true
}

// procedure is the skill's workbook procedure for this run, printed beside
// the facts so the mechanics load with the skill and cost no turn of their
// own. A workbook that cannot answer leaves it out, and conventions/core.md
// names the command to run instead.
func procedure(ctx context.Context, env Env, a Args, ids []string) string {
	args := []string{"workbook", env.Skill}
	if len(ids) > 0 {
		args = append(args, "--task", cmpOr(a.Lead, ids[0]))
	}

	if a.Driven {
		args = append(args, "--driven")
	}

	if env.Skill == "ship" {
		if a.Flow != "" {
			args = append(args, "--flow", a.Flow)
		}

		if a.Pace != "" {
			args = append(args, "--pace", a.Pace)
		}
	}

	out, code, err := env.Run(ctx, env.Cwd, env.Self, args...)
	if err != nil || code != 0 {
		return ""
	}

	return "=== " + edition.CLI() + " procedure (" + edition.CLI() + " " + strings.Join(args, " ") + ") ===\n" + out
}

// A Record is one delivered preamble: the words it handed the model, and the
// plugin files those words came from, none now that the built skill carries
// the plugin's prose.
type Record struct {
	Skill string   `json:"skill"`
	Words int      `json:"words"`
	Files []string `json:"files"`
}

// RecordExt names the per-session log of delivered preambles. The text never
// reaches a transcript (a typed skill's ! line runs before the model), so the
// eval runner counts a run's loaded words from this log.
const RecordExt = ".preamble.jsonl"

func record(env Env, sections, files []string) {
	if env.StateDir == "" {
		return
	}

	words := len(strings.Fields(strings.Join(sections, "\n")))

	line, err := json.Marshal(Record{Skill: env.Skill, Words: words, Files: files})
	if err != nil {
		return
	}

	path := filepath.Join(env.StateDir, sanitize(cmpOr(env.Session, "nosession"))+RecordExt)

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()

	_, _ = f.Write(append(line, '\n'))
}

// overlaysNote stands in for overlays too long to print inline. They are the
// project's own files, so the model reads them where they are.
func overlaysNote(steps []string) string {
	return "\n--- overlays not printed ---\n" +
		"The overlays are too long to print here. For each of these steps, Read `<step>.md` in every layer " +
		"the `instructions files:` line names, main's first, and apply it after the step it extends: " +
		strings.Join(steps, ", ") + ".\n"
}

// members is the bundle's ids as plans are named, the lead as the task read
// printed it, so a number or a url subject still finds its saved plan.
func members(a Args, ids []string) []string {
	if len(a.Read) == len(ids) {
		return a.Read
	}

	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strings.ToUpper(id)
	}

	out[0] = strings.ToUpper(cmpOr(a.Lead, ids[0]))

	return out
}

// bundlePlans tells ship and plan which plans a bundle holds when its members
// were planned one by one, since the lead's plan then covers only the lead.
// A bundle planned whole, or not at all, gets nothing.
func bundlePlans(env Env, a Args, ids []string) string {
	b := env.Storage.BundlePlans(members(a, ids))
	if !b.Several() || env.Skill == "plan" && len(b.Unplanned) == 0 {
		return ""
	}

	var w strings.Builder

	w.WriteString("=== " + edition.CLI() + " plans (bundle) ===\n" +
		"The members were planned one by one, so no plan covers the whole bundle. ")

	if env.Skill == "plan" {
		w.WriteString("These plans are saved; leave each as it is:\n")
	} else {
		w.WriteString("Build every member's plan in member order, lead first, in this worktree, " +
			"and leave each file as written. These plans are saved:\n")
	}

	for _, id := range b.Plans {
		fmt.Fprintf(&w, "- %s: %s\n", id, env.Storage.Plan(id))
	}

	if len(b.Unplanned) > 0 {
		fmt.Fprintf(&w, "Members with no plan of their own, to plan first, each in its own file %s: %s.\n",
			env.Storage.Plan("<ID>"), strings.Join(b.Unplanned, ", "))
	}

	return w.String()
}

// StepsFor is the steps whose overlays the project load prints: the steps
// the built skill's SKILL.md carries. Ship's flow entries load their own
// overlays one unit at a time, through `flow next`.
func StepsFor(_ context.Context, env Env, _ Args) []string {
	return CarriedSteps(env.Root, env.Skill)
}

// CarriedSteps reads the steps a built skill carries from its label lines.
// A skill read from the source, not a build, carries none.
func CarriedSteps(root, skill string) []string {
	text, err := os.ReadFile(filepath.Join(root, "skills", skill, "SKILL.md"))
	if err != nil {
		return nil
	}

	return edition.CarriedSteps(text)
}

// planOpens is the status the plan phase opens with, so no step types it.
// A plan given a task opens running, and so does a ship with no plan file.
// A ship that reuses a plan file opens prior. A ship chained after a plan in
// this session keeps the done the hook carried over. A description captures
// first, and the hook opens plan once the task exists.
func planOpens(env Env, a Args, ids []string) string {
	switch {
	case env.Skill == "plan" && !a.freeText():
		return "running"
	case env.Skill != "ship" || len(ids) == 0:
		return ""
	}

	if r, ok := state.LoadOrFresh(env.StateDir, env.Session); ok && r.Plan != state.Upcoming {
		return ""
	}

	if env.Storage.PlanLive(members(a, ids)[0]) {
		return "prior"
	}

	return "running"
}

// failure is the failure block. It also marks the run's phase failed, so a
// driven agent that stops on it reads as failed, not as a stall.
func failure(ctx context.Context, env Env, b *strings.Builder, what, errMsg, stateRow, next string) string {
	fmt.Fprintf(b, "\nf10 · %s FAILED\n\n", env.Skill)
	fmt.Fprintf(b, "what failed     the skill's preamble: %s\n", what)
	fmt.Fprintf(b, "error           %s\n", strings.TrimSpace(errMsg))
	b.WriteString("completed       nothing\n")
	fmt.Fprintf(b, "state           %s\n", stateRow)
	fmt.Fprintf(b, "next            %s\n\n", next)
	b.WriteString("Print this block as the report and stop, as conventions/core.md says.\n")

	if phase := failedPhase(env); phase != "" {
		_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", phase, "failed")
		_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "note", "the skill's preamble: "+what+" failed", next)
	}

	return b.String()
}

// failedPhase is the phase this session's run has running, else the phase
// the skill opens: the hook's seed opens none for a ship given a task id.
// A skill that opens no phase has no run to mark.
func failedPhase(env Env) string {
	if env.StateDir == "" || env.Session == "" {
		return ""
	}

	if r, ok := state.LoadOrFresh(env.StateDir, env.Session); ok {
		for _, p := range state.Phases {
			if r.Status(p) == "running" {
				return p
			}
		}
	}

	switch {
	case env.Skill == "debug":
		return "capture"
	case state.OpensPhase(env.Skill):
		return env.Skill
	}

	return ""
}

// headerID is the id in the `# <ID>: <title>` line `f10 task read` opens
// with, else "".
// headerIDs is every `# <ID>: <title>` line's id, in order: a bundle's read
// prints one per member, so a rider typed as a number or a url finds its plan.
func headerIDs(out string) []string {
	var ids []string

	for line := range strings.SplitSeq(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "# "); ok {
			if id, _, found := strings.Cut(rest, ":"); found && taskid.IsWord(id) {
				ids = append(ids, id)
			}
		}
	}

	return ids
}

func headerID(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "# "); ok {
			id, _, found := strings.Cut(rest, ":")
			if found && taskid.IsWord(id) {
				return id
			}

			return ""
		}
	}

	return ""
}

func errText(out string, code int, err error) string {
	if err != nil {
		return err.Error()
	}

	return fmt.Sprintf("exit %d: %s", code, strings.TrimSpace(out))
}

// firstURL is the first http(s) url in the text, the task's on f10 task read's
// header line.
func firstURL(s string) string {
	i := strings.Index(s, "https://")
	if i < 0 {
		i = strings.Index(s, "http://")
	}

	if i < 0 {
		return ""
	}

	end := strings.IndexAny(s[i:], " \t\n)")
	if end < 0 {
		return s[i:]
	}

	return s[i : i+end]
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}

		return '_'
	}, s)
}
