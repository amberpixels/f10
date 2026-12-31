package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/amberpixels/f10/cli/internal/flock"
)

// stateDir holds the files f10 writes only for itself, so the root's top
// level keeps only what the user writes or reads.
const stateDir = "state"

// The state entries, each with the name it had at the root before state/.
// batches was drives at the root.
var stateEntries = []struct{ name, legacy string }{
	{"janitor.stamp", "janitor.stamp"},
	{"pending-pull", "pending-pull"},
	{"watch.yaml", "watch.yaml"},
	{"tasks.lock", "tasks.lock"},
	{"batches", "drives"},
}

// State is the dir of f10's own bookkeeping.
func (r Root) State() string { return r.join(stateDir) }

// JanitorStamp's mtime is the janitor's last run.
func (r Root) JanitorStamp() string { return r.statePath("janitor.stamp") }

// PendingPull records a pull of the default branch a finish could not make.
func (r Root) PendingPull() string { return r.statePath("pending-pull") }

// WatchFile records what each watcher pass last reported.
func (r Root) WatchFile() string { return r.statePath("watch.yaml") }

// TasksLock serialises a files tracker's writes, outside the task directory
// so a committed one never collects it.
func (r Root) TasksLock() string { return r.statePath("tasks.lock") }

// SettingsLock serialises f10's own changes of project.md.
func (r Root) SettingsLock() string { return r.statePath("settings.lock") }

// TransientLock serialises the transient tasks' writes, a promotion included.
func (r Root) TransientLock() string { return r.statePath("transient.lock") }

// Batches holds the batch records and the task leases.
func (r Root) Batches() string { return r.statePath("batches") }

// Panes holds the commands f10 runs in panes beside an agent: their
// labels, specs and exit codes.
func (r Root) Panes() string { return r.statePath("panes") }

// statePath is name's path under state/, or its legacy path while that
// exists: an older binary still running keeps using it, and its leases are
// exclusive only if both binaries lock the same file.
func (r Root) statePath(name string) string {
	for _, e := range stateEntries {
		if e.name != name {
			continue
		}

		if legacy := r.join(e.legacy); exists(legacy) {
			return legacy
		}
	}

	return r.join(stateDir, name)
}

// MigrateState moves the legacy state entries into state/, warning on each
// it leaves. An entry under a held lock stays, or its older holder would
// recreate the old path and the two binaries would stop excluding each other.
func (r Root) MigrateState() []string {
	if r == "" {
		return nil
	}

	var warns []string

	for _, e := range stateEntries {
		old, dst := r.join(e.legacy), r.join(stateDir, e.name)

		fi, err := os.Lstat(old)
		if err != nil || held(old) {
			continue
		}

		if err := os.MkdirAll(r.State(), 0o750); err != nil {
			return append(warns, fmt.Sprintf("moving f10's state into %s: %v", r.State(), err))
		}

		if fi.IsDir() {
			warns = append(warns, mergeDir(old, dst)...)

			continue
		}

		// a pending pull at both paths is two pulls owed: the legacy one is
		// read first while it exists, then removed, then this one is read
		if e.name == "pending-pull" && exists(dst) {
			continue
		}

		// the legacy file is the newer: a binary writes it only while it exists
		if err := os.Rename(old, dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
			warns = append(warns, fmt.Sprintf("moving %s into %s: %v", old, dst, err))
		}
	}

	return warns
}

// mergeDir always ends with old removed, or statePath would keep resolving
// to it and hide state/. No lock under old is held here, so a clashing lock
// is dropped; a clashing record is kept as <name>.legacy, which no reader parses.
func mergeDir(old, dst string) []string {
	if err := os.Rename(old, dst); err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	entries, err := os.ReadDir(old)
	if err != nil {
		return []string{fmt.Sprintf("moving %s: %v", old, err)}
	}

	var warns []string

	for _, ent := range entries {
		from, to := filepath.Join(old, ent.Name()), filepath.Join(dst, ent.Name())

		switch {
		case ent.IsDir() && exists(to):
			warns = append(warns, mergeDir(from, to)...)
		case exists(to) && filepath.Ext(ent.Name()) == ".lock":
			_ = os.Remove(from)
		case exists(to):
			aside := to + ".legacy"
			if err := os.Rename(from, aside); err != nil {
				warns = append(warns, fmt.Sprintf("moving %s: %v", from, err))
			} else {
				warns = append(warns, fmt.Sprintf("%s clashed with %s and was kept as %s", from, to, aside))
			}
		default:
			if err := os.Rename(from, to); err != nil && !errors.Is(err, fs.ErrNotExist) {
				warns = append(warns, fmt.Sprintf("moving %s: %v", from, err))
			}
		}
	}

	_ = os.Remove(old) // fails only when a move above failed, which warned

	return warns
}

// held says a lock file at or under path is held by some process.
func held(path string) bool {
	errHeld := errors.New("held")

	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil //nolint:nilerr // an entry gone mid-walk holds no lock
		case d.IsDir():
			return nil
		}

		if _, ok := flock.Probe(p); ok {
			return errHeld
		}

		return nil
	})

	return errors.Is(err, errHeld)
}

func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

// SkillRuns holds a record per skill started on the project with no task.
func (r Root) SkillRuns() string { return r.statePath("runs") }

// Services holds the runs of the project's declared services: their specs,
// states, locks and logs.
func (r Root) Services() string { return r.statePath("services") }
