// Package trackerdriver runs the executable at .f10/driver, a project's tracker
// driver per docs/driver-contract.md. It touches only its tracker: f10 opens
// urls and creates branches, so `open` means the same with or without one.
package trackerdriver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// Verbs a driver may implement. All but create, comment and update are
// read verbs.
const (
	VerbRead     = "read"     // stdout: the task as markdown
	VerbURL      = "url"      // stdout: one url
	VerbAPIURL   = "api-url"  // stdout: the address the tracker's API takes; optional
	VerbSearch   = "search"   // stdout: JSON rows, one task each
	VerbBranch   = "branch"   // stdout: one branch name, never created
	VerbChildren = "children" // stdout: JSON rows, one subtask each
	VerbParent   = "parent"   // stdout: the parent's id, or nothing for a task with none
	VerbIndex    = "index"    // stdout: one url, the task list; no argument
	VerbList     = "list"     // stdout: JSON rows, the first page of open tasks; no argument
	VerbChanges  = "changes"  // stdout: JSON rows, the tasks changed since the RFC 3339 time given; optional
	// VerbInStatus lists every open task in one of the statuses given as
	// arguments, as JSON rows; optional
	VerbInStatus = "in-status"
	// VerbMe names the person behind the driver's own token, as its rows'
	// assignee does; no argument, optional
	VerbMe = "me"

	// VerbCreate makes a task: stdin is the task as markdown, `# <title>`
	// first; stdout is the new task's id.
	VerbCreate = "create"

	// VerbComment adds a comment to a task: stdin is the comment as
	// markdown; stdout is the comment's url, or nothing.
	VerbComment = "comment"

	// VerbUpdate sets a task's properties from flags, each an absolute
	// value; stdin is empty and stdout ignored.
	VerbUpdate = "update"
)

// Priorities is the contract's priority vocabulary, most urgent first; a
// driver maps its tracker's values onto it, and a row without one has none.
var Priorities = []string{"urgent", "high", "medium", "low"}

// PriorityRank is value's index in Priorities, case and surrounding space
// ignored; -1 and false outside the vocabulary.
func PriorityRank(value string) (int, bool) {
	i := slices.Index(Priorities, strings.ToLower(strings.TrimSpace(value)))

	return i, i >= 0
}

// SizeVeryLarge is the size a bundle counts as.
const SizeVeryLarge = "very large"

// Sizes is the contract's words for how big a task is, smallest first. They
// say nothing of how long it takes.
var Sizes = []string{"small", "medium", "large", SizeVeryLarge}

// SizeRank is value's index in Sizes, or -1 and false outside the vocabulary.
// Case and surrounding space are ignored, and a hyphen reads as a space.
func SizeRank(value string) (int, bool) {
	i := slices.Index(Sizes, strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "-", " "))

	return i, i >= 0
}

// SizeWord is value in the vocabulary's spelling, "" for one outside it.
func SizeWord(value string) string {
	if i, ok := SizeRank(value); ok {
		return Sizes[i]
	}

	return ""
}

// ExitUnsupported is the contract's reserved exit code: the driver ran and
// understood the call, but does not implement that verb. It is a normal
// answer, not a failure, so a driver can offer `read` without `search`.
const ExitUnsupported = 3

// ErrUnsupported is ExitUnsupported as an error; callers fall back, never fail.
var ErrUnsupported = errors.New("driver does not implement this verb")

// ExitNotWritten is `create` failing before any write, so running it again
// cannot make the task twice. On any other verb it is an ordinary failure.
const ExitNotWritten = 4

// ErrNotWritten is ExitNotWritten as an error: callers drop the may-exist warning.
var ErrNotWritten = errors.New("create failed before writing")

// notWrittenError matches ErrNotWritten and reads as the driver's own error, so
// the user sees its stderr, not the sentinel's text.
type notWrittenError struct{ error }

func (e notWrittenError) Is(target error) bool { return target == ErrNotWritten }

