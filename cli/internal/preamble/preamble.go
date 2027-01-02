// Package preamble builds what a skill's `!` facts line injects before the
// model's first turn: the forward check, the task, and the project load. The
// project load is the repo's facts and the overlays of the carried steps.
// The steps, conventions and modes are in the built skill itself.
package preamble

import (
	"context"
	"encoding/json"
	"fmt"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/skillargs"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/workbook"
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
	// Load prints the project load for the steps, or the facts alone for none.
	Load func(ctx context.Context, steps []string) string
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
	// StaleAfter and Debug are project.md's stale_after and `debug: on`,
	// which decide whether the task is ready for the skill.
	StaleAfter facts.StaleAfter
	Debug      bool
	// OldOverlay is a project's overlay for the step now that still has the
	// step's old name, "" for none. Nothing would read it.
	OldOverlay string
	// FetchCmd is the Tracker section's Fetch adapter as declared, "" for none.
	FetchCmd string
	// Created and Kind are what the fetch adapter read, passed back by the
	// model for a tracker `task read` cannot read. Either makes the run
	// print the task facts alone.
	Created string
	Kind    string
	// FactsOnly prints the task and its facts with no project load and no
	// procedure, for a task the run took after its preamble already printed.
	FactsOnly bool
	// Adapter marks the rerun after the fetch adapter's read, for a task
	// that shows neither a date nor a kind to pass.
	Adapter bool
	// IDPrefix is the project's task id prefix, "" when none is known.
	IDPrefix string
	// IDPrefixDerived is a prefix taken from the project's name, which says
	// nothing about how the tracker spells its ids.
	IDPrefixDerived bool
	// IssueRepo is the repo whose issues are the project's tasks, as
	// host/owner/name. It is "" when another tracker holds them.
	IssueRepo string
	// Notion is a tracker whose task links carry a page id and no task id.
	Notion bool
	// Untracked and Planless say whether a flow, "" for default, needs no
	// tracker task and writes no plan. Nil answers no for both.
	Untracked func(flow string) bool
	Planless  func(flow string) bool
	// Road is the whole flow the run will follow, from the flow and the pace
	// typed, "" for none. It is empty while an area still decides the flow.
	Road func(ctx context.Context, flow, pace string) flow.Flow
	// IDOf turns a task as typed, a number or a url, into its id. Nil keeps
	// it as typed.
	IDOf func(string) string
	// Procedure is the skill's workbook procedure as `f10 workbook` prints it.
	// Nil or an error leaves it out, as a workbook that cannot answer does.
	Procedure func(ctx context.Context, skill string, a workbook.Args) (string, error)
}

// forwarding are the skills modes/forward.md applies to.
var forwarding = []string{"plan", "ship", "ci"}

// Args is a skill's argument as the preamble reads it, with what the task
// read printed.
type Args struct {
	skillargs.Args

	// Lead is the lead task's id as `f10 task read` printed it, so a number
	// or a url subject still finds its saved plan
	Lead string
	// Read is every member's id as the task read printed it, lead first. It
	// is nil when the read did not name each member once
	Read []string
}

// ParseArgs reads the argument as the hook's seed does (skillargs.Parse).
func ParseArgs(raw string) Args { return Args{Args: skillargs.Parse(raw)} }

// taskIDs are the tasks the argument names to the skill. An idea is prose, so
// brainstorm takes `3 ideas for caching` and `SHA-256 is slow` as text. A
// number or an unproven prefix is an id only with a colon or on its own.
func (a Args) taskIDs(env Env) []string {
	ids := a.TaskIDs()
	if env.Skill != "brainstorm" {
		return ids
	}

	marked := a.Colon || len(a.Words) == 1

	for _, id := range ids {
		prefix, _, prefixed := strings.Cut(id, "-")

		switch {
		case strings.HasPrefix(id, "#"):
		case strings.HasPrefix(id, "https://"):
			if !env.ownTask(id) {
				return nil
			}
		case !prefixed:
			if !marked {
				return nil
			}
		case env.IDPrefix == "", strings.EqualFold(prefix, env.IDPrefix):
		case !env.IDPrefixDerived || !marked:
			return nil
		}
	}

	return ids
}

