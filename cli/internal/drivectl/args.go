package drivectl

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/notation"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// A DriveFlag is one of start's flags. Every parse of start's command line
// reads StartFlags, so a new flag is one row. A flow start reads it through
// DriveFlags, and a discussion or a pickup through the rows marked Once.
type DriveFlag struct {
	Name  string
	Value string // the value's word in the usage, "" for a switch
	// Alt is the flag this one is the other form of, shown as one choice
	Alt string
	// Resume is set when --resume takes the flag: it names none of the
	// drive's tasks, flow or agent profiles
	Resume bool
	// Tunes is set when the flag changes how a drive runs, not what it runs,
	// so a record is matched without it
	Tunes bool
	Many  bool // given once per value
	// Once is set when a discussion or a PR pickup takes the flag too
	Once bool
	// OnceOnly is set for a flag only a discussion or a pickup takes
	OnceOnly bool
	// Internal is set for a flag no user types: f10 resume, the API and the
	// daemon's child pass it. No usage, help or refusal lists it.
	Internal bool
	// Proposal is set for a flag that shapes a start, which start --propose
	// takes and carries onto the command it prints
	Proposal bool
}

// StartFlags is every flag f10 start takes.
var StartFlags = []DriveFlag{
	{Name: "--flow", Value: "NAME", Once: true, Proposal: true},
	{Name: "--local", Alt: "--flow", Once: true, Proposal: true},
	{Name: "--pace", Value: "NAME", Resume: true, Once: true, Proposal: true},
	{Name: "--agent", Value: "PROFILE", Once: true, Proposal: true},
	{Name: "--model", Value: "MODEL", Alt: "--agent", Once: true, Proposal: true},
	{Name: "--plan", Once: true},
	{Name: "--after", Value: "TASK-ID", Once: true},
	{Name: "--base", Value: "BRANCH", Alt: "--after", Once: true},
	{Name: "--answer", Value: "[ID=]TEXT", Resume: true, Tunes: true, Many: true},
	{Name: "--every", Value: "DURATION", Resume: true, Tunes: true},
	{Name: "--parallel", Value: "N", Resume: true, Tunes: true, Proposal: true},
	{Name: "--resume", Value: "N", Resume: true, Tunes: true, Internal: true},
	{Name: "--foreground", Resume: true, Tunes: true},
	{Name: "--after-refresh", Resume: true},
	{Name: "--follow"},
	{Name: "--discuss", Once: true, OnceOnly: true},
	{Name: "--task", Value: "TASK-ID", Once: true, OnceOnly: true},
}

// DriveFlags are the flags a flow start takes: StartFlags less the ones only
// a discussion or a pickup takes.
var DriveFlags = slices.DeleteFunc(slices.Clone(StartFlags), func(f DriveFlag) bool { return f.OnceOnly })

func DriveFlagNamed(name string) (DriveFlag, bool) {
	i := slices.IndexFunc(DriveFlags, func(f DriveFlag) bool { return f.Name == name })
	if i < 0 {
		return DriveFlag{}, false
	}

	return DriveFlags[i], true
}

// A FlagValue is one flag a caller builds a start from: a switch when its
// value is "true", else the name and the value, and left out when empty.
type FlagValue struct{ Name, Value string }

// AppendFlags appends flags to argv in the order given, each checked against
// StartFlags, so a caller building a start from fields keeps no table of its
// own. The order is the caller's because the drive record's key is the
// command line as written, and a rerun attaches to its drive by that key.
func AppendFlags(argv []string, flags ...FlagValue) ([]string, error) {
	for _, fv := range flags {
		i := slices.IndexFunc(StartFlags, func(f DriveFlag) bool { return f.Name == fv.Name })
		if i < 0 {
			return nil, fmt.Errorf("%s is not a start flag", fv.Name)
		}

		v := strings.TrimSpace(fv.Value)

		switch f := StartFlags[i]; {
		case v == "" || (f.Value == "" && v == "false"):
		case f.Value == "" && v == "true":
			argv = append(argv, f.Name)
		case f.Value == "":
			return nil, fmt.Errorf("%s takes no value", f.Name)
		default:
			argv = append(argv, f.Name, v)
		}
	}

	return argv, nil
}

// OnceFlagNamed is the row of a flag a discussion or a pickup takes.
func OnceFlagNamed(name string) (DriveFlag, bool) {
	i := slices.IndexFunc(StartFlags, func(f DriveFlag) bool { return f.Name == name && f.Once })
	if i < 0 {
		return DriveFlag{}, false
	}

	return StartFlags[i], true
}

