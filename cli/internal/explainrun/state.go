package explainrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// The states of a run.
const (
	Running = "running"
	Done    = "done"
	Failed  = "failed"
	Stopped = "stopped"
	// Interrupted is a run whose process went away. A daemon that has the
	// time writes it, and otherwise it is read from the slot nobody holds.
	Interrupted = "interrupted"
)

const interruptedReason = "the daemon stopped while it ran"

// AtOnce is how many runs the machine makes at a time, questions included.
const AtOnce = 2

// keep is how long a finished run's file stays.
const keep = 7 * 24 * time.Hour

// A Run is one explain or one answer, as its file holds it.
type Run struct {
	ID      string    `json:"id"`
	About   string    `json:"about"`
	Subject string    `json:"subject"`
	Asked   string    `json:"asked,omitempty"`
	Task    string    `json:"task,omitempty"`
	State   string    `json:"state"`
	Reason  string    `json:"reason,omitempty"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	// Record is what the run wrote, or the explain a question is about.
	Record   string `json:"record,omitempty"`
	Question string `json:"question,omitempty"`
	Beat     int    `json:"beat,omitempty"`
	// Whole says the question was about the whole explain, and Beat is only
	// where it stands.
	Whole bool `json:"whole,omitempty"`
	// Slot is the machine's slot the run holds while it is alive.
	Slot int `json:"slot"`
}

// ErrNoRun is an id no run of the project has.
var ErrNoRun = errors.New("no such explain run")

var runID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{6}$`)

func runsDir(root storage.Root) string { return filepath.Join(root.Explains(), "runs") }

func runFile(root storage.Root, id string) string { return filepath.Join(runsDir(root), id+".json") }

// slotPath is a lease of the machine, not of a project. The kernel drops it
// with the process, so it says whether a run is still alive.
func slotPath(n int) string {
	return filepath.Join(daemon.RunDir(), "explain-"+strconv.Itoa(n)+".lock")
}

func (r Run) alive() bool {
	holder, held := flock.Probe(slotPath(r.Slot))
	id, _, _ := strings.Cut(holder, " ")

	return held && id == r.ID
}

func (r Run) save(root storage.Root) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}

	return fsx.WriteFile(runFile(root, r.ID), append(raw, '\n'), 0o600)
}

// Get is the run named id.
func Get(root storage.Root, id string) (Run, error) {
	if !runID.MatchString(id) {
		return Run{}, ErrNoRun
	}

	r, err := readRun(root, id)
	if err != nil || r.State != Running || r.alive() {
		return r, err
	}

	// a run writes its end before it lets the slot go, so one that ended
	// between the two reads has said how by now
	if r, err = readRun(root, id); err == nil && r.State == Running {
		r.State, r.Reason = Interrupted, interruptedReason
	}

	return r, err
}

func readRun(root storage.Root, id string) (Run, error) {
	raw, err := os.ReadFile(runFile(root, id))
	if err != nil {
		return Run{}, ErrNoRun
	}

	var r Run
	if err := json.Unmarshal(raw, &r); err != nil {
		return Run{}, fmt.Errorf("reading the explain run %s: %w", id, err)
	}

	return r, nil
}

// List is the project's runs, newest first. One that cannot be read is left out.
func List(root storage.Root) []Run {
	files, _ := filepath.Glob(filepath.Join(runsDir(root), "*.json"))
	slices.Sort(files)
	slices.Reverse(files)

	var out []Run

	for _, f := range files {
		if r, err := Get(root, strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			out = append(out, r)
		}
	}

	return out
}

func prune(root storage.Root, now time.Time) {
	for _, r := range List(root) {
		if r.State != Running && now.Sub(r.Started) > keep {
			_ = os.Remove(runFile(root, r.ID))
		}
	}
}

// lock serializes the project's starts, and the writes to its records.
func lock(root storage.Root) (func(), error) {
	return flock.Wait(filepath.Join(runsDir(root), "lock"), 10*time.Second)
}

// A BusyError is a start past AtOnce, naming what runs now.
type BusyError struct{ Running []string }

func (e BusyError) Error() string {
	return fmt.Sprintf("%d explains run at once on this machine, and these do now: %s. Wait for one to end, or stop it",
		AtOnce, strings.Join(e.Running, "; "))
}

func takeSlot(id, subject string) (*flock.Lease, int, error) {
	var busy BusyError

	for n := 1; n <= AtOnce; n++ {
		l, err := flock.Acquire(slotPath(n), id+" "+subject)
		if err == nil {
			return l, n, nil
		}

		held, ok := errors.AsType[flock.HeldError](err)
		if !ok {
			return nil, 0, err
		}

		_, what, _ := strings.Cut(held.Holder, " ")
		busy.Running = append(busy.Running, what)
	}

	return nil, 0, busy
}

// tell writes a run's state to the ledger, which is how a page on another
// device hears of it. No question and no answer goes in.
func tell(ctx context.Context, main string, r Run) {
	e, err := ledger.NewEvent(ledger.ExplainChanged, &f10v1.ExplainChanged{
		Run: r.ID, State: r.State, Task: r.Task, Subject: r.Subject, Record: r.Record, Question: r.Question != "",
	})
	if err != nil {
		return
	}

	place := ledger.Where(ctx, main)
	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, main
	e.Task, e.Source = r.Task, ledger.Observed

	ledger.Record(ctx, e)
}
