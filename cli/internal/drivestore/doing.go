package drivestore

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// A Work is the step a task is at, where the drive knows it closer than the
// skill in flight says. Only a running drive's counts: one that died leaves
// it behind, so every reader checks the drive's lease first.
type Work struct {
	Step string `yaml:"step"`
	// Agent is a step the task's agent takes, not the drive
	Agent bool      `yaml:"agent,omitempty"`
	Since time.Time `yaml:"since"`
	// SlowAfter is how long the step may take before it shows as slow, 0 for
	// one that never does
	SlowAfter time.Duration `yaml:"slow_after,omitempty"`
	// Look is what to look at once it is slow: a log's path or a url
	Look string `yaml:"look,omitempty"`
	// On is what the step is about, in the words its phrase takes
	On string `yaml:"on,omitempty"`
	// Head is the commit a wait for CI is about
	Head string `yaml:"head,omitempty"`
}

// The steps a Work names. The first group is the drive's, the second the
// agent's in a catchup, and the last waits for somebody.
const (
	StepIntegrate = "integrate" // brings the base in
	StepTest      = "test"      // runs verify, by the agent where only it can
	StepPush      = "push"
	StepReady     = "ready" // reads whether the branch can merge
	StepCI        = "ci"
	StepMerge     = "merge"
	StepCleanup   = "cleanup"

	StepSettle = "settle" // settles a conflict, or what a turn left of one
	StepFix    = "fix"    // fixes what verify found

	StepSignOff = "sign-off" // finish waits for a person to accept a task
	StepTurn    = "turn"     // the first prompt waits for another turn to end
)

// Who a Doing belongs to.
const (
	ByDrive = "daemon"
	ByAgent = "agent"
	ByWait  = "wait" // nobody works: it waits
)

// A Doing is what goes on with a task, in words every surface prints.
type Doing struct {
	By   string `json:"by"`
	Step string `json:"step,omitempty"` // the Work's, "" for a wait the phase alone says
	Text string `json:"text"`
	// What and Why are Text's two parts, set only where it has a reason
	What  string    `json:"what,omitempty"`
	Why   string    `json:"why,omitempty"`
	Since time.Time `json:"since,omitzero"` // zero where nobody kept it
	// SlowAt is when it starts to count as slow, zero for never
	SlowAt time.Time `json:"slow_at,omitzero"`
	Look   string    `json:"look,omitempty"`
}

// Slow reports a step that takes longer than such steps do.
func (d Doing) Slow(now time.Time) bool { return !d.SlowAt.IsZero() && !now.Before(d.SlowAt) }

// Line is the phrase with its age: "testing before the push, 2m".
func (d Doing) Line(now time.Time) string {
	line := d.Text
	if line != "" && !d.Since.IsZero() {
		line += ", " + textx.Age(now, d.Since)
	}

	if d.Slow(now) {
		line += ", slow"
	}

	return line
}

// SlowLine is Line, and where to look once the step is slow.
func (d Doing) SlowLine(now time.Time) string {
	line := d.Line(now)
	if d.Slow(now) && d.Look != "" {
		line += ": look at " + d.Look
	}

	return line
}

// text is the step's phrase. A person reads it, so it names no step of f10's.
func (w *Work) text() string {
	switch w.Step {
	case StepIntegrate:
		return "bringing in " + w.base()
	case StepTest:
		if w.On != "" {
			return "testing before " + w.On
		}

		return "testing the branch"
	case StepPush:
		return "pushing"
	case StepReady:
		return "checking that it can merge"
	case StepCI:
		return "waiting for CI"
	case StepMerge:
		return "merging"
	case StepCleanup:
		return "cleaning up"
	case StepSettle:
		return "settling a conflict with " + w.base()
	case StepFix:
		return "fixing what the tests found"
	case StepSignOff, StepTurn:
		return "waiting for " + w.On
	}

	return ""
}

func (w *Work) base() string {
	if base := strings.TrimPrefix(w.On, "origin/"); base != "" {
		return base
	}

	return "its base"
}

// by is whose step it is.
func (w *Work) by() string {
	switch {
	case w.Step == StepSignOff || w.Step == StepTurn:
		return ByWait
	case w.Agent:
		return ByAgent
	}

	return ByDrive
}

// Doing is what goes on with t, false when the record says no more than the
// skill in flight. It counts only while t's drive runs.
func (t *Task) Doing() (Doing, bool) {
	if t.Outcome != nil {
		return Doing{}, false
	}

	if w := t.Work; w != nil {
		if text := w.text(); text != "" {
			d := Doing{By: w.by(), Step: w.Step, Text: text, Since: w.Since, Look: w.Look}
			if w.SlowAfter > 0 {
				d.SlowAt = w.Since.Add(w.SlowAfter)
			}

			return d, true
		}
	}

	wait := func(text string) (Doing, bool) { return Doing{By: ByWait, Text: text}, true }

	base := t.After
	if base == "" {
		base = "its base"
	}

	switch {
	case t.Queued:
		return wait("queued")
	case t.Phase == PhaseParked:
		return wait("waiting on " + base)
	case t.Phase == PhaseWaiting && t.Checks != "":
		return Doing{By: ByDrive, Text: "waiting for CI"}, true
	case t.Phase == PhaseWaiting:
		return wait("waiting to finish after " + base)
	case t.Held != "" && t.Skill != "":
		return Doing{By: ByWait, Text: t.Held, What: t.HeldWhat, Why: t.HeldWhy}, true
	}

	return Doing{}, false
}

// A DoingOn is what a running drive does with one of its rows.
type DoingOn struct {
	Doing

	Row string // the task as typed
}

// DoingAll is what goes on with every task of the running drives under root,
// the newest drive first. A record with nothing under way is passed over
// unparsed, because every board and status read asks this.
func DoingAll(root string) []DoingOn {
	if root == "" {
		return nil
	}

	var out []DoingOn

	ns, _ := numbers(root) // an unread dir lists nothing
	for _, n := range slices.Backward(ns) {
		raw, err := os.ReadFile(recordPath(root, n))
		if err != nil || !underWay(raw) {
			continue
		}

		if _, running := Probe(root, DriveKey(n)); !running {
			continue
		}

		rec, err := Read(root, n)
		if err != nil || rec.Cancelled != nil {
			continue
		}

		for i := range rec.Tasks {
			if d, ok := rec.Tasks[i].Doing(); ok {
				out = append(out, DoingOn{Row: rec.Tasks[i].ID, Doing: d})
			}
		}
	}

	return out
}

// underWay reports a record's file holding a field Doing reads.
func underWay(raw []byte) bool {
	for _, key := range []string{"work:", "queued:", "held:", "phase: " + PhaseParked, "phase: " + PhaseWaiting} {
		if bytes.Contains(raw, []byte(key)) {
			return true
		}
	}

	return false
}

// DoingFor is what all says of task's work on branch, false for nothing.
func DoingFor(all []DoingOn, task, branch string) (Doing, bool) {
	for _, d := range all {
		if ref.TypedOn(d.Row, task, branch) {
			return d.Doing, true
		}
	}

	return Doing{}, false
}

// Hold keeps why the skill in flight is not sent yet, and with nothing to
// say drops it.
func (t *Task) Hold(what, why string) {
	t.Held, t.HeldWhat, t.HeldWhy = "", what, why
	if what != "" {
		t.Held = what + ": " + why
	}
}
