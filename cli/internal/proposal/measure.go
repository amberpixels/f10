package proposal

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/history"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/notation"
	"github.com/amberpixels/f10/cli/internal/regression"
)

// NoChange is the text form of no recorded change.
const NoChange = "No process change recorded."

// MeasureInput is the project's process_changed, regression_found and
// task_finished rows, with the tasks git knows since the lookback ahead of
// the oldest change.
type MeasureInput struct {
	Events []ledger.Event
	Tasks  []Task
	Now    time.Time
}

// Period is one side of a change: the tasks finished in it that have had
// MinAge to regress, and the regressions traced to them within MinAge.
type Period struct {
	// Regressions are those the change's own rule counts; Any is every
	// regression in its scope, which is the count to read when the edit
	// itself keeps the rule from matching again.
	Regressions   int      `json:"regressions"`
	Any           int      `json:"regressions_any"`
	Tasks         int      `json:"tasks"`
	PerHundred    *float64 `json:"per_hundred"`
	PerHundredAny *float64 `json:"per_hundred_any"`
}

// After is the period since the change, with the tasks still too young to count.
type After struct {
	Period

	Young int `json:"young"`
}

// Measure is one accepted change and the regression rate on each side of it.
type Measure struct {
	Key         string    `json:"key"`
	Kind        string    `json:"proposal"`
	Class       string    `json:"class"`
	Areas       []string  `json:"areas"`
	ProjectWide bool      `json:"project_wide"`
	Bugs        []string  `json:"bugs"`
	Tasks       []string  `json:"tasks,omitempty"`
	File        string    `json:"file"`
	Instruction string    `json:"instruction"`
	Report      string    `json:"report,omitempty"`
	At          time.Time `json:"at"`
	Before      Period    `json:"before"`
	After       After     `json:"after"`
	// Early says too few tasks have aged since the change for a rate to mean anything.
	Early bool `json:"early"`
}

// Changes is the project's process_changed rows, oldest first.
func Changes(events []ledger.Event) []ledger.Event {
	var out []ledger.Event

	for _, e := range events {
		if e.Kind == ledger.ProcessChanged {
			out = append(out, e)
		}
	}

	return out
}

// finishes is each task's newest finish that landed, by upper-cased id.
func finishes(events []ledger.Event) map[string]time.Time {
	out := map[string]time.Time{}

	for _, e := range events {
		if e.Kind != ledger.TaskFinished {
			continue
		}

		if p, err := ledger.Decode[*ledger.TaskFinishedPayload](e); err == nil && p.GetWontDo() != "" {
			continue
		}

		for id := range strings.SplitSeq(e.FinishedTask(), notation.Bundle) {
			if id = strings.ToUpper(strings.TrimSpace(id)); id != "" && e.At.After(out[id]) {
				out[id] = e.At
			}
		}
	}

	return out
}

// Measured is every recorded change with its rate before and after. A
// regression belongs to the period its origin task finished in, because a
// bug found after the change in code shipped before it says nothing about it.
func Measured(in MeasureInput) []Measure {
	var (
		done  = finishes(in.Events)
		found = history.LatestRegressions(in.Events, time.Time{})
		tasks = map[string]Task{}
		out   = []Measure{}
	)

	for _, t := range in.Tasks {
		tasks[strings.ToUpper(t.ID)] = t
	}

	for _, e := range Changes(in.Events) {
		p, err := ledger.Decode[*ledger.ProcessChangedPayload](e)
		if err != nil {
			continue
		}

		m := Measure{
			Key: p.GetKey(), Kind: p.GetProposal(), Class: p.GetClass(), Areas: p.GetAreas(),
			ProjectWide: p.GetProjectWide(), Bugs: p.GetBugs(), Tasks: p.GetTasks(),
			File: p.GetFile(), Instruction: p.GetInstruction(), Report: p.GetReport(), At: e.At,
		}

		// side is the period a task finished at fin counts in, nil for none
		side := func(fin time.Time) *Period {
			switch {
			case fin.Before(m.At.Add(-Lookback)), in.Now.Sub(fin) < MinAge:
				return nil
			case fin.Before(m.At):
				return &m.Before
			}

			return &m.After.Period
		}

		for id, fin := range done {
			if !m.counts(tasks[id]) {
				continue
			}

			if s := side(fin); s != nil {
				s.Tasks++
			} else if !fin.Before(m.At) {
				m.After.Young++
			}
		}

		for _, f := range found {
			origin := strings.ToUpper(f.GetOriginTask())

			fin, ok := done[origin]
			// both periods get the same MinAge for a bug to surface, and a
			// regression counts only with its origin, so both numbers come
			// from the same tasks
			if !ok || f.GetConfidence() == regression.Unclear || f.First.Sub(fin) > MinAge ||
				!m.counts(tasks[origin]) {
				continue
			}

			s := side(fin)
			if s == nil {
				continue
			}

			matching, inScope := m.regression(f, tasks[origin])
			if matching {
				s.Regressions++
			}

			if inScope {
				s.Any++
			}
		}

		m.Before.rate()
		m.After.rate()
		m.Early = m.After.Tasks < TaskThreshold

		out = append(out, m)
	}

	return out
}

func (p *Period) rate() {
	if p.Tasks == 0 {
		return
	}

	per, perAny := 100*float64(p.Regressions)/float64(p.Tasks), 100*float64(p.Any)/float64(p.Tasks)
	p.PerHundred, p.PerHundredAny = &per, &perAny
}

func (p *Period) text() string {
	if p.Tasks == 0 {
		return "no task counted"
	}

	return fmt.Sprintf("%d in %d tasks (%.1f per 100), %d of any class (%.1f)",
		p.Regressions, p.Tasks, *p.PerHundred, p.Any, *p.PerHundredAny)
}

// Lines is the change's two text lines: what was accepted, then the rates.
func (m *Measure) Lines() []string {
	evidence := m.Bugs
	if len(evidence) == 0 {
		evidence = m.Tasks
	}

	after := "after " + m.After.text()
	if m.Early {
		after = fmt.Sprintf("after: too early, %d of %d tasks counted, %d younger than %d days",
			m.After.Tasks, TaskThreshold, m.After.Young, int(MinAge.Hours()/24))
	}

	return []string{
		fmt.Sprintf("%s  accepted %s  %s  (%s)", m.Key, m.At.Local().Format(time.DateOnly), m.File,
			strings.Join(evidence, ", ")),
		"  before " + m.Before.text() + "  " + after,
	}
}

// counts reports a finished task in the change's scope. lighter-flow counts
// the tasks whose primary area it is, the set its regressions are traced
// to, since a task touches several directories.
func (m *Measure) counts(t Task) bool {
	switch {
	case m.Kind == LighterFlow:
		return slices.Contains(m.Areas, t.Area)
	case m.ProjectWide:
		return true
	}

	return slices.ContainsFunc(t.Touched, func(dir string) bool { return slices.Contains(m.Areas, dir) })
}

// regression reports whether f is one the change's rule counts, and whether
// it is in the change's scope whatever its class.
func (m *Measure) regression(f history.Found, origin Task) (bool, bool) {
	if m.Kind == LighterFlow {
		in := slices.Contains(m.Areas, origin.Area)

		return in, in
	}

	matching := slices.ContainsFunc(Keys(f), func(k Key) bool { return k.Key == m.Key })
	inScope := m.ProjectWide || slices.ContainsFunc(Areas(f.GetLines()), func(dir string) bool {
		return slices.Contains(m.Areas, dir)
	})

	return matching, inScope
}