var (
	issuePathRe  = regexp.MustCompile(`^/` + forge.IssuePath + `\d+/?$`)
	notionHostRe = regexp.MustCompile(`(?i)(?:^|\.)notion\.(?:so|com)$`)
)

// ownTask reports a url of one of the project's tasks. A read takes the
// number any link ends in, so an article's would open an unrelated task.
func (env Env) ownTask(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil {
		return false
	}

	// the page may be no task, which only the fetch adapter can tell
	if env.Notion && notionHostRe.MatchString(u.Host) {
		return true
	}

	last := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if prefix, _, _ := strings.Cut(last, "-"); taskid.IsWord(last) && env.IDPrefix != "" &&
		strings.EqualFold(prefix, env.IDPrefix) {
		return true
	}

	page, repo := strings.ToLower(u.Host+u.Path), strings.ToLower(env.IssueRepo)
	rest, ok := strings.CutPrefix(page, repo)

	return ok && repo != "" && issuePathRe.MatchString(rest)
}

// describes reports an argument that is a description to the skill.
func (a Args) describes(env Env) bool {
	return len(a.Words) > 0 && !a.PlanFile() && a.taskIDs(env) == nil
}

// readIDs are the tasks the preamble reads for the skill. Judge spells a
// task `task <id>` and takes a bare number as a PR. Debug's report may open
// with an id-shaped token, so only an id with the project's prefix is one.
func (a Args) readIDs(env Env) []string {
	switch env.Skill {
	case "plan", "ship", "brainstorm":
		return a.taskIDs(env)
	case "capture":
		// capture on a transient id promotes it, so the task is read first
		if taskid.IsTransient(a.Subject) {
			return []string{a.Subject}
		}
	case "judge":
		w := a.Subject
		if w == "task" && len(a.Words) > 1 {
			w = strings.TrimSuffix(a.Words[1], ":")
		}

		if taskid.IsWord(w) {
			return []string{w}
		}
	case "debug":
		// an error code such as ERR-500 has an id's shape, and the tracker
		// would answer for its number, so only the project's own prefix counts
		if taskid.IsWord(a.Subject) && env.IDPrefix != "" &&
			strings.HasPrefix(strings.ToUpper(a.Subject), strings.ToUpper(env.IDPrefix)+"-") {
			return []string{a.Subject}
		}
	}

	return nil
}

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

	if env.OldOverlay != "" && slices.Contains(CarriedSteps(env.Root, env.Skill), "now") {
		return failure(ctx, env, &b, "loading "+env.OldOverlay,
			"the step this overlay extends is called now, so nothing reads the file",
			"rename it to now.md, then run the skill again")
	}

	recordRoad(ctx, env, a)

	var sections []string

	// a description becomes a task on this machine before anything reads it,
	// so the run has an id and the tracker hears nothing
	described := a.describes(env) && slices.Contains(transientSkills, env.Skill)
	if described {
		section, fail := makeTransient(ctx, env, &a)
		if fail != "" {
			return failure(ctx, env, &b, edition.CLI()+" task create --transient", fail,
				"check that the storage root is writable, then run the skill again")
		}

		sections = append(sections, section)
	}

	ids := a.taskIDs(env)

	// a report's first word may have an id's shape: debug's procedure names a
	// task only once one was read
	if env.Skill == "debug" {
		ids = nil
	}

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
				"check the task's workspace with `"+nextaction.StatusCLI.For(
					edition.Process(),
					a.Subject,
				)+"`, then run the skill again",
			)
		}
	}

	reads := a.readIDs(env)
	if described && env.Skill == "brainstorm" {
		reads = nil // the idea just kept is the argument, already in the conversation
	}

	if len(reads) > 0 {
		if env.Adapter || env.Created != "" || env.Kind != "" {
			return adapterFacts(ctx, env, a, reads, &b)
		}

		// a bundle is read whole: separate ids would read only the first
		out, code, err := env.Run(ctx, env.Cwd, env.Self, "task", "read", strings.Join(reads, "+"))

		switch {
		case err == nil && code == 0:
			a.Lead = headerID(out)
			if read := headerIDs(out); len(read) == len(reads) {
				a.Read = read
			}

			// brainstorm opens no run, so it never renames the one this session has
			if env.Skill == "brainstorm" {
				_ = state.MarkRead(env.StateDir, env.Session, cmpOr(a.Lead, canonical(env, reads[0])), env.Now)
			} else if url := firstURL(out); url != "" {
				_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "task", cmpOr(a.Lead, reads[0]), url)
			}

			// the hook seeds debug as a capture, since most reports are no task
			// yet: one that read as a task is a pass before its plan
			if env.Skill == "debug" {
				_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", "capture", "prior")
				_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", "plan", "running", "debug")
			}

			sections = append(sections, "=== "+edition.CLI()+" task (read for you: do not read it again) ===\n"+out)

			tasks := ready.ParseRead(out, taskid.IsWord)
			if len(tasks) == 0 {
				// a driver's doc may open with no `# <ID>:` line
				tasks = []ready.Task{ready.Untitled(canonical(env, reads[0]), out)}
			}

			answer, err := resolve(env, a, tasks)
			if err != nil {
				return failure(
					ctx,
					env,
					&b,
					"recording the `anyway` override",
					err.Error(),
					"check that the storage root is writable, then run the skill again",
				)
			}

			sections = append(sections, taskFacts(env, answer, strings.Contains(a.Raw, "&&")))

			if !answer.Ready() {
				return notReady(env, &b, sections, answer)
			}

			if env.FactsOnly {
				return factsOnly(env, &b, sections, "the task and its facts")
			}

			if plans := bundlePlans(env, a, reads); plans != "" && (env.Skill == "plan" || env.Skill == "ship") {
				sections = append(sections, plans)
			}
		default:
			// a tracker only the project's fetch adapter reads is not a failure
			sections = append(sections, unread(env, a, errText(out, code, err)))

			if env.FactsOnly {
				return factsOnly(env, &b, sections, "the task was not read")
			}
		}

		ids = reads
	}

	steps := StepsFor(ctx, env, a)
	project := env.Load(ctx, steps)

	// the procedure counts toward the limit, because it prints in the same output
	proc := procedure(ctx, env, a, ids)

	if b.Len()+len(strings.Join(append(sections, project, proc), "\n")) > InlineLimit && len(steps) > 0 {
		// only overlays make it this long: print the facts, and name the files
		project = env.Load(ctx, nil) + overlaysNote(steps)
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

	record(env, sections)

	return b.String()
}

