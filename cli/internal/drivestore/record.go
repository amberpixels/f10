package drivestore

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Record is one drive, kept at <storage root>/state/batches/<n>.yaml: what it
// was started with, the answers given, and how each task ended.
type Record struct {
	Number  int       `yaml:"number"`
	Created time.Time `yaml:"created"`
	// Launched is when a person last typed this batch's start again, zero for
	// one typed once. A resume, a restart and a relayed answer leave it
	Launched time.Time `yaml:"launched,omitempty"`
	Args     []string  `yaml:"args"` // the command line, --answer, --every, --parallel and --foreground dropped
	Tasks    []Task    `yaml:"tasks"`
	Flow     string    `yaml:"flow,omitempty"`
	Agent    string    `yaml:"agent,omitempty"` // the run-wide --agent (or --model) as typed
	// Edition is the edition whose skill prefix the batch types into its
	// agents. A record written before editions has "", which is f10's
	Edition string `yaml:"edition,omitempty"`
	// CutSkills are the skills that edition's build left out, which the
	// batch never prompts
	CutSkills []string   `yaml:"cut_skills,omitempty"`
	Cancelled *time.Time `yaml:"cancelled,omitempty"`
	Session   string     `yaml:"session,omitempty"` // the session that created it, "" from a plain terminal
	// Pane is the agent host pane that last started the batch without
	// following it. Under reports: pane the daemon prompts it with the
	// batch's end, halts and asks. It is "" for a batch started elsewhere.
	Pane string `yaml:"pane,omitempty"`
	// Reports is the project's reports mode as the drive last read it, since
	// the daemon's router resolves no project settings. "" reads as status.
	Reports string `yaml:"reports,omitempty"`
	// Parallel is the cap on tasks running a skill at once, as the drive
	// took it; a rerun or a resume keeps it unless it passes --parallel
	Parallel int `yaml:"parallel,omitempty"`
	// PlanOnly is set for a batch started with --plan, whose dependents open
	// on saved plans. A record written before the field has it in Args only.
	PlanOnly bool `yaml:"plan_only,omitempty"`
	// Answers are given and not yet taken, by task id, "" for the bare one
	Answers map[string]string `yaml:"answers,omitempty"`
	// AnswerAsks names the ask each kept inbox answer answered, by task id.
	// A kept answer with no entry here was an --answer.
	AnswerAsks map[string]AnswerAsk `yaml:"answer_asks,omitempty"`
	Answered   []Answer             `yaml:"answered,omitempty"`
	// Restarts counts the daemon deaths in a row a new daemon resumed it
	// after, so a batch that takes the daemon down cannot loop
	Restarts    int        `yaml:"restarts,omitempty"`
	RestartedAt *time.Time `yaml:"restarted_at,omitempty"`
}

// A Task is one task of a drive, as typed, and where it stands.
type Task struct {
	ID    string `yaml:"id"`              // as typed, a suffix included
	Agent string `yaml:"agent,omitempty"` // its own :profile as typed
	After string `yaml:"after,omitempty"` // its one base as an id, typed or from its body
	// Join is a join's bases, as ids: it waits for each to merge
	Join   []string `yaml:"join,omitempty"`
	Skill  string   `yaml:"skill,omitempty"`  // in flight, "" for none
	Queued bool     `yaml:"queued,omitempty"` // held back by the drive's cap; Phase says it too, for older readers
	// Phase is where the task stands: one of the Phase names, "" in a record
	// written before it was kept
	Phase string `yaml:"phase,omitempty"`
	// Opened is set once the task has a worktree and an agent. Phase cannot
	// say it, because queued covers a task the cap holds before it opens.
	Opened  bool     `yaml:"opened,omitempty"`
	Outcome *Outcome `yaml:"outcome,omitempty"`
	// Catchup is the catchup the drive last sent for the task, so a resumed
	// drive still leases its push; the repeat count stays in the drive's memory
	Catchup *Catchup `yaml:"catchup,omitempty"`
	// Checks is the head sha a waiting finish holds for, its checks still
	// running; "" while the phase waits on a base
	Checks string `yaml:"checks,omitempty"`
	// Guard is the stop ship's catchup guard left, as the drive read it, so
	// a catchup's turn that rewrites the run still resumes ship there
	Guard *Guard `yaml:"guard,omitempty"`
	// Held is why the skill in flight is not sent yet, such as a draft in
	// the agent's input box. It is "" once the prompt goes out
	Held string `yaml:"held,omitempty"`
	// Resent says the skill in flight went again after a turn that ended
	// without its report, and how many such attempts the task has made
	Resent string `yaml:"resent,omitempty"`
	// Stuck says that the agent still shows as working long after its run
	// reported, and what it left running. The next send clears it
	Stuck string `yaml:"stuck,omitempty"`
	// Work is the step under way, nil when Skill says all there is
	Work *Work `yaml:"work,omitempty"`
	// Resume asks the running batch to take this halted task back. A resume
	// writes it and the batch clears it as it takes it
	Resume bool `yaml:"resume,omitempty"`
	// InNow is the start, as StartedAt gives it, that the ledger already says
	// put the task in Now, so a batch taken up again does not say it twice
	InNow time.Time `yaml:"in_now,omitempty"`
}