// RefusePairs refuses the exclusive pairs every start shares, worded once:
// a mode that stops before ship beside a flow, and a base given two ways.
func RefusePairs(flow, mode, after, base string) error {
	if flow != "" && mode != "" {
		return fmt.Errorf(
			"--flow %s and --%s are exclusive: --%s stops before ship, which runs the flow",
			flow,
			mode,
			mode,
		)
	}

	if strings.TrimSpace(after) != "" && strings.TrimSpace(base) != "" {
		return errAfterAndBase
	}

	return nil
}

var errAfterAndBase = errors.New("--after and --base are exclusive: one names a task to depend on, the other a git ref")

// ResumeTunes are the flags a resume takes to change a batch: the ones
// that tune it and take a value.
func ResumeTunes() []DriveFlag {
	var out []DriveFlag

	for _, f := range DriveFlags {
		if f.Resume && f.Tunes && f.Value != "" && !f.Internal {
			out = append(out, f)
		}
	}

	return out
}

// flagList names flags as a sentence: --a, --b and --c. An internal flag is
// left out, because the sentence is for a person.
func flagList(flags []DriveFlag) string {
	names := make([]string, 0, len(flags))

	for _, f := range flags {
		if !f.Internal {
			names = append(names, f.Name)
		}
	}

	return textx.JoinAnd(names)
}

// proposalFlags are the start flags a proposal takes and carries.
func proposalFlags() []DriveFlag {
	return slices.DeleteFunc(slices.Clone(DriveFlags), func(f DriveFlag) bool { return !f.Proposal })
}

// DriveArgs is the command line, parsed by hand so `--` survives.
type DriveArgs struct {
	Tasks    []string // as typed, any :profile cut off; with span, the two ends of a range
	Profiles []string // each task's :profile as typed, indexed like tasks, "" for none
	// Bases are each task's typed bases, indexed like tasks, nil for none.
	// They are the entry before it in a chain, then each @base, as typed.
	Bases [][]string
	// Stacked is set, indexed like tasks, when a task's first base came from
	// a comma, which Bases alone cannot tell from an @
	Stacked  []bool
	Agent    string // --agent as typed, or --model as a model-only profile: every task's unless its own names one
	model    string // --model as typed, kept apart so both flags on one line are refused
	Span     bool
	Flow     string   // --flow, or local for --local; "" for default
	Pace     string   // --pace, "" for the branch's or the project's
	Answers  []string // each --answer as typed: `GH-1=text` for one task, or bare text
	Every    time.Duration
	Parallel int    // --parallel: the cap on tasks running a skill at once, 0 for the record's or the default
	Resume   int    // --resume: the record to pick up
	Fore     bool   // --foreground: run the loop in this process, not the daemon
	PlanOnly bool   // --plan: every task is planned and none implemented
	After    string // --after: the one task's base task, over its body's After: line
	Base     string // --base: the one task's base branch
	Plan     *PlanArgs
	// AfterRefresh is --after-refresh, accepted and ignored: daemons hand
	// their batches over at once and queue a start meanwhile, so a command
	// line written for the older behavior still parses. The client's alone.
	AfterRefresh bool
	// Follow is --follow: follow the batch to its end even from an agent
	// pane, where the start otherwise returns at once. The client's alone.
	Follow bool
}

// PlanArgs is `start --propose`'s own flags; the rest parse as a start's.
type PlanArgs struct {
	Facts string   // --facts: the facts sheet the skill wrote
	JSON  bool     // --json
	Hint  bool     // --hint: one line, or nothing
	Pass  []string // the start flags to carry onto the proposed command
}

// Ordered reports a typed base on any task: a chain's , or an @.
func (a *DriveArgs) Ordered() bool {
	return slices.ContainsFunc(a.Bases, func(b []string) bool { return len(b) > 0 })
}

