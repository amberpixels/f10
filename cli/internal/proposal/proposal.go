// Package proposal counts the regressions behind a change to how a project
// works: the candidates over their threshold, each with the rows a user can
// check. Audit words each one as an edit to an instruction file, and
// nothing here writes anything.
package proposal

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/history"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/regression"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// The thresholds: a candidate with fewer rows or tasks behind it is not
// made, because one bad week should not rewrite a flow.
const (
	RowThreshold  = 3
	TaskThreshold = 10

	// Lookback is how far back rows and tasks count. Audits run days apart,
	// so the audited window alone would split one kind of miss over several.
	Lookback = 90 * 24 * time.Hour

	// MinAge is how old a task must be to count as never having regressed:
	// half the bugs here were found more than 19 days after their origin.
	MinAge = 30 * 24 * time.Hour
)

// The kinds of candidate, each named for the edit it leads to.
const (
	ReviewQuestion = "review-question"
	FlowReview     = "flow-review"
	ReviewAgain    = "review-again"
	JudgeGuardrail = "judge-guardrail"
	PlanTest       = "plan-test"
	LighterFlow    = "lighter-flow"
)

// None is the text form of no candidate.
const None = "No proposal over its threshold."

// Task is one task of the lookback: its primary area and its newest commit.
type Task struct {
	ID   string
	Area string
	At   time.Time
	// Touched is every directory the task changed a file in.
	Touched []string
}

// Input is the project's regression_found rows and the lookback tasks'
// sessions (history.ReadLedger), with the tasks themselves.
type Input struct {
	Events []ledger.Event
	Tasks  []Task
	Since  time.Time // rows found before it do not count
	Now    time.Time
}

// Row is one regression behind a candidate.
type Row struct {
	ID       string    `json:"id"` // the regression_found row's ledger id
	Bug      string    `json:"bug"`
	Origin   string    `json:"origin"`
	Lines    []string  `json:"lines"`
	Class    string    `json:"class"`
	Type     string    `json:"fault_type,omitempty"`
	Trigger  string    `json:"fault_trigger,omitempty"`
	Question string    `json:"reviewer_question,omitempty"`
	Reason   string    `json:"unreviewed_reason,omitempty"`
	Note     string    `json:"note,omitempty"`
	Stated   bool      `json:"reason_stated,omitempty"` // the debug step's reading, not evidence
	At       time.Time `json:"at"`
}

// Candidate is one proposal the counts support.
type Candidate struct {
	Key       string   `json:"key"`
	Kind      string   `json:"kind"`
	Areas     []string `json:"areas"`
	Threshold int      `json:"threshold"`
	Rows      []Row    `json:"rows,omitempty"`
	Tasks     []string `json:"tasks,omitempty"` // lighter-flow's evidence
	Line      string   `json:"line"`
}

// Build is every candidate over its threshold, by key.
func Build(in Input) []Candidate {
	groups := map[string]*Candidate{}

	add := func(kind, key string, areas []string, r Row) {
		c := groups[key]
		if c == nil {
			c = &Candidate{Key: key, Kind: kind, Threshold: RowThreshold}
			groups[key] = c
		}

		c.Rows = append(c.Rows, r)

		for _, a := range areas {
			if !slices.Contains(c.Areas, a) {
				c.Areas = append(c.Areas, a)
			}
		}
	}

	for _, f := range history.LatestRegressions(in.Events, in.Since) {
		r := row(f)

		for _, k := range Keys(f) {
			add(k.Kind, k.Key, k.Areas, r)
		}
	}

	out := []Candidate{}

	for _, c := range groups {
		if len(c.Rows) >= c.Threshold {
			slices.Sort(c.Areas)
			c.Line = c.line()
			out = append(out, *c)
		}
	}

	out = append(out, lighter(in)...)
	slices.SortFunc(out, func(a, b Candidate) int { return cmp.Compare(a.Key, b.Key) })

	return out
}

// Key is one candidate a regression counts toward, with the areas it adds.
type Key struct {
	Kind  string
	Key   string
	Areas []string
}

// Keys is the candidates f counts toward. Build groups by it and the
// measure of an accepted change counts by it, so the two never differ.
// A recorded change stores its key, so a key's spelling must not change.
func Keys(f history.Found) []Key {
	// a doubtful origin under a proposal would be a guess twice over
	if f.GetConfidence() == regression.Unclear {
		return nil
	}

	var (
		out     []Key
		areas   = Areas(f.GetLines())
		trigger = f.GetFaultTrigger()
	)

	switch f.GetClass() {
	case regression.Missed:
		if trigger != "" {
			out = append(out, Key{ReviewQuestion, ReviewQuestion + ":" + trigger, areas})
		}
	case regression.Unreviewed:
		switch f.GetUnreviewedReason() {
		case regression.NoReviewStep:
			for _, a := range areas {
				out = append(out, Key{FlowReview, FlowReview + ":" + a, []string{a}})
			}
		case regression.ChangedAfterReview:
			out = append(out, Key{ReviewAgain, ReviewAgain, areas})
		}
	case regression.OutOfReach:
		// a judge can weigh a review trigger before code exists, a test
		// trigger needs a test
		group := regression.TriggerGroupOf(trigger)

		for _, a := range areas {
			switch group {
			case "":
			case "review":
				out = append(out, Key{JudgeGuardrail, JudgeGuardrail + ":" + a, []string{a}})
			default:
				out = append(out, Key{PlanTest, PlanTest + ":" + a + ":" + group, []string{a}})
			}
		}
	}

	return out
}