// A Guard is where ship's catchup guard stopped: the pipeline entry and its
// place from 1.
type Guard struct {
	Entry string `yaml:"entry"`
	At    int    `yaml:"at,omitempty"`
}

// The phases a drive record names a task's standing by.
const (
	PhasePending   = "pending"   // not opened yet
	PhaseQueued    = "queued"    // held back by the drive's cap
	PhaseRunning   = "running"   // a skill in flight
	PhaseVerifying = "verifying" // the drive's own verify after a catchup
	PhaseRetrying  = "retrying"  // sending its action again after a failed attempt
	PhaseParked    = "parked"    // a skill waits for its base's code, or its branch on origin
	PhaseWaiting   = "waiting"   // finish waits for its base to be through, or the head's checks
	PhaseEnded     = "ended"     // its outcome is in
)

// An Outcome is a task's row in the drive's report and its exit code.
type Outcome struct {
	Row  string `yaml:"row"`
	Code int    `yaml:"code"`
	// Base is the base whose halt ended the task, "" for a halt of its own:
	// both carry the halted code, and only the base's halt can be resumed
	Base string `yaml:"base,omitempty"`
	// At is when the task ended, zero in a record written before it was
	// kept, so a reader can tell a halt from a run that started after it
	At time.Time `yaml:"at,omitempty"`
}

// An AnswerAsk is the ask a kept inbox answer answered: the step that asked,
// "" for a turn that owns no phase, when it asked and the question.
type AnswerAsk struct {
	Skill   string    `yaml:"skill,omitempty"`
	AskedAt time.Time `yaml:"asked_at,omitempty"`
	Text    string    `yaml:"text,omitempty"`
}

// An Answer is one taken: by which task, at which skill, when.
type Answer struct {
	Task  string    `yaml:"task"`
	Skill string    `yaml:"skill,omitempty"`
	Text  string    `yaml:"text"`
	At    time.Time `yaml:"at"`
}

// HaltedAt is when t halted, the zero time for a task that did not or whose
// record keeps no time.
func (t *Task) HaltedAt() time.Time {
	if t == nil || t.Outcome == nil || t.Outcome.Code != ui.ExitHalted {
		return time.Time{}
	}

	return t.Outcome.At
}

// NewestOn is the newest record with a row for task's work on branch, and that
// row. A record that does not name the task is passed over unparsed, because
// every status and board read asks this.
func NewestOn(root, task, branch string) (*Record, *Task) {
	ns, _ := numbers(root) // an unread dir lists nothing
	for _, n := range slices.Backward(ns) {
		raw, err := os.ReadFile(recordPath(root, n))
		if err != nil || !bytes.Contains(bytes.ToUpper(raw), []byte(strings.ToUpper(task))) {
			continue
		}

		if rec, err := Read(root, n); err == nil {
			if t := rec.On(task, branch); t != nil {
				return rec, t
			}
		}
	}

	return nil, nil
}

// StartedAt is when a person last typed the start of this batch.
func (r *Record) StartedAt() time.Time {
	if r.Launched.After(r.Created) {
		return r.Launched
	}

	return r.Created
}

// On is the record's row for task's work on branch, nil for none: the row of
// that very attempt before one typed with no suffix.
func (r *Record) On(task, branch string) *Task {
	var plain *Task

	for i := range r.Tasks {
		t := &r.Tasks[i]
		if !ref.TypedOn(t.ID, task, branch) {
			continue
		}

		if _, suffix := ref.SplitSuffix(t.ID); suffix != "" {
			return t
		}

		plain = cmp.Or(plain, t)
	}

	return plain
}

// Done reports every task through with code 0: a drive with nothing left.
func (r *Record) Done() bool {
	return len(r.Tasks) > 0 && !slices.ContainsFunc(r.Tasks, func(t Task) bool {
		return t.Outcome == nil || t.Outcome.Code != 0
	})
}

// Task is the record's task with id, nil for none.
func (r *Record) Task(id string) *Task {
	for i := range r.Tasks {
		if strings.EqualFold(r.Tasks[i].ID, id) {
			return &r.Tasks[i]
		}
	}

	return nil
}

