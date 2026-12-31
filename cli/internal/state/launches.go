package state

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

const (
	launchesExt = ".launches"
	projectExt  = ".project"
)

// Launch kinds: a task `f10 start` opened, or a drive by its number.
const (
	LaunchStart = "start"
	LaunchDrive = "drive"
)

// A Launch is one thing a session set going: a start's task, or a drive.
type Launch struct {
	Kind  string
	Value string // the task as typed for start, the drive's number for drive
}

// ProjectPath holds the hash of the session's project, written at session
// start, so the status line counts that project's asks without running git.
func ProjectPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+projectExt)
}

// LaunchesPath lists what a session launched, so a bare status in the main
// checkout can show it.
func LaunchesPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+launchesExt)
}

// AppendLaunch adds one launch to session's list. One short line in one
// append write, so two parallel starts in a session never tear a line.
func AppendLaunch(dir, session string, l Launch) error {
	if dir == "" || session == "" {
		return nil
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("state: %w", err)
	}

	f, err := os.OpenFile(LaunchesPath(dir, session), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}

	_, err = f.WriteString(l.Kind + " " + oneLine(l.Value) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		return fmt.Errorf("state: %w", err)
	}

	return nil
}

// Launches reads session's list in launch order, a malformed line or a
// repeat (a rerun start, a resumed drive) skipped. A missing file is none.
func Launches(dir, session string) ([]Launch, error) {
	if dir == "" || session == "" {
		return nil, nil
	}

	f, err := os.Open(LaunchesPath(dir, session))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	defer f.Close()

	var out []Launch

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		kind, value, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		l := Launch{Kind: kind, Value: strings.TrimSpace(value)}

		if (kind != LaunchStart && kind != LaunchDrive) || l.Value == "" ||
			slices.ContainsFunc(
				out,
				func(o Launch) bool { return o.Kind == l.Kind && strings.EqualFold(o.Value, l.Value) },
			) {
			continue
		}

		out = append(out, l)
	}

	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("state: reading launches: %w", err)
	}

	return out, nil
}

// behindExt is a project's tasks whose PR text the head moved past, one id a
// line, in a file named by the project's hash. The watcher writes it each
// pass, so the status line needs neither git nor the host.
const behindExt = ".behind"

// behindAge is a few watcher passes: a list older than that was left by a
// watcher that stopped, so Prune drops it and the status line goes quiet.
const behindAge = 15 * time.Minute

// BehindPath is the list for the project whose hash is given.
func BehindPath(dir, projectHash string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(projectHash, "_")+behindExt)
}

// WriteBehind rewrites the project's list, so its age is the last pass's.
// No ids removes it.
func WriteBehind(dir, projectHash string, ids []string) error {
	path := BehindPath(dir, projectHash)

	if len(ids) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}

		return nil
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(ids, "\n")+"\n"), 0o600); err != nil {
		return err
	}

	return os.Rename(tmp, path)
}

// workExt is what the daemon does with the task of one checkout, in a file
// named by the checkout's hash, for the status line of the sessions in it.
const workExt = ".work"

// A WorkLine is what a checkout's status line shows of the daemon's work.
type WorkLine struct {
	PID    int       // the process at work: one gone leaves a line that shows nothing
	Since  time.Time // zero for a wait nobody timed
	SlowAt time.Time // zero for never
	Text   string    // "" for nothing under way
}

// CheckoutHash names a checkout, by its physical path.
func CheckoutHash(root string) string {
	sum := sha256.Sum256([]byte(root))

	return hex.EncodeToString(sum[:4])
}

// WorkPath is the file for the checkout at root, a physical path.
func WorkPath(dir, root string) string { return filepath.Join(dir, CheckoutHash(root)+workExt) }

// WriteWork writes the line as `<pid> <since> <slow at> <text>`, both times in
// Unix seconds and 0 for none. A line with no text removes the file.
func WriteWork(path string, l WorkLine) error {
	if l.Text == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}

		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	unix := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}

		return t.Unix()
	}

	return fsx.WriteFile(path, fmt.Appendf(nil, "%d %d %d %s\n", l.PID, unix(l.Since), unix(l.SlowAt), oneLine(l.Text)),
		0o600)
}
