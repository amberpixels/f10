package asks

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// historyDir holds every answered ask, one file each. It stays beside the
// inbox and out of the project's storage, which can be committed and
// published while answers are written casually.
const historyDir = "history"

// historyPath is a's own file, named by when it was answered. That time never
// changes once set, so a later mark on the answer rewrites the same file.
func historyPath(dir string, a *Ask) string {
	return filepath.Join(dir, historyDir, a.Key(), strconv.FormatInt(a.AnsweredAt.UnixNano(), 10)+ext)
}

// writeAnswered writes a as its key's newest answer and into the history. A
// history that cannot be written never fails the answer.
func writeAnswered(dir, key string, a *Ask) error {
	if err := write(answeredPath(dir, key), a); err != nil {
		return err
	}

	_ = write(historyPath(dir, a), a)

	return nil
}

// History lists every ask answered since for the project at root, every
// project when empty, oldest answer first.
func History(dir, root string, since time.Time) ([]Ask, error) {
	pattern := "*"
	if root != "" {
		pattern = ProjectHash(root) + "-*"
	}

	newest, err := AnsweredIn(dir, root, since)

	return withHistory(dir, pattern, since, newest), err
}

// TaskHistory lists every answered ask of one task of the project at root,
// newest answer first.
func TaskHistory(dir, root, task string) []Ask {
	key := Key(root, task)

	var newest []Ask
	if a, err := read(answeredPath(dir, key)); err == nil {
		newest = append(newest, *a)
	}

	out := withHistory(dir, key, time.Time{}, newest)
	slices.Reverse(out)

	return out
}

// withHistory is newest with the history's asks of the keys pattern names,
// each once, oldest answer first. An answer from before the history was kept
// is in newest alone.
func withHistory(dir, pattern string, since time.Time, newest []Ask) []Ask {
	// a key holds characters a glob reads, so only the project's pattern is one
	dirs := []string{filepath.Join(dir, historyDir, pattern)}
	if strings.HasSuffix(pattern, "*") {
		dirs, _ = filepath.Glob(dirs[0])
	}

	out := newest
	seen := map[string]bool{}

	for i := range newest {
		seen[historyPath(dir, &newest[i])] = true
	}

	for _, d := range dirs {
		entries, _ := os.ReadDir(d)

		for _, e := range entries {
			path := filepath.Join(d, e.Name())

			// the name gives the time, so an old answer is not even opened
			at, err := strconv.ParseInt(strings.TrimSuffix(e.Name(), ext), 10, 64)
			if err != nil || seen[path] || time.Unix(0, at).Before(since) {
				continue
			}

			if a, err := read(path); err == nil {
				out = append(out, *a)
			}
		}
	}

	slices.SortStableFunc(out, func(a, b Ask) int { return a.AnsweredAt.Compare(b.AnsweredAt) })

	return out
}

// MarkDelivered records that the answer to the ask made at askedAt reached
// its agent, in the history and on the newest answer when it is that one. An
// answer already marked keeps its time.
func MarkDelivered(dir, key string, askedAt, now time.Time) error {
	mark := func(path string) (bool, error) {
		a, err := read(path)
		if err != nil || !a.AskedAt.Equal(askedAt) || !a.DeliveredAt.IsZero() || a.By == ByCancelled {
			return false, err
		}

		a.DeliveredAt = now

		return true, write(path, a)
	}

	_, err := mark(answeredPath(dir, key))

	past := filepath.Join(dir, historyDir, key)
	entries, _ := os.ReadDir(past)

	for _, e := range slices.Backward(entries) {
		if done, _ := mark(filepath.Join(past, e.Name())); done {
			break
		}
	}

	return err
}
