// Package ready decides whether a task is ready for the skill it was given
// to, from files the binary reads. A stale task needs a judge's verdict
// file, and a bug needs a debug brief file. The preamble prints the answer,
// so no skill carries the steps that prepare its input.
package ready

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/callout"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

// The kinds a task has. A task with none is a feature.
const (
	KindBug      = "bug"
	KindFeature  = "feature"
	KindRefactor = "refactor"
	KindSpike    = "spike"
)

var kinds = []string{KindBug, KindFeature, KindRefactor, KindSpike}

// The skills that prepare a task.
const (
	NeedsJudge = "judge"
	NeedsDebug = "debug"
	// NeedsBrief is a brief debug saved that does not parse: the file is
	// fixed by hand, because a second debug pass would only write it again.
	NeedsBrief = "brief"
	// NeedsTask is a transient task under a flow that needs a tracker task:
	// capture promotes it before ship makes a branch.
	NeedsTask = "capture"
)

// Steering is what the words beside a task id ask of the run.
type Steering struct {
	Kind   string // `as a bug`, `as a feature`, ...
	Repro  string // `no repro` or `with repro`, passed on to debug
	Anyway bool   // the user's override of a stale task's judge
}

// ParseSteering reads the words after the subject.
func ParseSteering(words []string) Steering {
	var s Steering

	for i, w := range words {
		w = strings.ToLower(strings.Trim(w, ".,;"))

		switch {
		case w == "anyway":
			s.Anyway = true
		case w == "repro" && i > 0:
			if prev := strings.ToLower(words[i-1]); prev == "no" || prev == "with" {
				s.Repro = prev + " repro"
			}
		case slices.Contains(kinds, w) && i > 1 && strings.EqualFold(words[i-2], "as") &&
			slices.Contains([]string{"a", "an"}, strings.ToLower(words[i-1])):
			s.Kind = w
		}
	}

	return s
}

// A Task is what one member's read states.
type Task struct {
	ID      string
	Kind    string    // the kind its labels give, "" for none
	Created time.Time // zero when the read printed no date
	After   string    // the base task its body's After: line names
}

var afterRe = regexp.MustCompile(`^After:\s*\[?([A-Za-z][A-Za-z0-9]*-(?:\d+|[Tt]\d+)|#\d+)`)

// ParseRead reads the members off what `task read` printed: each opens with
// a `# <ID>: <title>` line, then one status line of items joined by ` · `.
// A driver's read puts the task's url on a line of its own before it.
func ParseRead(out string, isID func(string) bool) []Task {
	var tasks []Task

	meta := false

	for _, line := range callout.Outside(out) {
		if rest, ok := strings.CutPrefix(line, "# "); ok {
			if id, _, found := strings.Cut(rest, ":"); found && isID(id) {
				tasks = append(tasks, Task{ID: id})
				meta = true
			}

			continue
		}

		if len(tasks) == 0 || strings.TrimSpace(line) == "" {
			continue
		}

		t := &tasks[len(tasks)-1]

		if meta {
			if bareURL(line) {
				continue
			}

			meta = false

			t.status(line)
		}

		if m := afterRe.FindStringSubmatch(line); m != nil {
			t.After = m[1]
		}
	}

	return tasks
}

// Untitled is the one task of a read that opens with no `# <ID>:` line, as
// a driver's doc may. Its id is the one the run already knows. Its status
// line is the first line that holds a kind or a date.
func Untitled(id, out string) Task {
	t := Task{ID: id}

	for _, line := range callout.Outside(out) {
		if t.Kind == "" && t.Created.IsZero() && !strings.HasPrefix(line, "#") {
			t.status(line)
		}

		if m := afterRe.FindStringSubmatch(line); m != nil {
			t.After = m[1]
		}
	}

	return t
}

// status reads the kind and the created date off a status line. An item
// counts only when it is whole: `kind: ` with one of the four kinds, or
// `created ` with a date. A label or prose that starts the same way then
// states nothing.
func (t *Task) status(line string) {
	for item := range strings.SplitSeq(line, " · ") {
		item = strings.TrimSpace(item)

		if k, ok := strings.CutPrefix(item, "kind: "); ok && slices.Contains(kinds, k) {
			t.Kind = k
		}

		if c, ok := strings.CutPrefix(item, "created "); ok {
			date, _, _ := strings.Cut(c, " ")
			if at, err := time.Parse(time.DateOnly, date); err == nil {
				t.Created = at
			}
		}
	}
}

func bareURL(line string) bool {
	line = strings.TrimSpace(line)

	return strings.Contains(line, "://") && !strings.ContainsAny(line, " \t")
}

// Input is what one answer is decided from.
type Input struct {
	Edition edition.Edition
	Skill   string // the skill the task was given to
	Args    string // its argument as typed, for the command that runs it again
	Tasks   []Task // the members, lead first
	// Base is a base task the steering names, which wins over the body's.
	Base       string
	Steering   Steering
	StaleAfter facts.StaleAfter
	Debug      bool // project.md's `debug: on`
	Storage    storage.Root
	// Planned is a saved plan for the lead. Only a run that will write a
	// plan prepares its task, so a ship that reuses one is always ready.
	Planned bool
	Now     time.Time
	// Untracked is a flow that needs no tracker task, and Planless one that
	// writes no plan. A transient task ships as it is under the first.
	Untracked bool
	Planless  bool
	Driven    bool // the run is driven, which a chained plan is told
}