// recordRoad keeps the flow a run will follow, so its plan phase is counted
// in the flow ship then walks. It is display only, so a failed write is none.
func recordRoad(ctx context.Context, env Env, a Args) {
	if env.Road == nil || env.Session == "" || !slices.Contains([]string{"plan", "ship", "debug"}, env.Skill) {
		return
	}

	road := env.Road(ctx, a.Flow, a.Pace)

	_ = state.Update(
		ctx,
		env.StateDir,
		env.Session,
		roadLockWait,
		env.Now,
		func(r *state.Run, loaded bool) (bool, error) {
			return loaded && r.RecordRoad(road), nil
		},
	)
}

const roadLockWait = 2 * time.Second

// transientSkills are the skills whose free-text argument is an idea, which
// the preamble keeps as a transient task. Capture publishes at once, and a
// judge's subject is the model's to read.
var transientSkills = []string{"plan", "ship", "brainstorm"}

// makeTransient keeps the description as a transient task and rewrites the
// argument to name it. A run or a branch that already has a task keeps it.
// The text is then printed as steering, because free text beside a task
// steers the run. It returns a failure's text second.
func makeTransient(ctx context.Context, env Env, a *Args) (string, string) {
	if env.Skill == "brainstorm" {
		// the user's own read is a newer choice than the branch or an earlier run
		if id := state.LastRead(env.StateDir, env.Session); id != "" {
			return steering(env, id, "the last task read in this session"), ""
		}
	}

	if out, code, err := env.Run(ctx, env.Cwd, env.Self, "task", "current"); err == nil && code == 0 {
		if id := strings.TrimSpace(out); id != "" {
			return steering(env, id, "already this run's task, from the branch or this session"), ""
		}
	}

	out, code, err := env.Run(
		ctx,
		env.Cwd,
		env.Self,
		"task",
		"create",
		"--transient",
		"--text",
		a.text(),
	)
	id := strings.TrimSpace(out)

	if err != nil || code != 0 || !taskid.IsTransient(id) {
		return "", errText(out, code, err)
	}

	_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "task", id)
	_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", "capture", "skipped")

	if env.Skill == "plan" {
		_, _, _ = env.Run(ctx, env.Cwd, env.Self, "state", "set", "plan", "running")
	}

	*a = a.named(id)

	return "=== " + edition.CLI() + " transient task ===\n" +
		id + " was made from the description as typed, on this machine only: nothing was sent to the tracker.\n" +
		"It names the plan, the verdicts and the lore of this run. Its id never goes into a branch name, " +
		"a commit subject or PR text.\n" +
		"If the text describes no task, close it with `" + edition.CLI() + " task update " + id + " --status closed` and stop.\n", ""
}

