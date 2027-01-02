package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/fsx"
)

// stepExt is the line the status line shows of a session's own run.
const stepExt = ".step"

// SetRoad records the flow the run follows, whole: the leading plan and the
// trailing finish with the entries ship runs. It is what a place is counted in.
func (r *Run) SetRoad(f flow.Flow) { r.Road = f.Written() }

// RoadFlow is the recorded road, nil for a run that recorded none.
func (r *Run) RoadFlow() flow.Flow { return flow.Of(r.Road) }

// phase is the phase a run is at or stopped in, "" for one between phases.
func (r *Run) phase() string {
	for _, p := range slices.Backward(Phases) {
		if s := r.Status(p); s == "running" || Stopped(s) {
			return p
		}
	}

	return ""
}

// Place is where the run is in its road, counted from 1, and how many entries
// that has. It is 0, 0 where nothing recorded it, since a guess would differ
// from one page to the next.
func (r *Run) Place() (int, int) {
	road := r.RoadFlow()

	switch r.phase() {
	case "plan":
		if road.Plans() {
			return 1, len(road)
		}
	case "ship":
		// a pipeline the road does not hold was declared by hand
		if r.At > 0 && r.At <= len(r.Pipeline) && slices.Equal(road.Ship().Strings(), r.Pipeline) {
			if road.Plans() {
				return r.At + 1, len(road)
			}

			return r.At, len(road)
		}
	}

	return 0, 0
}

// Words are the words of the step the run is at, empty for a run at none.
func (r *Run) Words() flow.Words {
	switch r.phase() {
	case "capture":
		return flow.WordsOf(flow.Entry{Step: "capture"})
	case "plan":
		// a stale task's judge and a bug's debug come before the plan itself
		switch r.Leaf {
		case "judge":
			return flow.JudgeWords("task")
		case "debug":
			return flow.WordsOf(flow.Entry{Step: "debug"})
		}

		return flow.WordsOf(flow.Entry{Step: "plan"})
	case "ship":
		return r.shipWords()
	}

	return flow.Words{}
}

func (r *Run) shipWords() flow.Words {
	// inside an entry only the unit says which part of it runs
	switch r.Unit {
	case "ci", "catchup", "resolve":
		return flow.WordsOf(flow.Entry{Step: r.Unit})
	}

	if r.Leaf == "" {
		return flow.Words{}
	}

	entries := r.Entries()

	at := r.At - 1
	if at < 0 || at >= len(entries) || entries[at].String() != r.Leaf {
		// a part run by hand (catchup) keeps the place of the entry it guards
		at = -1
		if r.At == 0 {
			at = slices.IndexFunc(entries, func(e flow.Entry) bool { return e.String() == r.Leaf })
		}
	}

	if at < 0 {
		return flow.WordsOf(flow.Parse(r.Leaf))
	}

	return entries.WordsAt(at)
}

func (r *Run) counted(text string) string {
	if at, of := r.Place(); text != "" && of > 0 {
		return fmt.Sprintf("%s (%d of %d)", text, at, of)
	}

	return text
}

// StepDoing is what the run does now and where that is in its road, such as
// "Building (3 of 9)". Every place that says where a run is prints it.
func (r *Run) StepDoing() string { return r.counted(r.Words().Doing) }

// StepName is the step a run is at or stopped on, such as "Build (3 of 9)".
func (r *Run) StepName() string { return r.counted(r.Words().Name) }

// Inline is a step's text inside a line: "building (3 of 9)".
func Inline(text string) string {
	if text == "" {
		return ""
	}

	return strings.ToLower(text[:1]) + text[1:]
}

// StepPath holds the session's line.
func StepPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+stepExt)
}

// writeStep writes the line as `<updated> <text>`, and removes it once the
// run does nothing. The renderer drops a line older than the run's TTL.
func (r *Run) writeStep(dir string) error {
	path := StepPath(dir, r.Session)

	text := ""
	if r.Running() {
		text = Inline(r.StepDoing())
	}

	if text == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("state: %w", err)
		}

		return nil
	}

	line := fmt.Appendf(nil, "%d %s\n", r.Updated.Unix(), oneLine(text))
	if err := fsx.WriteFile(path, line, 0o600); err != nil {
		return fmt.Errorf("state: %w", err)
	}

	return nil
}

// RecordRoad keeps the session's road before ship starts its own. A run that
// ship already walks keeps the one it recorded.
func (r *Run) RecordRoad(f flow.Flow) bool {
	if len(f) == 0 || len(r.Pipeline) > 0 || slices.Equal(r.Road, f.Written()) {
		return false
	}

	r.SetRoad(f)

	return true
}