// StackLine names each chain a comma typed and the spelling that runs its
// tasks side by side, "" for none. A comma is easy to type for two
// independent tasks, and the stack is made in a start's first seconds.
func (a *DriveArgs) StackLine() string {
	var clauses []string

	for i := 0; i < len(a.Tasks); {
		j := i + 1
		for j < len(a.Tasks) && j < len(a.Stacked) && a.Stacked[j] {
			j++
		}

		if j-i > 1 {
			stacked := make([]string, 0, j-i-1)
			apart := []string{notation.Format(a.entry(i, a.Bases[i]))}

			for k := i + 1; k < j; k++ {
				on := " on " + a.Tasks[k-1]
				if k == i+1 {
					on = " is stacked" + on
				}

				stacked = append(stacked, a.Tasks[k]+on)
				apart = append(apart, notation.Format(a.entry(k, a.Bases[k][1:])))
			}

			clauses = append(clauses, textx.JoinAnd(stacked)+" (the comma); "+
				strings.Join(apart, " ")+" runs them side by side")
		}

		i = j
	}

	return strings.Join(clauses, "; ")
}

// entry is task i as typed, with bases and its own :profile, so the side by
// side spelling drops only what the comma said.
func (a *DriveArgs) entry(i int, bases []string) notation.Entry {
	e := notation.Entry{Task: a.Tasks[i], Bases: bases}
	if i < len(a.Profiles) {
		e.Profile = a.Profiles[i]
	}

	return e
}

func (a *DriveArgs) set(name, value string) error {
	switch name {
	case "--foreground":
		a.Fore = true

		return nil
	case "--after-refresh":
		a.AfterRefresh = true

		return nil
	case "--follow":
		a.Follow = true

		return nil
	case "--plan":
		a.PlanOnly = true

		return nil
	case "--after", "--base":
		if a.After != "" || a.Base != "" {
			return errAfterAndBase
		}

		value = strings.TrimSpace(value)
		if value == "" {
			return fmt.Errorf("%s needs a value", name)
		}

		if name == "--after" {
			a.After = value
		} else {
			a.Base = value
		}

		return nil
	case "--local":
		if a.Flow != "" && a.Flow != runplan.LocalFlow {
			return fmt.Errorf("--local and --flow %s name two flows", a.Flow)
		}

		a.Flow = runplan.LocalFlow

		return nil
	case "--resume":
		n, err := DriveNumber(value)
		a.Resume = n

		return err
	case "--parallel":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n <= 0 {
			return fmt.Errorf("--parallel %s: a positive number of tasks, like 4", value)
		}

		a.Parallel = n

		return nil
	case "--model":
		if a.model != "" {
			return errors.New("--model is given twice: one run-wide model, and <id>:<model> for a task's own")
		}

		if a.model = strings.TrimSpace(value); a.model == "" {
			return errors.New("--model needs a value")
		}

		return nil
	case "--agent":
		if a.Agent != "" {
			return errors.New("--agent is given twice: one run-wide profile, and <id>:<profile> for a task's own")
		}

		if a.Agent = strings.TrimSpace(value); a.Agent == "" {
			return errors.New("--agent needs a value")
		}

		return nil
	case "--answer":
		if value = strings.TrimSpace(value); value != "" {
			a.Answers = append(a.Answers, value)
		}

		return nil
	case "--pace":
		value = strings.ToLower(strings.TrimSpace(value))

		switch {
		case value == "":
			return errors.New("--pace needs a pace name")
		case a.Pace != "" && a.Pace != value:
			return fmt.Errorf("--pace %s: the run already names the %s pace", value, a.Pace)
		}

		a.Pace = value

		return nil
	case "--flow":
		value = strings.ToLower(strings.TrimSpace(value))

		switch {
		case value == "":
			return errors.New("--flow needs a flow name")
		case a.Flow != "" && a.Flow != value:
			return fmt.Errorf("--flow %s: the run already names the %s flow", value, a.Flow)
		}

		a.Flow = value

		return nil
	case "--every":
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return fmt.Errorf("--every %s: a positive duration, like 15s", value)
		}

		a.Every = d

		return nil
	}

	// a row added to StartFlags with no case here would otherwise be taken
	// and dropped
	return fmt.Errorf("%s is a start flag nothing reads yet", name)
}

