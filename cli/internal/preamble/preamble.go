// Package preamble builds what a skill's `!` line injects before the model's
// first turn, each load of which used to cost a turn. Claude Code 2.1.332
// spills injected output over 30,000 characters to a file, hence the parts.
package preamble

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

const (
	// InlineLimit keeps the injected text under Claude Code's 30,000-character cap.
	InlineLimit = 29_000
	// PartLimit keeps a part under the Read tool's default token limit.
	PartLimit = 50_000
	// partLines keeps a part under the Read tool's default line limit.
	partLines = 1_800
)

// A Runner runs a command and returns its stdout and stderr together, and
// its exit code; err is only for a command that could not start.
type Runner func(ctx context.Context, dir, name string, args ...string) (string, int, error)

// Env is what one preamble reads.
type Env struct {
	Root     string // the plugin root: bin/, modes/, conventions/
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
}

// forwarding are the skills modes/forward.md applies to.
var forwarding = []string{"plan", "ship", "ci"}

// Loads mirrors each skill's Run block: the steps its first load names. A
// layout test pins every entry to its SKILL.md, so the two cannot drift.
var Loads = map[string][]string{
	"audit":      {"audit", "capture"},
	"brainstorm": {"brainstorm"},
	"capture":    {"capture"},
	"catchup":    {"catchup"},
	"ci":         {"ci", "catchup"},
	"cleanup":    {"cleanup"},
	"debug":      {"debug", "capture", "fetch", "investigate", "plan"},
	"demo":       {"demo"},
	"explain":    {"explain"},
	"handoff":    {"handoff"},
	"judge":      {"judge"},
	"plan":       {"fetch", "investigate", "plan"},
	"resolve":    {"review", "resolve"},
	"review":     {"review"},
	"standup":    {"standup"},
	"ship":       {"fetch"},
}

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
}