// steering prints free text beside the task the run has. Only the model can
// tell a follow-up on that task from a new idea, so it gets both ways on.
func steering(env Env, id, why string) string {
	s := "=== " + edition.CLI() + " steering ===\n" +
		"The argument is free text, and " + id + " is " + why + ", " +
		"so no new task was made: read the text as steering for " + id + ".\n"

	if env.Skill == "brainstorm" {
		s += "Use " + id + " wherever the procedure prints `<id>`. If its text is not in this conversation, run `" +
			edition.CLI() + " task read " + id + "` first.\n"
	}

	return s + "If the text is a new idea instead, pipe it to `" + edition.CLI() + " task create --transient`, then run `" +
		edition.CLI() + " preamble " + env.Skill + " -- <the id it prints>` and follow that text.\n"
}

// text is the description as typed, its line breaks kept: the argument
// before any chained skill, without the flow word and the run's flags.
func (a Args) text() string {
	head, _, _ := strings.Cut(a.Raw, "&&")

	var lines []string

	first := true

	for line := range strings.SplitSeq(head, "\n") {
		fields := strings.Fields(line)

		var kept []string

		for i := 0; i < len(fields); i++ {
			switch w := fields[i]; {
			case w == "--driven", w == edition.AnyEditionFlag, w == "--paced", w == "--help", w == "--dry-run":
			case w == "--pace" && i+1 < len(fields):
				i++
			case first && a.Flow != "" && w == a.Flow+":":
			default:
				kept = append(kept, w)
			}

			first = false
		}

		lines = append(lines, strings.Join(kept, " "))
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// named is the argument naming id where its description stood, so a
// command that runs the skill again names the task and not the text.
func (a Args) named(id string) Args {
	head, tail, chained := strings.Cut(a.Raw, "&&")

	var kept []string

	fields := strings.Fields(head)
	placed := false

	for i := 0; i < len(fields); i++ {
		w := fields[i]

		switch {
		case w == "--driven", w == edition.AnyEditionFlag, w == "--paced":
			kept = append(kept, w)
		case w == "--pace" && i+1 < len(fields):
			kept = append(kept, w, fields[i+1])
			i++
		case !placed && a.Flow != "" && w == a.Flow+":":
			kept = append(kept, w)
		case !placed:
			kept, placed = append(kept, id), true
		}
	}

	a.Raw = strings.Join(kept, " ")
	if chained {
		a.Raw += " &&" + tail
	}

	a.Words, a.Subject, a.Colon = []string{id}, id, false

	return a
}

// baseRe reads the base task off the clause the daemon chains to a prompt
// (launch.DependencyClause).
var baseRe = regexp.MustCompile(`\bdepends on (\S+?),? whose plan\b`)

// resolve answers whether the tasks the read printed are ready for the
// skill. A stale task the user said to plan `anyway` gets its override
// written here, so the answer already reads it as judged.
//
//nolint:lostfield // asks the resolver with what the run knows, not a conversion of env
func resolve(env Env, a Args, tasks []ready.Task) (ready.Answer, error) {
	in := ready.Input{
		Edition: edition.Process(), Skill: env.Skill, Args: a.Raw, Tasks: tasks,
		Steering: ready.ParseSteering(a.Words), StaleAfter: env.StaleAfter, Debug: env.Debug,
		Storage: env.Storage, Now: env.Now,
	}

	if m := baseRe.FindStringSubmatch(a.Raw); m != nil {
		in.Base = m[1]
	}

	// an area picks the flow only after investigate, and never an untracked one
	if a.Flow != "" || !env.FlowByArea {
		in.Untracked = env.Untracked != nil && env.Untracked(a.Flow)
		in.Planless = env.Planless != nil && env.Planless(a.Flow)
	}

	in.Driven = a.Driven

	if len(tasks) > 0 {
		in.Planned = env.Storage.PlanLive(tasks[0].ID)
	}

	answer := ready.Resolve(in)
	if !answer.Override {
		return answer, nil
	}

	path, err := ready.WriteOverride(env.Storage, answer.Lead)
	if err != nil {
		return answer, err
	}

	answer.Stale = ready.StaleJudged + " " + path + " (planned anyway by the user: say so in the brief)"

	return answer, nil
}

// taskFacts prints what the task states, so no step works it out: the lead
// and riders, the base task, the kind and what prepared the task.
func taskFacts(env Env, a ready.Answer, chained bool) string {
	var w strings.Builder

	w.WriteString("=== " + edition.CLI() + " task facts ===\n")
	fmt.Fprintf(&w, "lead: %s (it names the plan, the branch and the verdicts)\n", a.Lead)

	if len(a.Riders) > 0 {
		fmt.Fprintf(&w, "riders: %s (shipped in the lead's PR)\n", strings.Join(a.Riders, ", "))
	}

	switch {
	case a.Base == "":
	case a.BasePlan != "":
		fmt.Fprintf(&w, "base task: %s, from %s; its plan is %s\n", a.Base, a.BaseSource, a.BasePlan)
	default:
		fmt.Fprintf(&w, "base task: %s, from %s; no plan of it is saved here\n", a.Base, a.BaseSource)
	}

	if a.Kind != "" {
		fmt.Fprintf(&w, "kind: %s, from %s\n", a.Kind, a.KindSource)
	} else {
		w.WriteString("kind: none stated, so the description decides\n")
	}

	if a.Stale != "" && a.Stale != ready.StaleFresh {
		fmt.Fprintf(&w, "stale_after: %s\n", a.Stale)
	}

	for _, b := range a.Briefs {
		fmt.Fprintf(&w, "debug brief: %s (reproduction: %s", b.Path, b.Reproduction)

		if b.Cause != "" {
			fmt.Fprintf(&w, ", cause: %s", b.Cause)
		}

		if b.Regression != "" {
			fmt.Fprintf(&w, ", regression of: %s", b.Regression)
		}

		w.WriteString(")\n")
	}

	// a judge typed by hand on an old task is an ordinary one, with its
	// discussion: only a run a plan or ship chained itself after is this one
	if env.Skill == "judge" && a.Stale == ready.StaleNeeds && chained {
		fmt.Fprintf(&w, "before planning: %s is older than stale_after and no verdict covers it, "+
			"so this run is the judge step's Before planning (`run: before plan`).\n", a.Lead)
	}

	return w.String()
}

// notReady ends a preamble whose task another skill has to prepare first.
// It loads no overlays and no procedure, because the skill does not run.
func notReady(env Env, b *strings.Builder, sections []string, a ready.Answer) string {
	why := a.Lead + " is older than stale_after and no verdict covers it"
	how := "Run this command now with the Skill tool, one skill after the other, and follow nothing else in this skill:"

	switch a.Needs {
	case ready.NeedsTask:
		why = "it is a transient task, and this flow needs a tracker task before a branch is made"
	case ready.NeedsDebug:
		why = "it is a bug with no debug brief"
	case ready.NeedsBrief:
		why = "its debug brief does not parse, because the header has no `reproduction: <outcome>` line: " +
			strings.Join(a.Unparsed, ", ")
		how = "Add that line to the file's header, as the first lines of the file and with no markup, " +
			"then run this command with the Skill tool and follow nothing else in this skill:"
	}

	sections = append(sections, "=== "+edition.CLI()+" input: not ready ===\n"+
		"The task is not ready for this skill: "+why+".\n"+how+"\n"+a.Command+"\n")

	b.WriteString("preamble: the task is not ready, so nothing else was loaded.\n\n")
	b.WriteString(strings.Join(sections, "\n"))
	b.WriteString("\n=== end " + edition.CLI() + " preamble ===\n")

	record(env, sections)

	return b.String()
}

// labelKinds is how a tracker's issue type and labels name a kind, for a
// read the binary could not make.
const labelKinds = "an issue type of `Bug`, `Feature`, `Refactor` or `Spike` first, " +
	"else a label: `bug`, `defect` or `regression` is a bug, `refactor` or `tech-debt` a refactor, " +
	"`spike`, `research` or `investigation` a spike, and any other label names none"

// unread tells the model to read the task through the project's adapter,
// then to come back for the facts with what it read.
func unread(env Env, a Args, why string) string {
	adapter := "the Fetch adapter `project.md -> Tracker` declares"
	if env.FetchCmd != "" {
		adapter = "the project's fetch adapter, " + env.FetchCmd
	}

	args := "'" + strings.ReplaceAll(a.Raw, "'", `'\''`) + "'"

	record := ", and record it with `" + edition.CLI() + " state task <id> <url>`"
	if env.Skill == "brainstorm" {
		record = "" // it opens no run, and the call would rename the session's
	}

	return "=== " + edition.CLI() + " task: not read ===\n" +
		"`" + edition.CLI() + " task read` could not read it (" + strings.TrimSpace(why) + ").\n" +
		"Read the task with " + adapter + record + ".\n" +
		"Its issue type or its labels give its kind: " + labelKinds + ".\n" +
		"Then run `" + edition.CLI() + " preamble --adapter [--created <YYYY-MM-DD>] [--kind <bug|refactor|spike>] " + env.Skill + " -- " + args +
		"` with the created date and the kind you read, each left out when the task shows none, and follow the task facts it prints.\n"
}

// adapterFacts is the rerun unread asks for: the task facts alone, from the
// date and kind the adapter read, since everything else already printed.
func adapterFacts(ctx context.Context, env Env, a Args, ids []string, b *strings.Builder) string {
	if env.Kind != "" &&
		!slices.Contains([]string{ready.KindBug, ready.KindFeature, ready.KindRefactor, ready.KindSpike}, env.Kind) {
		return failure(ctx, env, b, "reading --kind "+env.Kind, "want bug, feature, refactor or spike",
			"run the command again with one of the four kinds, or with no --kind when the labels name none")
	}

	created, err := time.Parse(time.DateOnly, env.Created)
	if env.Created != "" && err != nil {
		return failure(
			ctx,
			env,
			b,
			"reading --created "+env.Created,
			"want YYYY-MM-DD",
			"run the command again with the task's created date as YYYY-MM-DD",
		)
	}

	tasks := make([]ready.Task, len(ids))
	for i, id := range ids {
		tasks[i] = ready.Task{ID: canonical(env, id)}
	}

	tasks[0].Created, tasks[0].Kind = created, env.Kind

	if env.Skill == "brainstorm" {
		_ = state.MarkRead(env.StateDir, env.Session, tasks[0].ID, env.Now)
	}

	answer, err := resolve(env, a, tasks)
	if err != nil {
		return failure(
			ctx,
			env,
			b,
			"recording the `anyway` override",
			err.Error(),
			"check that the storage root is writable, then run the skill again",
		)
	}

	sections := []string{taskFacts(env, answer, strings.Contains(a.Raw, "&&"))}
	if !answer.Ready() {
		return notReady(env, b, sections, answer)
	}

	return factsOnly(env, b, sections, "the task facts for the task the adapter read")
}

// canonical is a task as plans, verdicts and briefs are keyed: a number or
// a url as typed names none of them.
func canonical(env Env, id string) string {
	if env.IDOf != nil {
		return env.IDOf(id)
	}

	return strings.ToUpper(id)
}

// factsOnly ends a run that prints the task's facts alone, because the
// project load and the procedure already printed in this session.
func factsOnly(env Env, b *strings.Builder, sections []string, what string) string {
	b.WriteString("preamble: " + what + ". The project load already printed stands.\n\n")
	b.WriteString(strings.Join(sections, "\n"))
	b.WriteString("\n=== end " + edition.CLI() + " preamble ===\n")

	record(env, sections)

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
	args := "'" + strings.ReplaceAll(strings.TrimSpace(given+" "+edition.AnyEditionFlag), "'", `'\''`) + "'"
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
	if env.Procedure == nil {
		return ""
	}

	wa := workbook.Args{Driven: a.Driven}
	args := []string{"workbook", env.Skill}

	if len(ids) > 0 {
		wa.Task = cmpOr(a.Lead, ids[0])
		args = append(args, "--task", wa.Task)
	}

	if a.Driven {
		args = append(args, "--driven")
	}

	if env.Skill == "ship" {
		wa.Flow, wa.Pace = a.Flow, a.Pace

		if a.Flow != "" {
			args = append(args, "--flow", a.Flow)
		}

		if a.Pace != "" {
			args = append(args, "--pace", a.Pace)
		}
	}

	out, err := env.Procedure(ctx, env.Skill, wa)
	if err != nil {
		return ""
	}

	return "=== " + edition.CLI() + " procedure (" + edition.CLI() + " " + strings.Join(args, " ") + ") ===\n" + out
}

// A Record is one delivered preamble: the words it handed the model.
type Record struct {
	Skill string `json:"skill"`
	Words int    `json:"words"`
}

// RecordExt names the per-session log of delivered preambles. The text never
// reaches a transcript (a typed skill's ! line runs before the model), so the
// eval runner counts a run's loaded words from this log.
const RecordExt = ".preamble.jsonl"

func record(env Env, sections []string) {
	if env.StateDir == "" {
		return
	}

	words := len(strings.Fields(strings.Join(sections, "\n")))

	line, err := json.Marshal(Record{Skill: env.Skill, Words: words})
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
	case env.Skill == "plan" && !a.FreeText():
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
func failure(ctx context.Context, env Env, b *strings.Builder, what, errMsg, next string) string {
	fmt.Fprintf(b, "\n%s · %s FAILED\n\n", edition.CLI(), env.Skill)
	fmt.Fprintf(b, "what failed     the skill's preamble: %s\n", what)
	fmt.Fprintf(b, "error           %s\n", strings.TrimSpace(errMsg))
	b.WriteString("completed       nothing\n")
	b.WriteString("state           nothing was loaded\n")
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
