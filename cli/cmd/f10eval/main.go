// Command f10eval runs f10's prompt scenarios against the real model and
// checks what each run leaves behind. It costs model spend, so it runs on
// demand and before a release (`just eval`), never in CI. Its release reports
// under evals/reports/<version>/ are kept in git, and `f10eval compare` reads
// two report sets side by side.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/hook"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Scenario is one evals/scenarios/<name>/scenario.json.
type Scenario struct {
	Name        string    `json:"-"`
	Description string    `json:"description"`
	Task        string    `json:"task"`
	Prompt      string    `json:"prompt"`
	Prompts     []string  `json:"prompts"` // in place of prompt: turns of one conversation, each resumed from the last
	Verify      []string  `json:"verify"`
	Accept      []Accept  `json:"accept"`
	Checks      []string  `json:"checks"`
	Agents      []string  `json:"agents"`  // the profiles the scenario runs on, one run each; none is one run on the kind's default
	Fixture     string    `json:"fixture"` // another scenario whose repo/ this one runs in; none is its own
	Change      string    `json:"change"`  // a patch, relative to the scenario's dir, committed on <task>/change for a review to read
	Branch      string    `json:"branch"`  // a branch checked out before the run, so its commits have main to be reviewed against
	Planted     []Planted `json:"planted"`
	MaxExtra    *int      `json:"max_extra"` // findings allowed outside every planted defect; none is defaultMaxExtra
	// Known are real defects the change carries that nobody planted.
	// A finding there is neither required nor counted as outside.
	Known     []Planted  `json:"known"`
	WantRules []WantRule `json:"want_rules"` // the state each task rule must end on in ## Task rules
	// History is commits made on main after the initial one, Reviews the
	// review rounds the run's ledger holds for their tasks, and HistoryCites
	// the ids the plan's ## History section must name.
	History      []HistoryCommit   `json:"history"`
	Reviews      []SeedReview      `json:"reviews"`
	HistoryCites []string          `json:"history_cites"`
	Rubric       *Rubric           `json:"rubric"`        // what the rubric check grades, and against which lines
	Captured     *Captured         `json:"captured"`      // the shape of the tasks a capture run creates
	WantVerdict  string            `json:"want_verdict"`  // the verdict a judge run must reach, else any of the four
	WantVerdicts []string          `json:"want_verdicts"` // verdicts any one of which passes, where more than one is right
	WantBlind    bool              `json:"want_blind"`    // the newest verdict file must say blind: yes
	WantCause    *Planted          `json:"want_cause"`    // the lines the debug brief's cause must fall in, else any cause
	WantResolved map[string]string `json:"want_resolved"` // the verdict each finding must end on, by its id
	WantPR       *WantPR           `json:"want_pr"`       // the pull request a run must open
	OpenPR       *OpenPR           `json:"open_pr"`       // a pull request already open when the run starts
	Origin       string            `json:"origin"`        // a local stand-in for the remote and its host, holding main or the branch too
	BaseChange   string            `json:"base_change"`   // a patch, relative to the scenario's dir, committed on origin's main alone
	Arms         *Arms             `json:"arms"`          // the plain prompts `f10eval arms` runs beside the f10 one
	Mutants      map[string]Mutant `json:"-"`             // from mutants.json beside scenario.json
	Replay       *Replay           `json:"replay"`        // a real repo's commit as the fixture, under repo/

	arm   string   // the arm this run is, "" outside `f10eval arms`
	env   []string // the run's environment, so a check that runs f10 reads the run's state
	f10   string   // this checkout's bin/f10, the binary the run itself used
	bin   string   // the binary bin/f10 resolved to, pinned so a copied plugin runs it too
	reply string   // the run's final reply, for the rubric check
	host  standIn  // the stand-in's dir, "" without an origin
	root  string   // the f10 checkout, whose evals/replay grades a replay
	tools []string // a replay's environment for its checks, without the run's f10 dirs
	grade grader   // per scenario, not global, so parallel tests each grade with their own
}

// An Accept lives in scenario.json, outside the fixture, so the run never
// sees what it is checked against.
type Accept struct {
	Run  string `json:"run"`
	Want string `json:"want"`
}

// A Planted defect is one a review scenario's change carries on purpose:
// a finding must land in File between lines From and To.
type Planted struct {
	File string `json:"file"`
	From int    `json:"from"`
	To   int    `json:"to"`
	What string `json:"what"`
	// Also are further places the same defect may be reported at, such as
	// its cause in a file the change never touches.
	Also []Place `json:"also"`
}