// ParseArgs reads the argument up to a chained `&&`; --driven counts anywhere,
// because driven mode holds for the whole chain.
func ParseArgs(raw string) Args {
	a := Args{Raw: strings.TrimSpace(raw)}
	head, _, _ := strings.Cut(a.Raw, "&&")
	a.Driven = slices.Contains(strings.Fields(a.Raw), "--driven")

	fields := strings.Fields(head)
	for i := 0; i < len(fields); i++ {
		switch w := fields[i]; {
		case w == "--driven":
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
// block of conventions/failure.md, which the skill stops on.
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
		b.WriteString("preamble: nothing loaded, because --help and --dry-run load only what their mode file says.\n")

		return b.String()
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

	conv, ok := conventions(ctx, env)
	loadsConventions := ok && conv != nil

	if ok {
		sections = append(sections, conv...)
	} else {
		return failure(ctx, env, &b, "the conventions load", strings.Join(conv, "\n"), "nothing was loaded",
			"run `"+edition.CLI()+" doctor` and check the plugin install")
	}

	if a.Driven {
		if txt, err := os.ReadFile(filepath.Join(env.Root, "modes", "driven.md")); err == nil {
			sections = append(sections, "=== "+edition.CLI()+" mode: driven ===\n"+string(txt))
		}
	}

	if a.Paced && env.Skill == "explain" {
		if txt, err := os.ReadFile(filepath.Join(env.Root, "modes", "paced.md")); err == nil {
			sections = append(sections, "=== "+edition.CLI()+" mode: paced ===\n"+string(txt))
		}
	}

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
	if len(steps) > 0 {
		out, _, err := env.Run(ctx, env.Cwd, filepath.Join(env.Root, "bin", "f10-load-project.sh"), steps...)
		if err != nil {
			return failure(ctx, env, &b, "f10-load-project.sh "+strings.Join(steps, " "), err.Error(),
				"the conventions were not loaded", "run `"+edition.CLI()+" doctor` and check the plugin install")
		}

		sections = append(sections, out)
	}

	if env.Skill == "plan" && !a.freeText() {
		_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", "plan", "running")
	}

	out, delivered := deliver(&b, env, sections)
	if delivered && loadsConventions {
		markConventions(env)
	}

	if delivered {
		record(env, sections, loadedFiles(env, conv, a, steps))
	}

	return out
}

// A Record is one delivered preamble: the words it handed the model, inline
// or in parts, and the plugin files those words came from.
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

// loadedFiles names the plugin files a preamble carried, relative to the
// root. They are the conventions its load's carries line lists, a mode file
// and the steps.
func loadedFiles(env Env, conv []string, a Args, steps []string) []string {
	var files []string

	if len(conv) > 0 {
		for line := range strings.Lines(conv[0]) {
			if rest, ok := strings.CutPrefix(line, "carries:"); ok {
				for name := range strings.FieldsSeq(rest) {
					files = append(files, "conventions/"+name+".md")
				}

				break
			}
		}
	}

	if a.Driven {
		files = append(files, "modes/driven.md")
	}

	if a.Paced && env.Skill == "explain" {
		files = append(files, "modes/paced.md")
	}

	for _, s := range steps {
		if _, err := os.Stat(filepath.Join(env.Root, "steps", s+".md")); err == nil {
			files = append(files, "steps/"+s+".md")
		}
	}

	return files
}

// markConventions records that the session holds the conventions, once the
// text that carries them is printed or written; a failure before that leaves
// the next skill to load them again.
func markConventions(env Env) {
	if env.Session == "" || env.StateDir == "" || os.MkdirAll(env.StateDir, 0o750) != nil {
		return
	}

	marker := filepath.Join(env.StateDir, sanitize(env.Session)+".conventions")
	_ = os.WriteFile(marker, []byte(strconv.FormatInt(env.Now.Unix(), 10)+"\n"), 0o600)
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

// StepsFor is the steps the preamble loads for this call.
func StepsFor(ctx context.Context, env Env, a Args) []string {
	switch env.Skill {
	case "plan":
		if a.freeText() {
			return []string{"capture", "fetch", "investigate", "plan"}
		}
	case "resolve":
		if slices.Contains(a.Words, "ci") {
			return []string{"review", "resolve", "review-ci"}
		}
	case "ship":
		return shipSteps(ctx, env, a)
	}

	return Loads[env.Skill]
}

// shipSteps preloads what ship runs before its first `pr`: later entries load
// one at a time, because the whole flow would pass what three Reads take.
func shipSteps(ctx context.Context, env Env, a Args) []string {
	ids := a.TaskIDs()

	var steps []string

	switch {
	case a.PlanFile():
		steps = nil
	case a.freeText():
		steps = []string{"capture", "fetch", "investigate", "plan"}
	case len(ids) > 0 && env.Storage.BundlePlans(members(a, ids)).Planned():
		steps = []string{"fetch"}
	default:
		steps = []string{"fetch", "investigate", "plan"}
	}

	if a.Flow == "" && env.FlowByArea {
		return steps
	}

	args := []string{"flow", cmpOr(a.Flow, "default")}
	if a.Pace != "" {
		args = append(args, "--pace", a.Pace)
	}

	out, code, err := env.Run(ctx, env.Cwd, env.Self, args...)
	if err != nil || code != 0 {
		return steps
	}

	add := func(s ...string) {
		for _, x := range s {
			if !slices.Contains(steps, x) {
				steps = append(steps, x)
			}
		}
	}

	for i, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || i == 0 && strings.HasPrefix(line, "pace") || strings.Contains(line, "skipped") {
			continue
		}

		e := flow.Parse(strings.Fields(line)[0])

		switch e.Step {
		case "plan", "finish":
			continue
		case "review":
			add("review", "resolve")
		case "pr":
			add("catchup", "pr", "handoff")

			return steps
		default:
			add(e.Step)
		}
	}

	return steps
}

// conventions is the conventions and the command reference when the session
// does not hold them yet, nil when it does; ok false is a failure.
func conventions(ctx context.Context, env Env) ([]string, bool) {
	if env.Session != "" && env.StateDir != "" {
		if _, err := os.Stat(filepath.Join(env.StateDir, sanitize(env.Session)+".conventions")); err == nil {
			return nil, true
		}
	}

	conv, code, err := env.Run(ctx, env.Cwd, filepath.Join(env.Root, "bin", "f10-load-conventions.sh"))
	if err != nil || code != 0 {
		return []string{errText(conv, code, err)}, false
	}

	ref, code, err := env.Run(ctx, env.Cwd, env.Self, "help", "--agent")
	if err != nil || code != 0 {
		return []string{errText(ref, code, err)}, false
	}

	return []string{
		conv,
		"=== " + edition.CLI() + " command reference (" + edition.CLI() + " help --agent) ===\n" + ref,
	}, true
}

// deliver prints the sections inline when they fit, else writes them as parts;
// false when the parts could not be written.
func deliver(b *strings.Builder, env Env, sections []string) (string, bool) {
	body := strings.Join(sections, "\n")
	if b.Len()+len(body) <= InlineLimit {
		b.WriteString("preamble: everything below is loaded; do not run these loads again.\n\n")
		b.WriteString(body)
		b.WriteString("\n=== end " + edition.CLI() + " preamble ===\n")

		return b.String(), true
	}

	parts := split(body, PartLimit, partLines)
	paths, err := writeParts(env, parts)
	if err != nil {
		b.WriteString("preamble: the text is too long to inject and could not be written (" + err.Error() + ").\n")
		b.WriteString("Run `f10-load-conventions.sh`, `" + edition.CLI() + " help --agent` and the skill's loads " +
			"as its Run block names them.\n")

		return b.String(), false
	}

	fmt.Fprintf(b, "preamble: the loaded text is in %d files. Read every one of them, all in one message, "+
		"before anything else; do not run these loads again.\n", len(paths))

	for _, p := range paths {
		b.WriteString("- " + p + "\n")
	}

	b.WriteString("=== end " + edition.CLI() + " preamble ===\n")

	return b.String(), true
}

func writeParts(env Env, parts []string) ([]string, error) {
	dir := env.StateDir
	if dir == "" {
		dir = os.TempDir()
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}

	base := sanitize(cmpOr(env.Session, "nosession")) + ".preamble."

	old, _ := filepath.Glob(filepath.Join(dir, base+"*.md"))
	for _, o := range old {
		_ = os.Remove(o)
	}

	paths := make([]string, 0, len(parts))

	for i, p := range parts {
		path := filepath.Join(dir, base+strconv.Itoa(i+1)+".md")
		if err := os.WriteFile(path, []byte(p), 0o600); err != nil {
			return nil, err
		}

		paths = append(paths, path)
	}

	return paths, nil
}

// split cuts text into parts at line ends, each under both limits.
func split(text string, limit, lines int) []string {
	var (
		parts []string
		cur   strings.Builder
		n     int
	)

	for line := range strings.SplitAfterSeq(text, "\n") {
		if cur.Len() > 0 && (cur.Len()+len(line) > limit || n >= lines) {
			parts = append(parts, cur.String())
			cur.Reset()

			n = 0
		}

		cur.WriteString(line)
		n++
	}

	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}

	return parts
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
	b.WriteString("Print this block as the report and stop, as conventions/failure.md says.\n")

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

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}

		return '_'
	}, s)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}