func ParseDriveArgs(args []string) (DriveArgs, error) {
	a := DriveArgs{Every: DefaultEvery}
	seen := map[string]bool{}

	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])

		name, value, inline := strings.Cut(tok, "=")
		if f, ok := DriveFlagNamed(name); ok && f.Value != "" {
			seen[name] = true

			if !inline {
				rest := args[i+1:]
				if len(rest) == 0 {
					return DriveArgs{}, fmt.Errorf("%s needs a value", name)
				}

				value = rest[0]
				i++
			}

			if err := a.set(name, value); err != nil {
				return DriveArgs{}, err
			}

			continue
		}

		switch {
		case tok == "":
			continue
		case tok == "--foreground" || tok == "--local" || tok == "--plan" || tok == "--after-refresh" ||
			tok == "--follow":
			seen[tok] = true

			if err := a.set(tok, ""); err != nil {
				return DriveArgs{}, err
			}
		case tok == "--":
			if a.Span || len(a.Tasks) != 1 {
				return DriveArgs{}, errors.New("a range is one id, --, one id: GH-12 -- GH-15")
			}

			a.Span = true
		case strings.HasPrefix(tok, "-"):
			return DriveArgs{}, fmt.Errorf("unknown flag %s: start takes %s, and --propose for a proposal",
				tok, flagList(DriveFlags))
		default:
			entries, err := notation.Parse(tok)
			if err != nil {
				return DriveArgs{}, err
			}

			for j, e := range entries {
				a.Tasks, a.Profiles = append(a.Tasks, e.Task), append(a.Profiles, e.Profile)
				a.Bases, a.Stacked = append(a.Bases, e.Bases), append(a.Stacked, j > 0)
			}
		}
	}

	flag, err := runplan.ProfileFlag(a.Agent, a.model)
	if err != nil {
		return DriveArgs{}, err
	}

	a.Agent, a.model = flag, ""

	if _, err := agentctl.ParseProfile(a.Agent); err != nil {
		return DriveArgs{}, fmt.Errorf("--agent %w", err)
	}

	for i, p := range a.Profiles {
		if _, err := agentctl.ParseProfile(p); err != nil {
			return DriveArgs{}, fmt.Errorf("%s:%s: %w", a.Tasks[i], p, err)
		}
	}

	switch {
	case a.Resume > 0 && (len(a.Tasks) > 0 || slices.ContainsFunc(DriveFlags, func(f DriveFlag) bool {
		return seen[f.Name] && !f.Resume
	})):
		return DriveArgs{}, fmt.Errorf("a resume runs the batch's own tasks, flow and agent profiles: "+
			"it takes only %s", flagList(ResumeTunes()))
	case a.Resume > 0:
		return a, nil
	case len(a.Tasks) == 0:
		return DriveArgs{}, errors.New("start needs the tasks: GH-12, GH-12 GH-15, or a range GH-12 -- GH-15")
	case a.PlanOnly && a.Flow != "":
		return DriveArgs{}, RefusePairs(a.Flow, "plan", "", "")
	case (a.After != "" || a.Base != "") && (len(a.Tasks) != 1 || a.Span):
		return DriveArgs{}, errors.New("--after and --base set one task's base: start that task alone")
	case (a.After != "" || a.Base != "") && a.Ordered():
		return DriveArgs{}, fmt.Errorf("--after, --base and @ each name %s's base: give it one way", a.Tasks[0])
	case a.Span && a.Ordered():
		return DriveArgs{}, errors.New("a range takes no order: list the ids, A,B or C@A")
	case a.Span && len(a.Tasks) != 2:
		return DriveArgs{}, errors.New("a range is one id, --, one id: GH-12 -- GH-15")
	case a.Span && slices.ContainsFunc(a.Profiles, func(p string) bool { return p != "" }):
		return DriveArgs{}, errors.New("a range takes the run-wide --agent, not a profile on its ends")
	}

	return a, nil
}

// Proposes reports a command line asking for a proposal, which starts
// nothing: --propose asks for one, and --hint alone for its one line.
// --facts and --json alone are refused, because they shape a proposal
// nobody asked for.
func Proposes(args []string) (bool, error) {
	asked, shaped := false, ""

	for _, tok := range args {
		switch name, _, _ := strings.Cut(strings.TrimSpace(tok), "="); name {
		case "--propose", "--hint":
			asked = true
		case "--facts", "--json":
			shaped = name
		}
	}

	if shaped != "" && !asked {
		return false, fmt.Errorf("%s shapes a proposal: add --propose", shaped)
	}

	return asked, nil
}