func (e notWrittenError) Unwrap() error { return e.error }

// MinF10Drivers is the oldest f10-drivers this binary works with: v0.4.0
// first takes --set on create, and an older one drops it with only a warning.
// Raise it whenever the binary starts passing a driver a new flag.
const MinF10Drivers = "v0.4.0"

// F10DriversInstall installs the latest f10-drivers.
const F10DriversInstall = "go install github.com/amberpixels/f10-drivers/cmd/f10-drivers@latest"

// DefaultTimeout bounds one verb when a Driver sets no Timeout.
const DefaultTimeout = 30 * time.Second

// ErrTimeout is a verb that gave no answer within its limit: the driver
// hung on its tracker, and f10 stops waiting rather than hang with it.
var ErrTimeout = errors.New("no answer")

// A Driver is one project's executable.
type Driver struct {
	Path    string        // the executable
	Dir     string        // the checkout it runs in
	Timeout time.Duration // one verb's limit; zero is DefaultTimeout
}

// Find is the storage root's driver, nil when the project has none.
func Find(storageRoot, dir string) *Driver {
	path := filepath.Join(storageRoot, "driver")

	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Mode().Perm()&0o111 == 0 {
		return nil
	}

	return &Driver{Path: path, Dir: dir}
}

// Run invokes one verb and returns its stdout. The reserved code is
// ErrUnsupported; any other non-zero exit carries the driver's stderr
// verbatim, since only the driver knows why it failed.
func (d *Driver) Run(ctx context.Context, verb string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, d.limit())
	defer cancel()

	res, err := shell.Capture(ctx, d.Dir, d.Path, append([]string{verb}, args...)...)
	if terr := d.timedOut(ctx, verb, res, err); terr != nil {
		return "", terr
	}

	if err != nil {
		return "", fmt.Errorf("running %s %s: %w", d.Path, verb, err)
	}

	if err := d.classify(verb, res); err != nil {
		return "", err
	}

	return res.Stdout, nil
}

// RunInput invokes a write verb with input on stdin and returns its stdout
// and stderr, a warning about a property the tracker lacks. Never retried:
// a failed or timed-out write may still have changed the tracker.
func (d *Driver) RunInput(ctx context.Context, input, verb string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, d.limit())
	defer cancel()

	res, err := shell.CaptureInput(ctx, d.Dir, input, d.Path, append([]string{verb}, args...)...)
	if terr := d.timedOut(ctx, verb, res, err); terr != nil {
		return "", "", fmt.Errorf("%w; the write may still have reached the tracker", terr)
	}

	if err != nil {
		return "", "", fmt.Errorf("running %s %s: %w", d.Path, verb, err)
	}

	if err := d.classify(verb, res); err != nil {
		return "", "", err
	}

	return res.Stdout, res.Stderr, nil
}

func (d *Driver) limit() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}

	return DefaultTimeout
}

// timedOut names a verb the deadline killed. A verb that exited 0 answered,
// even when the deadline passed while a child it left held stdout; a
// cancelled parent is the caller's doing, not the driver's.
func (d *Driver) timedOut(ctx context.Context, verb string, res shell.Result, err error) error {
	if err == nil && res.Code == 0 || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil
	}

	return fmt.Errorf("%s %s: %w within %s", filepath.Base(d.Path), verb, ErrTimeout, d.limit())
}

func (d *Driver) classify(verb string, res shell.Result) error {
	switch res.Code {
	case 0:
		return nil
	case ExitUnsupported:
		return fmt.Errorf("%s: %w", verb, ErrUnsupported)
	default:
		detail := res.Stderr
		if detail == "" {
			detail = fmt.Sprintf("exit %d, no stderr", res.Code)
		}

		err := fmt.Errorf("%s %s: %s", filepath.Base(d.Path), verb, detail)
		if res.Code == ExitNotWritten && verb == VerbCreate {
			return notWrittenError{err}
		}

		return err
	}
}