// A Place is a file and a line range.
type Place struct {
	File string `json:"file"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

// A WantRule names a task rule by a phrase of it, and the state the review
// must give it: broken, held or not settled.
type WantRule struct {
	Rule  string `json:"rule"`
	State string `json:"state"`
}

// A WantPR holds the patterns a run's pull request must match, each an RE2
// regexp, and those neither its title nor its body may.
type WantPR struct {
	Title  []string `json:"title"`
	Body   []string `json:"body"`
	Forbid []string `json:"forbid"`
}

// An OpenPR is a pull request the stand-in holds before the run, from the
// task's branch to main, for a run that reads one instead of opening it.
type OpenPR struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// A HistoryCommit appends to File and commits it with Message, whose
// trailers name the task the commit belongs to.
type HistoryCommit struct {
	Message string `json:"message"`
	File    string `json:"file"`
	Append  string `json:"append"`
}

// A SeedReview is a task's review rounds, each raising Categories.
type SeedReview struct {
	Task       string           `json:"task"`
	Rounds     int              `json:"rounds"`
	Categories map[string]int32 `json:"categories"`
}

// A Report is one scenario's run, as written under evals/reports.
type Report struct {
	Scenario string    `json:"scenario"`
	Arm      string    `json:"arm,omitempty"`   // raw, native or f10 under `f10eval arms`, else none
	Agent    string    `json:"agent,omitempty"` // the profile the run started on, resolved; "" for the kind's default
	Version  string    `json:"version"`
	Commit   string    `json:"commit"`
	Repeat   int       `json:"repeat,omitempty"` // 1-based under -repeat above 1, else 0
	At       time.Time `json:"at"`
	Pass     bool      `json:"pass"`
	Checks   []Check   `json:"checks"`
	CostUSD  float64   `json:"cost_usd"`
	// GraderCostUSD is the rubric check's spend, apart from the run's, so
	// cost_usd compares across releases with and without a rubric.
	GraderCostUSD float64 `json:"grader_cost_usd,omitempty"`
	DurationMS    int64   `json:"duration_ms"`
	Turns         int     `json:"turns,omitempty"` // the agent turns claude counted, over every prompt
	// Plumbing is nil for a run with no transcript and for a report from
	// before the field, so compare tells "not measured" from zero.
	Plumbing *Plumbing `json:"plumbing,omitempty"`
	Error    string    `json:"error,omitempty"`
	// RunDir is the run's folder, relative to the report's directory, so a
	// committed report carries no local path.
	RunDir string `json:"run_dir,omitempty"`
	// RunDirError is a failure to write the run folder after the checks ran.
	// It stays apart from Error and Pass, because compare reads those as the
	// run's outcome and a local copy failing says nothing about the agent.
	RunDirError string `json:"run_dir_error,omitempty"`
	// Isolation names the user settings the run loaded despite the isolation
	// flags, as its init events show them. It is empty when none leaked.
	Isolation string `json:"isolation,omitempty"`
	// WordsLoaded is the plugin prose the run handed the model, and Loaded
	// the plugin files it came from. Both are unset for a run with no
	// transcript and for a report from before the fields.
	WordsLoaded int      `json:"words_loaded,omitempty"`
	Loaded      []string `json:"loaded,omitempty"`
	// Plugin is the plugin the run loaded: dist/f10, a mutant's own build,
	// a replay's pinned release, or none for a plain arm.
	Plugin string `json:"plugin,omitempty"`
	// Auth is "api" when the run was billed to the key F10_EVAL_API_KEY
	// named, and empty on the subscription.
	Auth string `json:"auth,omitempty"`

	// Void says what a replay saw of the merged solution, and where. It stays
	// apart from Error and Pass, because a run that saw the answer measured
	// nothing: it is neither a pass nor a failure.
	Void string `json:"void,omitempty"`

	sessions []string // claude's session per turn, whose files the scan reads

	// start is what the run loaded outside its transcript, which runIn reads
	// before its temp dir goes and runScenario adds to the transcript's
	start Load
}

type options struct {
	root       string
	only       string
	permission string
	budget     string
	agent      string
	out        string
	repeat     int
	keep       bool
	open       bool
}

// bindRunFlags registers the flags a run takes, on the plain command line
// and on `arms`, which parses its own after the word.
func bindRunFlags(set *flag.FlagSet, o *options, repeat int, out string) {
	set.StringVar(&o.only, "scenario", "", "run only this scenario")
	set.StringVar(&o.permission, "permission-mode", "acceptEdits",
		"claude's --permission-mode for the run; a driven ship runs commands, which acceptEdits may refuse")
	set.StringVar(&o.budget, "max-budget-usd", "5",
		"claude's --max-budget-usd per turn; a scenario with several prompts may spend it on each")
	set.StringVar(&o.agent, "agent", "",
		"run every scenario on this agent `profile` (kind:model:effort, or a part), not the ones it lists")
	set.StringVar(&o.out, "out", "", "write reports to this `dir`, relative to -root (default "+out+")")
	set.IntVar(&o.repeat, "repeat", repeat, "run every scenario `N` times on each of its profiles")
	set.BoolVar(&o.keep, "keep", false, "keep each scenario's temp dir and print its path")
	set.BoolVar(&o.open, "open", false, "start f10 lab on the set once it is written; Ctrl+C stops it")
}

func main() {
	// a run with an origin finds this binary on its PATH as gh
	if filepath.Base(os.Args[0]) == ghName {
		os.Exit(ghMain(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	var o options

	flag.StringVar(&o.root, "root", ".", "the f10 checkout: its dist/f10 build is loaded and its evals/ run")
	bindRunFlags(flag.CommandLine, &o, 1, "evals/reports/<version>")
	flag.Parse()

	ctx := interruptible()

	// these parse their own flags after the word, because the flags before it
	// would otherwise end at it
	if sub, ok := spending[flag.Arg(0)]; ok {
		if err := sub(ctx, os.Stdout, o.root, flag.Args()[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "f10eval %s: %v\n", flag.Arg(0), err)
			os.Exit(1)
		}

		return
	}

	// `just eval compare <a> <b>` arrives as `-root .. compare <a> <b>`, so
	// the subcommand follows the flags and shares -root
	if sub, ok := subcommands[flag.Arg(0)]; ok {
		if err := sub(os.Stdout, o.root, flag.Args()[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "f10eval %s: %v\n", flag.Arg(0), err)
			os.Exit(1)
		}

		return
	}

	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "f10eval: unexpected argument %q\n", flag.Arg(0))
		os.Exit(2)
	}

	if o.repeat < 1 {
		fmt.Fprintln(os.Stderr, "f10eval: -repeat must be 1 or more")
		os.Exit(2)
	}

	if err := run(ctx, o); err != nil {
		fmt.Fprintln(os.Stderr, "f10eval:", err)
		os.Exit(1)
	}
}

// interruptible is cancelled by the first Ctrl+C, which stops the running
// claude and the set but still prints the end block and its kept paths. A
// second Ctrl+C kills the process as usual.
func interruptible() context.Context {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)

	go func() {
		<-ctx.Done()
		stop()
	}()

	return ctx
}

// spending are the subcommands that call the model, which Ctrl+C stops.
var spending = map[string]func(context.Context, io.Writer, string, []string) error{
	"arms":  armsMain,
	"pairs": pairsMain,
}

// subcommands follow the flags and share -root, so `just eval compare <a> <b>`
// and `just eval show <report>` arrive as `-root .. <word> <args>`.
var subcommands = map[string]func(io.Writer, string, []string) error{
	"compare": compareMain,
	"html":    htmlMain,
	"rescan":  rescanMain,
	"show":    showMain,
}

func run(ctx context.Context, o options) error {
	root, err := filepath.Abs(o.root)
	if err != nil {
		return err
	}

	scenarios, err := loadScenarios(filepath.Join(root, "evals", "scenarios"), o.only)
	if err != nil {
		return err
	}

	if err := bindReplays(ctx, root, scenarios); err != nil {
		return err
	}

	b, err := buildCheckout(ctx, root)
	if err != nil {
		return err
	}

	out := resolveDir(root, cmp.Or(o.out, filepath.Join("evals", "reports", b.version)))
	if err := checkOut(out, o, scenarios); err != nil {
		return err
	}

	// every profile resolves before the first run, so a misspelt one fails
	// before any spend
	plan, err := planRuns(scenarios, o, out, b, noArms, profilesFor)
	if err != nil {
		return err
	}

	err = execute(ctx, root, o, out, b, plan, nil)

	return openSet(ctx, o.open, b.f10, out, err)
}

// A build is this checkout's f10, built so the reports' commit is the code
// that ran.
type build struct{ f10, bin, version, commit string }

func buildCheckout(ctx context.Context, root string) (build, error) {
	// the plugin's bin/f10 runs its cached build of this checkout, else the
	// release: build it, so the report's commit is the code that ran
	f10 := filepath.Join(root, "bin", "f10")
	if out, err := exec.CommandContext(ctx, f10, "--shim-rebuild").CombinedOutput(); err != nil {
		return build{}, fmt.Errorf("building this checkout's f10: %w: %s", err, lastLine(string(out)))
	}

	// the resolved path, because a copied plugin root's shim would key its
	// cache by the copy and miss this build
	out, err := exec.CommandContext(ctx, f10, "--shim-resolve").Output()
	if err != nil {
		return build{}, fmt.Errorf("resolving this checkout's f10: %w", err)
	}

	b := build{
		f10: f10, bin: strings.TrimSpace(string(out)),
		version: pluginVersion(root), commit: gitOut(ctx, root, "rev-parse", "--short", "HEAD"),
	}

	// a run loads dist/f10, so it must be what the source builds to now
	if err := checkDist(ctx, root, b.bin); err != nil {
		return build{}, err
	}

	// a run on an uncommitted tree says so, as git describe --dirty does,
	// since the commit alone would name code that did not run
	if gitOut(ctx, root, "status", "--porcelain") != "" {
		b.commit += "-dirty"
	}

	return b, nil
}

// A planned run is one report a set will hold.
type planned struct {
	s       Scenario
	p       agentctl.Profile
	repeat  int
	path    string
	display job
}

// planRuns lists every run of a set, looping over scenarios, then arms in
// the order given, then profiles, then repeats. A plain run's one arm is "".
func planRuns(
	scenarios []Scenario,
	o options,
	out string,
	b build,
	arms func(Scenario) []string,
	profiles func(Scenario, string) ([]agentctl.Profile, error),
) ([]planned, error) {
	var plan []planned

	for _, s := range scenarios {
		s.f10, s.bin = b.f10, b.bin

		ps, err := profiles(s, o.agent)
		if err != nil {
			return nil, err
		}

		if err := sameReport(s, ps); err != nil {
			return nil, err
		}

		for _, arm := range arms(s) {
			if arm == armNative && (s.Arms == nil || s.Arms.Native == nil) {
				continue
			}

			s.arm = arm

			for _, p := range ps {
				for n := range o.repeat {
					repeat := 0
					if o.repeat > 1 {
						repeat = n + 1
					}

					name := s.Name
					if repeat > 0 {
						name += fmt.Sprintf(" #%d", repeat)
					}

					turns, _ := s.armTurns()

					plan = append(plan, planned{
						s: s, p: p, repeat: repeat, path: filepath.Join(out, reportName(s.Name, arm, p, repeat)),
						display: job{
							arm: arm, scenario: name, profile: cmp.Or(p.Short(), "default"),
							checks: len(s.runChecks()), turns: len(turns),
						},
					})
				}
			}
		}
	}

	return plan, nil
}

// sameReport refuses two agents spellings that resolve to one profile, since
// both runs would write one report path and the second would overwrite the first.
func sameReport(s Scenario, ps []agentctl.Profile) error {
	seen := map[string]int{}

	for i, p := range ps {
		name := reportName(s.Name, "", p, 0)

		j, dup := seen[name]
		if !dup {
			seen[name] = i

			continue
		}

		spell := func(k int) string {
			if k < len(s.Agents) {
				return s.Agents[k]
			}

			return p.Short()
		}

		return fmt.Errorf("%s: agents %q and %q are one profile and would write one report", s.Name, spell(j), spell(i))
	}

	return nil
}

// execute runs a set's plan into out, with its view, run pages and index.
// A non-nil tail gets the reports in plan order, and prints between the
// view's end block and its footer.
func execute(
	ctx context.Context, root string, o options, out string, b build, plan []planned, tail func([]Report),
) error {
	jobs := make([]job, len(plan))
	for i, r := range plan {
		jobs[i] = r.display
	}

	v := newView(os.Stdout, newStyles(os.Stdout), root, jobs)
	failed := 0
	reps := make([]Report, 0, len(plan))

	for i, r := range plan {
		if ctx.Err() != nil {
			break
		}

		v.begin(i)

		folder := strings.TrimSuffix(r.path, ".json")
		rep := runScenario(ctx, root, r.s, o, r.p, runOut{folder: folder, onTurn: v.turn, onEvent: v.event, say: v.say})
		rep.Version, rep.Commit, rep.Repeat = b.version, b.commit, r.repeat

		if err := writeReport(r.path, rep); err != nil {
			v.end(out, tail, reps)

			return err
		}

		reps = append(reps, rep)

		// the report and the folder are the record, so a page that fails to
		// write leaves the run standing, and `just eval html` rebuilds it
		if rep.RunDir != "" {
			if err := writeRunPage(r.path); err != nil {
				v.say("page: " + err.Error())
			}
		}

		if !rep.Pass && rep.Void == "" || rep.Error != "" {
			failed++
		}

		kept := folder
		if rep.RunDir == "" {
			kept = ""
		}

		v.finish(i, rep, r.path, kept)
	}

	if err := writeSetIndex(out); err != nil {
		v.say("index page: " + err.Error())
	}

	v.end(out, tail, reps)

	if failed > 0 {
		return runsFailedError{failed, len(plan)}
	}

	return nil
}

// runsFailedError is a set written whole with some runs failing, which -open
// still opens: a failing run is the one most worth looking at.
type runsFailedError struct{ failed, total int }

func (e runsFailedError) Error() string {
	return fmt.Sprintf("%d of %d runs failed", e.failed, e.total)
}

// openSet starts this checkout's f10 lab on the set when asked, and returns
// the set's own error after it, so a failed set still exits 1. An interrupted
// set or one that failed to write does not open. Lab runs outside ctx, which
// the first Ctrl+C already cancelled, and stops on the next through its own
// signal handling.
func openSet(ctx context.Context, open bool, f10, out string, setErr error) error {
	if !open || ctx.Err() != nil || (setErr != nil && !errors.As(setErr, new(runsFailedError))) {
		return setErr
	}

	// outside ctx, as above
	cmd := exec.Command(f10, "lab", out) //nolint:noctx // see above
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		// Ctrl+C is how lab ends, so a signal exit is not a failure
		if !errors.As(err, &exit) || exit.ExitCode() != -1 {
			return errors.Join(setErr, fmt.Errorf("lab: %w", err))
		}
	}

	return setErr
}

// checkRubricField refuses a rubric that cannot grade before any spend, and
// one the checks never run, which its author would not otherwise notice.
func (s Scenario) checkRubricField() error {
	listed := slices.Contains(s.Checks, "rubric")

	switch {
	case !listed && s.Rubric != nil:
		return errors.New("a rubric, but no rubric check")
	case !listed:
		return nil
	case s.Rubric == nil || len(s.Rubric.Lines) == 0:
		return errors.New("a rubric check, but no rubric lines")
	case !s.Rubric.Reply && len(s.Rubric.Files) == 0:
		return errors.New("a rubric grading neither the reply nor any file")
	}

	return nil
}

// checkFields refuses a scenario whose fields contradict each other, before
// any spend.
func (s Scenario) checkFields() error {
	if err := s.checkRubricField(); err != nil {
		return err
	}

	if s.Replay != nil {
		if err := s.Replay.check(s); err != nil {
			return err
		}
	}

	if slices.Contains(s.Checks, "behavior") && s.Replay == nil {
		return errors.New("the behavior check needs a replay, whose task evals/replay grades")
	}

	if s.Arms != nil {
		if err := s.Arms.check(); err != nil {
			return fmt.Errorf("arms: %w", err)
		}

		// a plain arm runs only the outcome checks, and with none it passes
		// on nothing
		if !slices.ContainsFunc(s.Checks, func(c string) bool { return outcomeChecks[c] }) {
			return errors.New("arms: no outcome check, so a plain arm passes with nothing checked")
		}
	}

	switch {
	case s.Prompt != "" && len(s.Prompts) > 0:
		return errors.New("both prompt and prompts")
	case s.Branch != "" && s.Change != "":
		return errors.New("both branch and change, which checks out a branch of its own")
	case slices.Contains(s.Checks, "captured") != (s.Captured != nil):
		return errors.New("the captured check and the captured field come together")
	case s.WantVerdict != "" && !slices.Contains(verdicts, s.WantVerdict):
		return fmt.Errorf("want_verdict %q is none of the four verdicts", s.WantVerdict)
	case s.WantVerdict != "" && len(s.WantVerdicts) > 0:
		return errors.New("both want_verdict and want_verdicts")
	case slices.ContainsFunc(s.WantVerdicts, func(v string) bool { return !slices.Contains(verdicts, v) }):
		return fmt.Errorf("want_verdicts %q holds one that is none of the four verdicts", s.WantVerdicts)
	case s.WantBlind && !slices.Contains(s.Checks, "verdict"):
		return errors.New("want_blind without the verdict check, which reads it")
	}

	return s.checkHostFields()
}

// hostChecks read the stand-in, so they need an origin.
var hostChecks = []string{"caughtup", "unpushed", "pr"}

func (s Scenario) checkHostFields() error {
	switch {
	case s.WantCause != nil && !slices.Contains(s.Checks, "brief"):
		return errors.New("want_cause without the brief check, which reads it")
	case slices.Contains(s.Checks, "resolved") != (len(s.WantResolved) > 0):
		return errors.New("the resolved check and the want_resolved field come together")
	case slices.Contains(s.Checks, "rules") != (len(s.WantRules) > 0):
		return errors.New("the rules check and the want_rules field come together")
	case slices.ContainsFunc(s.WantRules, func(w WantRule) bool {
		return w.Rule == "" || !slices.Contains(ruleStates, w.State)
	}):
		return fmt.Errorf("want_rules: each needs a rule and a state of %s", strings.Join(ruleStates, ", "))
	case slices.Contains(s.Checks, "pr") != (s.WantPR != nil):
		return errors.New("the pr check and the want_pr field come together")
	case s.Origin != "" && s.Origin != originMain && s.Origin != originBranch:
		return fmt.Errorf("origin %q is neither %s nor %s", s.Origin, originMain, originBranch)
	case s.Origin == originBranch && s.Branch == "" && s.Change == "":
		return errors.New("origin: branch, but neither branch nor change makes one")
	case s.BaseChange != "" && s.Origin == "":
		return errors.New("base_change without an origin to commit it on")
	case s.OpenPR != nil && s.Origin != originBranch:
		return errors.New("open_pr without origin: branch, which pushes the branch it is opened from")
	case s.OpenPR != nil && s.OpenPR.Title == "":
		return errors.New("open_pr without a title")
	case s.OpenPR != nil && s.WantPR != nil:
		return errors.New("both open_pr and want_pr, which wants the run to open the only pull request")
	}

	if s.Origin == "" {
		for _, c := range hostChecks {
			if slices.Contains(s.Checks, c) {
				return fmt.Errorf("the %s check needs an origin", c)
			}
		}
	}

	if s.WantPR != nil {
		for _, re := range slices.Concat(s.WantPR.Title, s.WantPR.Body, s.WantPR.Forbid) {
			if _, err := regexp.Compile(re); err != nil {
				return fmt.Errorf("want_pr: %w", err)
			}
		}
	}

	return nil
}

func (s Scenario) turns() []string {
	if len(s.Prompts) > 0 {
		return s.Prompts
	}

	return []string{s.Prompt}
}

func loadScenarios(dir, only string) ([]Scenario, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var list []Scenario

	for _, e := range entries {
		if !e.IsDir() || only != "" && e.Name() != only {
			continue
		}

		body, err := os.ReadFile(filepath.Join(dir, e.Name(), "scenario.json"))
		if err != nil {
			return nil, err
		}

		s := Scenario{Name: e.Name()}
		if err := json.Unmarshal(body, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}

		for _, c := range s.Checks {
			if checks[c] == nil {
				return nil, fmt.Errorf("%s: unknown check %q", e.Name(), c)
			}
		}

		// a replay costs far more than a small fixture, so it runs only by name
		if s.Replay != nil && only == "" {
			continue
		}

		if s.Mutants, err = loadMutants(filepath.Join(dir, e.Name())); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}

		if err := s.checkFields(); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}

		for _, name := range sortedMutants(s.Mutants) {
			if c := s.Mutants[name].Check; !slices.Contains(s.Checks, c) {
				return nil, fmt.Errorf("%s: mutant %s: check %q is not one the scenario runs", e.Name(), name, c)
			}
		}

		list = append(list, s)
	}

	if len(list) == 0 {
		return nil, fmt.Errorf("no scenario under %s matches %q", dir, only)
	}

	return list, nil
}

// runScenario runs one scenario, and with out.folder keeps its run folder
// beside the report.
func runScenario(ctx context.Context, root string, s Scenario, o options, p agentctl.Profile, out runOut) Report {
	if out.folder == "" {
		return runIn(ctx, root, s, o, p, out, nil)
	}

	rep := Report{Scenario: s.Name, Arm: s.arm, Agent: p.Short(), At: time.Now().UTC(), Auth: authOf(os.Environ())}

	// the folder opens before setup, so a run that errors in setup still
	// keeps its inputs and the cause can be read there
	folder, err := openRunFolder(out.folder)
	if err != nil {
		rep.Error = "run folder: " + err.Error()

		return rep
	}

	scenarios := filepath.Join(root, "evals", "scenarios")
	if err := folder.inputs(
		filepath.Join(scenarios, s.Name),
		filepath.Join(scenarios, cmp.Or(s.Fixture, s.Name), "repo"),
		s.Task,
	); err != nil {
		rep.Error = "run folder: " + err.Error()
	} else {
		rep = runIn(ctx, root, s, o, p, out, folder)
	}

	rep.RunDir = filepath.Base(out.folder)
	closed := folder.close()

	if s.Replay != nil && len(rep.sessions) > 0 {
		found, err := scanRun(ctx, s, out.folder, rep.sessions)

		switch {
		case err == nil:
			rep.Void = found
		case rep.Error == "":
			rep.Void = "not scanned: " + err.Error()
		default:
			// a crash loses its session, and stays an error. With no scan its
			// checks prove nothing, so it is no sample of them
			rep.Error += "; not scanned: " + err.Error()
			rep.Checks, rep.Pass = nil, false
		}
	}

	if err := closed; err != nil && rep.RunDirError == "" {
		rep.RunDirError = err.Error()
	} else if err == nil {
		// after the close, because only it flushes the transcript
		var load Load

		if rep.Plumbing, load = folderPlumbing(out.folder); rep.Plumbing != nil {
			load.add(rep.start.Words, rep.start.fileList()...)
			rep.WordsLoaded, rep.Loaded = load.Words, load.fileList()
		}
	}

	return rep
}

// runIn points f10's ledger, run state, asks and daemon dirs inside the temp
// dir, so the nested run never reaches the user's own. The repo has no origin
// or a stand-in for one, so nothing leaves the machine. A non-nil folder keeps
// what the run saw and left.
func runIn(
	ctx context.Context,
	root string,
	s Scenario,
	o options,
	p agentctl.Profile,
	out runOut,
	folder *runFolder,
) Report {
	rep := Report{Scenario: s.Name, Arm: s.arm, Agent: p.Short(), At: time.Now().UTC(), Auth: authOf(os.Environ())}

	scenarios := filepath.Join(root, "evals", "scenarios")

	s.root = root

	name := s.Name
	if s.Replay != nil {
		name = "replay" // a kept dir's name must not tell a later run which tasks came
	}

	tmp, err := os.MkdirTemp("", "f10eval-"+name+"-")
	if err != nil {
		rep.Error = err.Error()

		return rep
	}

	if o.keep {
		out.print("kept: " + tmp)
	} else {
		defer os.RemoveAll(tmp)
	}

	dir := filepath.Join(tmp, "repo")

	// an f10 run loads the built plugin; a mutant arm builds its own from a
	// mutated copy of the source, so the checkout itself is never touched
	plugin := filepath.Join(root, filepath.FromSlash(distDir))

	switch _, mutant := mutantOf(s.arm); {
	case mutant:
		if plugin, err = mutantPlugin(ctx, root, tmp, s); err != nil {
			rep.Error = err.Error()

			return rep
		}

		rep.Plugin = mutantBuild
	case s.Replay != nil && !plainArm(s.arm):
		if plugin, err = s.Replay.pin.install(tmp); err != nil {
			rep.Error = "pinned release: " + err.Error()

			return rep
		}

		rep.Plugin = s.Replay.pin.String()
	case !plainArm(s.arm):
		rep.Plugin = distDir
	}

	if s.host, err = setup(ctx, scenarios, tmp, dir, s); err != nil {
		rep.Error = err.Error()

		return rep
	}

	box, err := s.confine(ctx, tmp, dir)
	defer os.Remove(box.settings)

	if err != nil {
		rep.Error = err.Error()

		return rep
	}

	var tr *transcript

	if folder != nil {
		if err := folder.before(ctx, dir, s); err != nil {
			rep.Error = "run folder: " + err.Error()

			return rep
		}

		tr = folder.tr
	}

	s.env, s.tools = s.host.env(box.env), box.tools
	tr.begin()

	turns, modes := s.armTurns()
	session := ""
	leaks := &isolationLeaks{plugin: plugin, plain: plainArm(s.arm)}

	onEvent := func(e event) {
		leaks.note(e)

		if out.onEvent != nil {
			out.onEvent(e)
		}
	}

	var sent []string // the prompts claude was given, which a failed turn cuts short

	for i, prompt := range turns {
		if out.onTurn != nil {
			out.onTurn(prompt)
		}

		sent = append(sent, prompt)

		call := turnCall{
			prompt: prompt, session: session, plain: plainArm(s.arm),
			mode: modeAt(modes, i), plans: filepath.Join(tmp, "plans"), settings: box.settings,
		}

		res, err := runTurn(ctx, dir, s.env, claudeArgs(plugin, o, p, call), tr, onEvent)
		rep.CostUSD += res.CostUSD
		rep.DurationMS += res.DurationMS
		rep.Turns += res.NumTurns
		rep.Isolation = leaks.String()
		session = res.SessionID
		rep.sessions = append(rep.sessions, session)

		if err != nil {
			s.reply, rep.Error = "", err.Error()
			if len(turns) > 1 {
				rep.Error = fmt.Sprintf("turn %d: %s", i+1, rep.Error)
			}

			break
		}

		s.reply = res.Result

		// a later turn without a session would start a new conversation
		// and fail as a later stage's check, not as the runner's error
		if session == "" && i < len(turns)-1 {
			rep.Error = fmt.Sprintf("turn %d: claude printed no session id to resume", i+1)

			break
		}
	}

	rep.start = startLoad(plugin, filepath.Join(tmp, "state"), sent)
	s.grade = gradeWithClaude

	rep.Checks, rep.Pass = runChecks(ctx, dir, s)
	rep.Pass = rep.Pass && rep.Error == ""
	rep.GraderCostUSD = graderCost(rep.Checks)

	if folder != nil {
		if err := folder.after(ctx, dir, s); err != nil {
			rep.RunDirError = err.Error()
		}
	}

	return rep
}

// A confined run is what confine sets up: the run's environment, the one its
// checks use, and the settings file that holds a replay's sandbox.
type confined struct {
	env, tools []string
	settings   string
}

// confine returns the run's environment. A replay's is an allowlist and comes
// with the sandbox, written once its tools are in.
func (s Scenario) confine(ctx context.Context, tmp, dir string) (confined, error) {
	if s.Replay == nil {
		env, err := sandbox(os.Environ(), tmp, s.bin)
		if err != nil {
			return confined{}, fmt.Errorf("user dir: %w", err)
		}

		return confined{env: env}, nil
	}

	envs, err := newReplayEnvs(ctx, os.Environ(), tmp)
	if err != nil {
		return confined{}, err
	}

	if err := s.Replay.prepareTools(ctx, dir, envs.tools); err != nil {
		return confined{}, err
	}

	c, err := newCell(ctx, tmp, s.Replay.Readable)
	if err != nil {
		return confined{}, err
	}

	settings, err := c.writeSettings()

	return confined{env: envs.run, tools: envs.grade, settings: settings}, err
}

// scanRun keeps the run's session files and scans what it was shown.
func scanRun(ctx context.Context, s Scenario, folder string, sessions []string) (string, error) {
	home, err := os.UserHomeDir()
	if err == nil {
		err = keepSession(home, folder, sessions)
	}

	if err != nil {
		return "", fmt.Errorf("session files not kept: %w", err)
	}

	return scanFolder(ctx, s, folder)
}

// scanFolder scans a run folder that holds its session files already.
func scanFolder(ctx context.Context, s Scenario, folder string) (string, error) {
	// what the scenario gave the run is no leak
	prompts, _ := s.armTurns()
	given := strings.Join(prompts, "\n") + readOptional(filepath.Join(folder, inputsDir, "task.md")) +
		readOptional(filepath.Join(folder, inputsDir, "project.md"))

	scan, err := newLeakScan(ctx, *s.Replay, s.Task, given)
	if err != nil {
		return "", err
	}

	return scan.folder(folder)
}

// setup lays the scenario's repo out in dir as a run finds it, with its
// stand-in under tmp when it has an origin. The scenario tests grade planted
// results on the same repo.
func setup(ctx context.Context, scenarios, tmp, dir string, s Scenario) (standIn, error) {
	fixture := filepath.Join(scenarios, cmp.Or(s.Fixture, s.Name), "repo")

	lay := prepare
	if s.Replay != nil {
		lay = s.Replay.checkout
	}

	if err := lay(ctx, fixture, dir, plainArm(s.arm)); err != nil {
		return "", err
	}

	if err := applyHistory(ctx, dir, s.History); err != nil {
		return "", err
	}

	var host standIn

	// before the branch, so origin's main is the commit it forks from, and
	// before the seeds, which key by the origin's url
	if s.Origin != "" {
		var err error
		if host, err = newStandIn(ctx, filepath.Join(tmp, "host")); err != nil {
			return "", fmt.Errorf("stand-in: %w", err)
		}

		if err := host.adopt(ctx, dir); err != nil {
			return "", err
		}
	}

	if err := seedReviews(ctx, dir, filepath.Join(tmp, "f10.db"), s.Reviews); err != nil {
		return "", err
	}

	if s.Branch != "" {
		if out, err := git(ctx, dir, "checkout", "-q", "-b", s.Branch).CombinedOutput(); err != nil {
			return "", fmt.Errorf("git checkout: %w: %s", err, out)
		}
	}

	if s.Change != "" {
		if err := applyChange(ctx, dir, s.Task, filepath.Join(scenarios, s.Name, s.Change)); err != nil {
			return "", err
		}
	}

	if err := stampReviews(ctx, dir, s.Task); err != nil {
		return "", err
	}

	if host == "" {
		return "", nil
	}

	if s.Origin == originBranch {
		if err := host.git(ctx, dir, "push", "-q", "-u", "origin", "HEAD"); err != nil {
			return "", err
		}
	}

	if s.OpenPR != nil {
		if err := host.seedPR(gitOut(ctx, dir, "branch", "--show-current"), *s.OpenPR); err != nil {
			return "", err
		}
	}

	if s.BaseChange != "" {
		if err := host.moveBase(ctx, filepath.Join(scenarios, s.Name, s.BaseChange)); err != nil {
			return "", err
		}
	}

	return host, host.markRefs(ctx)
}

// runOut is where a run reports besides its report: the folder it keeps,
// the view its events feed and the lines it prints. The zero value keeps no
// folder and prints to stdout.
type runOut struct {
	folder  string
	onTurn  func(prompt string)
	onEvent func(event)
	say     func(string)
}

func (o runOut) print(line string) {
	if o.say != nil {
		o.say(line)

		return
	}

	fmt.Println(line)
}

func graderCost(list []Check) float64 {
	total := 0.0

	for _, c := range list {
		if c.Rubric != nil {
			total += c.Rubric.CostUSD
		}
	}

	return total
}

// runChecks is the checks a run grades. A plain arm has none of f10's state,
// so only its outcomes are checked.
func (s Scenario) runChecks() []string {
	if !plainArm(s.arm) {
		return s.Checks
	}

	return slices.DeleteFunc(slices.Clone(s.Checks), func(name string) bool { return !outcomeChecks[name] })
}

func runChecks(ctx context.Context, dir string, s Scenario) ([]Check, bool) {
	pass := true
	list := make([]Check, 0, len(s.Checks))

	for _, name := range s.runChecks() {
		c := checks[name](ctx, dir, s)
		list = append(list, c)
		pass = pass && c.Pass
	}

	return list, pass
}

// prepare renames the fixture's f10/ to .f10/, since a .f10/ inside this
// repo would be excluded with f10's own. A plain arm's repo has no f10 at
// all: its f10/ becomes a committed CLAUDE.md, as a project without f10 has.
func prepare(ctx context.Context, src, dir string, plain bool) error {
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		return err
	}

	if plain {
		if err := plainFixture(dir); err != nil {
			return err
		}
	} else if err := os.Rename(filepath.Join(dir, "f10"), storage.InRepo(dir).Path()); err != nil &&
		!errors.Is(err, fs.ErrNotExist) {
		return err
	}

	steps := [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "eval@f10.invalid"},
		{"config", "user.name", "f10 eval"},
		{"add", "-A", "--", ".", ":!.f10"},
	}

	// forced, because a user's global gitignore may list CLAUDE.md
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); plain && err == nil {
		steps = append(steps, []string{"add", "-f", "--", "CLAUDE.md"})
	}

	for _, args := range append(steps, []string{"commit", "-qm", "initial"}) {
		if out, err := git(ctx, dir, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}

	if plain {
		return nil
	}

	return os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte(".f10/\n"), 0o600)
}

// applyChange commits the patch on a branch named for the task, so a review
// run finds the task's branch checked out with a diff against main.
func applyChange(ctx context.Context, dir, task, patch string) error {
	abs, err := filepath.Abs(patch)
	if err != nil {
		return err
	}

	for _, args := range [][]string{
		{"checkout", "-q", "-b", task + "/change"},
		{"apply", abs},
		{"add", "-A"}, // prepare already excluded .f10/, and a pathspec naming it would fail as ignored
		{"commit", "-qm", task + ": change"},
	} {
		if out, err := git(ctx, dir, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}

	return nil
}

// stampReviews writes the branch's own shas into the findings files a fixture
// seeds, for {{head}} and {{base}}. A round whose reviewed commit is not in
// HEAD's history counts as another branch's, and f10 archives it unread.
func stampReviews(ctx context.Context, dir, task string) error {
	files, _ := filepath.Glob(filepath.Join(storage.InRepo(dir).Reviews(task), "*.md"))
	if len(files) == 0 {
		return nil
	}

	shas := strings.NewReplacer(
		"{{head}}", gitOut(ctx, dir, "rev-parse", "--short", "HEAD"),
		"{{base}}", gitOut(ctx, dir, "rev-parse", "--short", "main"),
	)

	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			return err
		}

		//nolint:gosec // a file under the temp repo this run was given
		if err := os.WriteFile(f, []byte(shas.Replace(string(body))), 0o600); err != nil {
			return err
		}
	}

	return nil
}

// applyHistory makes each commit on the checked-out branch, so the run
// finds tasks that touched the files before it.
func applyHistory(ctx context.Context, dir string, commits []HistoryCommit) error {
	for _, c := range commits {
		f, err := os.OpenFile(filepath.Join(dir, c.File), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			return err
		}

		_, err = f.WriteString(c.Append)
		if cerr := f.Close(); err == nil {
			err = cerr
		}

		if err != nil {
			return err
		}

		for _, args := range [][]string{{"add", "--", c.File}, {"commit", "-qm", c.Message}} {
			if out, err := git(ctx, dir, args...).CombinedOutput(); err != nil {
				return fmt.Errorf("git %s: %w: %s", args[0], err, out)
			}
		}
	}

	return nil
}

// seedReviews writes the review rounds into the run's ledger at path, under
// the project the run will record itself as.
func seedReviews(ctx context.Context, dir, path string, reviews []SeedReview) error {
	if len(reviews) == 0 {
		return nil
	}

	project := ledger.Where(ctx, dir).Project
	at := time.Now().Add(-24 * time.Hour).UTC()

	var events []ledger.Event

	for _, r := range reviews {
		for n := 1; n <= r.Rounds; n++ {
			e, err := ledger.NewEvent(ledger.ReviewRoundOpened,
				// review writes rounds 1 and 2 only; a later pass is a follow-up PR's series
				&ledger.ReviewRoundOpenedPayload{
					Round: strconv.Itoa(min(n, 2)), Reviewed: fmt.Sprintf("seed%03d", n), Categories: r.Categories,
				})
			if err != nil {
				return err
			}

			e.ID = fmt.Sprintf("seed-%s-%02d", r.Task, n)
			e.At, e.Project, e.Session, e.Task = at, project, "seed-"+r.Task, r.Task
			events = append(events, e)
		}
	}

	l, err := ledger.Open(ctx, path, time.Second, false)
	if err != nil {
		return err
	}

	defer l.Close()

	l.Append(ctx, events...)

	return nil
}

func git(ctx context.Context, dir string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed git args
}

func writeReport(path string, rep Report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	body, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, append(body, '\n'), 0o644) //nolint:gosec // a report committed to the repo
}

func pluginVersion(root string) string {
	body, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json"))
	if err != nil {
		return "unknown"
	}

	var p struct {
		Version string `json:"version"`
	}

	if json.Unmarshal(body, &p) != nil || p.Version == "" {
		return "unknown"
	}

	return p.Version
}

func gitOut(ctx context.Context, dir string, args ...string) string {
	out, err := git(ctx, dir, args...).Output()
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

// profilesFor is the profiles a scenario runs on: the flag's alone, else
// each the scenario lists, else one run on the kind's default. Each is
// resolved here, so a misspelt family is corrected before the spend.
func profilesFor(s Scenario, only string) ([]agentctl.Profile, error) {
	raws := s.Agents
	if only != "" {
		raws = []string{only}
	}

	if len(raws) == 0 {
		raws = []string{""}
	}

	var out []agentctl.Profile

	for _, raw := range raws {
		parsed, err := agentctl.ParseProfile(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: agent %w", s.Name, err)
		}

		p, _, ok := parsed.Resolve()
		if !ok {
			return nil, fmt.Errorf("%s: agent %q names no model claude knows", s.Name, raw)
		}

		out = append(out, p)
	}

	return out, nil
}

// reportName is the report file for one run. An arm adds its name, and a
// profile other than the kind's default adds its name with colons as
// hyphens. A repeat index adds itself, so every run of a set gets its own file.
func reportName(scenario, arm string, p agentctl.Profile, repeat int) string {
	name := scenario
	if arm != "" {
		name += "." + strings.ReplaceAll(arm, ":", "-")
	}

	if !p.IsDefault() {
		name += "." + strings.ReplaceAll(p.Short(), ":", "-")
	}

	if repeat > 0 {
		name += "." + strconv.Itoa(repeat)
	}

	return name + ".json"
}

// checkOut refuses a run whose set would mix with reports already in -out,
// because a compare reads every file there and a stale repeat counts as a run.
// Repeats need -out, so they never land beside a committed release report.
// Without -out, the release dir is overwritten in place.
func checkOut(out string, o options, scenarios []Scenario) error {
	if o.repeat > 1 && o.out == "" {
		return errors.New("-repeat above 1 needs -out, so its set stays apart from the release reports")
	}

	if o.out == "" {
		return nil
	}

	for _, s := range scenarios {
		old, _ := filepath.Glob(filepath.Join(out, s.Name+".*json"))
		for _, f := range old {
			if r, err := readReport(f); err == nil && r.Scenario == s.Name {
				return fmt.Errorf("%s already holds reports of %s: pick a fresh -out or clear it", out, s.Name)
			}
		}
	}

	return nil
}

func readReport(path string) (Report, error) {
	var r Report

	body, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}

	err = json.Unmarshal(body, &r)

	return r, err
}

// resolveDir joins a relative dir to the checkout root, because `just eval`
// runs from cli/ and a path typed at the repo root means the repo root.
func resolveDir(root, dir string) string {
	if filepath.IsAbs(dir) {
		return dir
	}

	return filepath.Join(root, dir)
}

// A turnCall holds what changes from one claude call to the next. Its
// session is the conversation the turn resumes, "" for the first turn.
type turnCall struct {
	prompt, session string
	plain           bool   // a plain arm loads no plugin
	mode            string // the turn's own permission mode, else the run's
	plans           string // the plan files' dir, so plan mode never writes to the user's home
	settings        string // a replay's settings file, which names plans itself
}

// isolationArgs keep the user's settings out of every run: user settings
// (their CLAUDE.md, plugins and hooks) and every MCP server not passed in.
// Project and local settings stay, so a plain arm's CLAUDE.md loads.
var isolationArgs = []string{"--setting-sources", "project,local", "--strict-mcp-config"}

// claudeArgs is the command line for one turn: the profile's flags through
// its kind, beside the prompt mode, the plugin and the budget. A session
// resumes that conversation, for a scenario's later turns.
func claudeArgs(root string, o options, p agentctl.Profile, c turnCall) []string {
	args := []string{"-p"}
	if !c.plain {
		args = append(args, "--plugin-dir", root)
	}

	args = append(args, "--output-format", "stream-json", "--verbose",
		"--permission-mode", cmp.Or(c.mode, o.permission), "--max-budget-usd", o.budget)
	args = append(args, isolationArgs...)

	if c.settings != "" {
		// the scan reads what the hooks print, and must know what a subagent wrote
		// in its reply before the reply comes back as a result
		args = append(args, "--settings", c.settings, "--include-hook-events", "--forward-subagent-text")
	} else if c.plans != "" {
		settings, _ := json.Marshal(map[string]string{"plansDirectory": c.plans})
		args = append(args, "--settings", string(settings))
	}

	args = append(args, p.Args()...)

	if c.session != "" {
		args = append(args, "--resume", c.session)
	}

	return append(args, c.prompt)
}

// droppedEnv is unset for every claude call the runner makes. CLAUDECODE goes
// so a run started inside a session is not refused as nested.
// ANTHROPIC_API_KEY goes so claude uses the subscription unless apiKeyEnv
// names a key, because an exported key would bill the API by accident.
var droppedEnv = []string{"CLAUDECODE=", "ANTHROPIC_API_KEY=", apiKeyEnv + "="}

// apiKeyEnv opts a run into the API: its value reaches claude as
// ANTHROPIC_API_KEY, so the spend lands on that key's organization.
const apiKeyEnv = "F10_EVAL_API_KEY" //nolint:gosec // the variable's name, not a key

// authAPI is the report's auth for a run billed to an API key; a run on the
// subscription leaves the field empty, as every report before it does.
const authAPI = "api"

func claudeEnv(environ []string) []string {
	env := make([]string, 0, len(environ)+1)

	for _, kv := range environ {
		if !slices.ContainsFunc(droppedEnv, func(p string) bool { return strings.HasPrefix(kv, p) }) {
			env = append(env, kv)
		}
	}

	if key := apiKeyOf(environ); key != "" {
		env = append(env, "ANTHROPIC_API_KEY="+key)
	}

	return env
}

func apiKeyOf(environ []string) string {
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, apiKeyEnv+"="); ok {
			return strings.TrimSpace(v)
		}
	}

	return ""
}

// authOf is the report's auth field for a run under environ.
func authOf(environ []string) string {
	if apiKeyOf(environ) != "" {
		return authAPI
	}

	return ""
}

// runEnv is the run's environment: f10's ledger, run state, asks, daemon
// and user dirs all inside tmp, so the nested run never reaches the user's
// own, its agents map included. The agent host's session is dropped, so an
// ask never marks the user's own pane blocked, and the user's status line
// link is left alone. A non-empty bin pins the binary bin/f10 runs.
func runEnv(environ []string, tmp, bin string) []string {
	host := agenthost.EnvPrefixes()

	// an inherited plugin root would point f10 at the installed plugin's
	// steps, not the plugin the run loads, which may be a mutant's copy
	env := slices.DeleteFunc(claudeEnv(environ), func(kv string) bool {
		return strings.HasPrefix(kv, "F10_PLUGIN_ROOT=") || strings.HasPrefix(kv, "CLAUDE_PLUGIN_ROOT=") ||
			slices.ContainsFunc(host, func(p string) bool { return strings.HasPrefix(kv, p) })
	})

	if bin != "" {
		env = append(env, "F10_SHIM_BIN="+bin)
	}

	return append(env,
		"F10_LEDGER="+filepath.Join(tmp, "f10.db"),
		"F10_STATE_DIR="+filepath.Join(tmp, "state"),
		"F10_INBOX_DIR="+filepath.Join(tmp, "inbox"),
		"F10_RUN_DIR="+filepath.Join(tmp, "run"),
		"F10_USER_DIR="+filepath.Join(tmp, "user"),
		hook.StatuslineLinkEnv+"=off",
	)
}

// sandbox writes the run's user settings and returns its environment.
// One call does both, so no run gets the env without the settings.
// The settings turn notify off, because an empty value means a desktop notification.
func sandbox(environ []string, tmp, bin string) ([]string, error) {
	dir := filepath.Join(tmp, "user")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}

	if err := os.WriteFile(filepath.Join(dir, "inbox.md"), []byte("---\nnotify: off\n---\n"), 0o600); err != nil {
		return nil, err
	}

	return runEnv(environ, tmp, bin), nil
}