// Class is the regression class a kind counts, "" for lighter-flow, which
// counts tasks.
func Class(kind string) string {
	switch kind {
	case ReviewQuestion:
		return regression.Missed
	case FlowReview, ReviewAgain:
		return regression.Unreviewed
	case JudgeGuardrail, PlanTest:
		return regression.OutOfReach
	}

	return ""
}

// ProjectWide reports a kind counted across the project, whose areas only
// say where its rows were.
func ProjectWide(kind string) bool { return kind == ReviewQuestion || kind == ReviewAgain }

func row(f history.Found) Row {
	return Row{
		ID:       f.ID,
		Bug:      f.Bug,
		Origin:   f.GetOriginTask(),
		Lines:    f.GetLines(),
		Class:    f.GetClass(),
		Type:     f.GetFaultType(),
		Trigger:  f.GetFaultTrigger(),
		Question: f.GetReviewerQuestion(),
		Reason:   f.GetUnreviewedReason(),
		Note:     f.GetNote(),
		Stated:   strings.Contains(f.GetNote(), regression.StatedNote),
		At:       f.At,
	}
}

// Areas is the directories of a row's `path:lines` entries, so a row sits
// in the code that was faulty and not everywhere its origin task touched.
func Areas(lines []string) []string {
	var out []string

	for _, l := range lines {
		file, _, _ := strings.Cut(l, ":")
		if file = strings.TrimSpace(file); file == "" {
			continue
		}

		if dir := path.Dir(file); !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}

	slices.Sort(out)

	return out
}

// lighter is each area whose aged, reviewed tasks never regressed and
// mostly fixed nothing in review.
func lighter(in Input) []Candidate {
	ids := make([]string, len(in.Tasks))
	for i, t := range in.Tasks {
		ids[i] = t.ID
	}

	facts := history.TaskFacts(in.Events, ids, time.Time{}) // a regression at any time counts
	byArea := map[string][]Task{}

	// an area whose own lines regressed is not clean, whatever task the
	// fault came from and however old it is
	faulty := map[string]bool{}

	for _, f := range history.LatestRegressions(in.Events, time.Time{}) {
		for _, a := range Areas(f.GetLines()) {
			faulty[a] = true
		}
	}

	for _, t := range in.Tasks {
		if t.Area != "" {
			byArea[t.Area] = append(byArea[t.Area], t)
		}
	}

	var out []Candidate

	for area, tasks := range byArea {
		var (
			aged  []string
			fixed []int
			clean = !faulty[area]
		)

		for _, t := range tasks {
			f := facts[strings.ToUpper(t.ID)]
			if len(f.Regressions) > 0 {
				clean = false

				break
			}

			if f.Rounds == 0 || in.Now.Sub(t.At) < MinAge {
				continue
			}

			n := 0
			for _, c := range f.Categories {
				n += c.Fixed
			}

			aged, fixed = append(aged, t.ID), append(fixed, n)
		}

		if !clean || len(aged) < TaskThreshold || median(fixed) != 0 {
			continue
		}

		slices.Sort(aged)

		c := Candidate{
			Key: LighterFlow + ":" + area, Kind: LighterFlow, Areas: []string{area},
			Threshold: TaskThreshold, Tasks: aged,
		}
		c.Line = c.line()
		out = append(out, c)
	}

	return out
}

// median is the upper median, so one fixed finding in half the tasks counts.
func median(vs []int) int {
	if len(vs) == 0 {
		return 0
	}

	s := slices.Sorted(slices.Values(vs))

	return s[len(s)/2]
}

func (c Candidate) line() string {
	if c.Kind == LighterFlow {
		return fmt.Sprintf("%s: %d tasks, threshold %d, no regression (%s)",
			c.Key, len(c.Tasks), c.Threshold, strings.Join(c.Tasks, ", "))
	}

	bugs := make([]string, len(c.Rows))
	for i, r := range c.Rows {
		bugs[i] = r.Bug + " from " + r.Origin
	}

	return fmt.Sprintf("%s: %d %s, threshold %d (%s)", c.Key, len(c.Rows),
		textx.Plural(len(c.Rows), "row", "rows"), c.Threshold, strings.Join(bugs, ", "))
}

// Lines is the text form: one line per candidate.
func Lines(cs []Candidate) []string {
	if len(cs) == 0 {
		return []string{None}
	}

	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Line
	}

	return out
}