// Key is the drive a command line names: its args as the record keeps them,
// joined and lowercased, so the same tasks and flags in the same order match
// whatever their case. A client sends it to the daemon, so its form stays.
func Key(args []string) string { return strings.ToLower(strings.Join(args, " ")) }

// Key is the drive this record is.
func (r *Record) Key() string { return Key(r.Args) }

// Path is record n's file under the storage root.
func Path(root string, n int) string { return recordPath(root, n) }

func recordPath(root string, n int) string {
	return filepath.Join(batchesDir(root), strconv.Itoa(n)+".yaml")
}

// Create writes rec as the next numbered record, setting its number. The
// file is created exclusively, so two drives started at once get two.
func Create(root string, rec *Record) error {
	dir := batchesDir(root)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("batch record: %w", err)
	}

	for range 100 {
		ns, err := numbers(root)
		if err != nil {
			return err
		}

		rec.Number = 1
		if len(ns) > 0 {
			rec.Number = ns[len(ns)-1] + 1
		}

		b, err := yaml.Marshal(rec)
		if err != nil {
			return fmt.Errorf("batch record: %w", err)
		}

		f, err := os.OpenFile(recordPath(root, rec.Number), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}

		if err != nil {
			return fmt.Errorf("batch record: %w", err)
		}

		_, err = f.Write(b)
		if cerr := f.Close(); err == nil {
			err = cerr
		}

		if err != nil {
			return fmt.Errorf("batch record %d: %w", rec.Number, err)
		}

		return nil
	}

	return errors.New("batch record: no free number after 100 tries")
}

// Read reads record n.
func Read(root string, n int) (*Record, error) {
	b, err := os.ReadFile(recordPath(root, n))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no batch %d: "+edition.CLI()+" status --batches shows them", n)
	}

	if err != nil {
		return nil, fmt.Errorf("batch %d: %w", n, err)
	}

	var rec Record
	if err := yaml.Unmarshal(b, &rec); err != nil {
		return nil, fmt.Errorf("batch %d: %w", n, err)
	}

	rec.Number = n

	return &rec, nil
}

// Update applies change to record n under its own lock and writes it back
// through a rename, so a cancel and the drive's own writes never lose one
// another. It returns the record as written.
func Update(root string, n int, change func(*Record)) (*Record, error) {
	release, err := lockRecord(root, n)
	if err != nil {
		return nil, err
	}
	defer release()

	rec, err := Read(root, n)
	if err != nil {
		return nil, err
	}

	change(rec)

	b, err := yaml.Marshal(rec)
	if err != nil {
		return nil, fmt.Errorf("batch %d: %w", n, err)
	}

	if err := fsx.WriteFile(recordPath(root, n), b, 0o600); err != nil {
		return nil, fmt.Errorf("batch %d: %w", n, err)
	}

	return rec, nil
}

// recordLockWait is how long Update waits out another writer of a record.
const recordLockWait = 2 * time.Second

// lockRecord holds record n's write lock, waiting out a writer for a while.
func lockRecord(root string, n int) (func(), error) {
	release, err := flock.Wait(lockPath(root, "record-"+strconv.Itoa(n)), recordLockWait)
	if errors.Is(err, flock.ErrHeld) {
		return nil, fmt.Errorf("batch %d: its record stayed locked", n)
	}

	if err != nil {
		return nil, fmt.Errorf("batch %d: %w", n, err)
	}

	return release, nil
}

// Find is the newest record started with args that is neither cancelled
// nor done, nil for none.
func Find(root string, args []string) (*Record, error) {
	recs, err := List(root)
	if err != nil {
		return nil, err
	}

	key := Key(args)

	for _, r := range recs {
		if r.Cancelled == nil && !r.Done() && r.Key() == key {
			return r, nil
		}
	}

	return nil, nil //nolint:nilnil // none is not an error
}

// List is every record, newest first. One that will not parse is skipped.
func List(root string) ([]*Record, error) {
	ns, err := numbers(root)
	if err != nil {
		return nil, err
	}

	recs := make([]*Record, 0, len(ns))

	for _, n := range slices.Backward(ns) {
		if r, err := Read(root, n); err == nil {
			recs = append(recs, r)
		}
	}

	return recs, nil
}

// numbers are the records' numbers, ascending.
func numbers(root string) ([]int, error) {
	entries, err := os.ReadDir(batchesDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("batch records: %w", err)
	}

	var ns []int

	for _, e := range entries {
		if s, ok := strings.CutSuffix(e.Name(), ".yaml"); ok && !e.IsDir() {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				ns = append(ns, n)
			}
		}
	}

	sort.Ints(ns)

	return ns, nil
}