// ParsePropose reads a proposal's command line: ids or a parent, the start
// flags that shape the proposed command, and the proposal's own flags.
func ParsePropose(args []string) (DriveArgs, error) {
	pa := &PlanArgs{}

	var rest []string

	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		name, value, inline := strings.Cut(tok, "=")

		switch name {
		case "--propose":
		case "--json":
			pa.JSON = true
		case "--hint":
			pa.Hint = true
		case "--facts":
			if !inline {
				if i+1 >= len(args) {
					return DriveArgs{}, errors.New("--facts needs the facts sheet's path")
				}

				i++
				value = args[i]
			}

			pa.Facts = value
		default:
			rest = append(rest, tok)
		}
	}

	// the carried flags are read off the table, before the line is parsed as
	// a start's, so a flag a proposal does not take is refused by one list
	for i := 0; i < len(rest); i++ {
		name, _, inline := strings.Cut(rest[i], "=")

		f, ok := DriveFlagNamed(name)

		switch {
		case !ok:
			continue
		case !f.Proposal:
			return DriveArgs{}, fmt.Errorf("start --propose takes ids or a parent, --facts, --json, --hint "+
				"and the flags that shape a start: %s", flagList(proposalFlags()))
		}

		// the cap is the proposer's to print, cut to the widest level
		carried := name != "--parallel"
		if carried {
			pa.Pass = append(pa.Pass, rest[i])
		}

		if f.Value != "" && !inline && i+1 < len(rest) {
			i++

			if carried {
				pa.Pass = append(pa.Pass, rest[i])
			}
		}
	}

	a, err := ParseDriveArgs(rest)
	if err != nil {
		return DriveArgs{}, fmt.Errorf("start --propose: %w", err)
	}

	switch {
	case a.Span:
		return DriveArgs{}, errors.New("start --propose takes ids or a parent, not a range")
	case a.Ordered() && pa.Hint && !pa.JSON:
		// the hint is the stacking line alone: a typed order leaves nothing to propose
	case a.Ordered():
		return DriveArgs{}, errors.New("start --propose sets the order itself: list the ids with spaces, no , or @")
	}

	a.Plan = pa

	return a, nil
}

// ResumeArgs is `f10 resume`'s command line. A task id names the batch, and
// for one more release so does its number.
type ResumeArgs struct {
	Token string   // "" for the one stopped batch
	Flags []string // as typed, to put after --resume N
	Fore  bool
	Flow  string // --flow: the flow a task's own worktree hands it back on
}

// ParseResume reads `f10 resume`'s arguments. It takes the flags --resume
// took, so the two never drift.
func ParseResume(args []string) (ResumeArgs, error) {
	var r ResumeArgs

	args, flow, err := cutFlow(args)
	if err != nil {
		return ResumeArgs{}, err
	}

	r.Flow = flow

	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		name, _, inline := strings.Cut(tok, "=")

		f, ok := DriveFlagNamed(name)

		switch {
		case tok == "":
		case tok == "--after-refresh":
			// ignored like start's, so a resume line written for the older
			// behavior still parses
			r.Flags = append(r.Flags, tok)
		case ok && f.Resume && f.Tunes && !f.Internal:
			r.Flags = append(r.Flags, tok)
			r.Fore = r.Fore || name == "--foreground"

			if f.Value != "" && !inline {
				if i+1 >= len(args) {
					return ResumeArgs{}, fmt.Errorf("%s needs a value", name)
				}

				i++
				r.Flags = append(r.Flags, args[i])
			}
		case strings.HasPrefix(tok, "-"):
			return ResumeArgs{}, fmt.Errorf("resume runs the batch's own tasks, flow and agent profiles: "+
				"it takes only %s, --foreground and --after-refresh, and --flow in a task's own worktree", flagList(ResumeTunes()))
		case r.Token != "":
			return ResumeArgs{}, errors.New("resume takes one task id: any task of the batch names it")
		default:
			r.Token = tok
		}
	}

	return r, nil
}

// cutFlow takes --flow out of a resume's arguments: the flow a task's own
// worktree hands it back on, lowercased, "" for none.
func cutFlow(args []string) ([]string, string, error) {
	var rest []string

	flow := ""

	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(strings.TrimSpace(args[i]), "=")
		if name != "--flow" {
			rest = append(rest, args[i])

			continue
		}

		if !inline {
			if i+1 >= len(args) {
				return nil, "", errors.New("--flow needs a value")
			}

			i++
			value = args[i]
		}

		flow = strings.ToLower(strings.TrimSpace(value))
	}

	return rest, flow, nil
}

func DriveNumber(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf(
			"%q is not a batch number: %s shows them",
			s,
			nextaction.Batches.For(edition.Process(), ""),
		)
	}

	return n, nil
}