// An Answer is the task's facts and whether the skill can run on it.
type Answer struct {
	Lead       string
	Riders     []string
	Base       string
	BaseSource string
	BasePlan   string // the base task's saved plan, "" for none
	Kind       string // "" when nothing states one
	KindSource string
	Stale      string // what Staleness says, "" when not asked
	// Override is a stale task the user said to plan anyway: the caller
	// writes the verdict file that records it.
	Override bool
	Briefs   []Brief
	// Unparsed are brief files that exist with no reproduction line.
	Unparsed []string
	Needs    string // NeedsJudge, NeedsDebug, or "" for ready
	Command  string // the command that makes the task ready and comes back
}

// Ready reports the skill can run on the task as it stands.
func (a Answer) Ready() bool { return a.Needs == "" }

// prepares are the skills that write a plan, and so need a prepared task.
func prepares(in Input) bool {
	return in.Skill == "plan" || in.Skill == "ship" && !in.Planned
}

// Resolve answers for one task or bundle. It reads only files under the
// storage root, so the same input always gives the same answer.
func Resolve(in Input) Answer {
	var a Answer

	if len(in.Tasks) == 0 {
		return a
	}

	lead := in.Tasks[0]
	a.Lead = lead.ID

	for _, t := range in.Tasks[1:] {
		a.Riders = append(a.Riders, t.ID)
	}

	switch {
	case in.Base != "":
		a.Base, a.BaseSource = in.Base, "the steering"
	case lead.After != "":
		a.Base, a.BaseSource = lead.After, "the body's After: line"
	}

	if a.Base != "" && in.Storage != "" && in.Storage.PlanLive(a.Base) {
		a.BasePlan = in.Storage.Plan(a.Base)
	}

	for _, t := range in.Tasks {
		switch b, ok := ReadBrief(in.Storage, t.ID); {
		case ok:
			a.Briefs = append(a.Briefs, b)
		case b.Path != "":
			a.Unparsed = append(a.Unparsed, b.Path)
		}
	}

	a.Kind, a.KindSource = kindOf(in, a.Briefs)

	if in.StaleAfter.On() {
		var roots []string
		if in.Storage != "" {
			roots = []string{in.Storage.Path()}
		}

		a.Stale = Staleness(lead.Created, in.StaleAfter, in.Now, roots, lead.ID)
	}

	if !prepares(in) {
		return promotes(in, a)
	}

	again := in.Edition.Skill(in.Skill) + " " + strings.TrimSpace(in.Args)

	// stale first: a task not worth doing needs no debugging
	if a.Stale == StaleNeeds {
		if in.Steering.Anyway {
			a.Override = true
		} else {
			a.Needs = NeedsJudge
			a.Command = in.Edition.Skill(NeedsJudge) + " task " + lead.ID + " && " + again

			return a
		}
	}

	if len(a.Unparsed) > 0 {
		a.Needs, a.Command = NeedsBrief, again

		return a
	}

	if missing := unbriefed(in, a); len(missing) > 0 {
		var calls []string

		for _, id := range missing {
			calls = append(calls, strings.TrimSpace(in.Edition.Skill(NeedsDebug)+" "+id+" "+in.Steering.Repro))
		}

		a.Needs = NeedsDebug
		a.Command = strings.Join(append(calls, again), " && ")

		return a
	}

	return promotes(in, a)
}

// promotes answers for a ready ship whose task is transient. Under a flow
// that needs a tracker task, capture promotes it first. A flow that plans
// runs plan before capture, so the public task is drafted from the plan.
func promotes(in Input, a Answer) Answer {
	if in.Skill != "ship" || in.Untracked {
		return a
	}

	var calls []string

	for _, t := range in.Tasks {
		if taskid.IsTransient(t.ID) {
			calls = append(calls, in.Edition.Skill(NeedsTask)+" "+t.ID)
		}
	}

	if len(calls) == 0 {
		return a
	}

	if !in.Planned && !in.Planless {
		plan := nextaction.Plan.For(in.Edition, a.Lead)
		if in.Driven {
			plan += " --driven"
		}

		calls = append([]string{plan}, calls...)
	}

	a.Needs = NeedsTask
	a.Command = strings.Join(append(calls, in.Edition.Skill(in.Skill)+" "+strings.TrimSpace(in.Args)), " && ")

	return a
}

// kindOf is the task's kind and what states it. The steering wins. A brief
// comes next, because a debug pass that ran knows more than a label. The
// labels come last, and a bundle is a bug when any member is one.
func kindOf(in Input, briefs []Brief) (string, string) {
	if in.Steering.Kind != "" {
		return in.Steering.Kind, "the steering"
	}

	cleared := false

	for _, b := range briefs {
		if !b.NotABug() {
			return KindBug, "the debug brief " + b.Path
		}

		cleared = true
	}

	for _, t := range in.Tasks {
		if t.Kind == KindBug && !briefed(briefs, t.ID) {
			return KindBug, "its label"
		}
	}

	if cleared {
		return KindFeature, "the debug brief, which found no bug"
	}

	if k := in.Tasks[0].Kind; k != "" {
		return k, "its label"
	}

	return "", ""
}

func briefed(briefs []Brief, id string) bool {
	return slices.ContainsFunc(briefs, func(b Brief) bool { return b.Key == id })
}

// unbriefed is the bug members with no brief, which debug has to run on.
// With debug off, or a steering that names another kind, there are none.
func unbriefed(in Input, a Answer) []string {
	if !in.Debug || a.Kind != KindBug {
		return nil
	}

	var out []string

	for _, t := range in.Tasks {
		if t.Kind == KindBug && !briefed(a.Briefs, t.ID) {
			out = append(out, t.ID)
		}
	}

	// `as a bug` on a task no label marks means the lead
	if len(out) == 0 && in.Steering.Kind == KindBug && !briefed(a.Briefs, a.Lead) {
		out = append(out, a.Lead)
	}

	return out
}
