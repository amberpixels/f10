package ready

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// NotABug is the reproduction word of a debug pass that found no bug.
const NotABug = "not a bug"

// A Brief is the header of a debug brief file: `key: value` lines up to the
// first `## ` heading, in the manner of a verdict file. The file's presence
// means a debug pass ran on the task, whatever it found.
type Brief struct {
	Key          string // the task id, or a raw report's slug
	Path         string
	Task         string
	Reproduction string // the outcome, or NotABug
	Cause        string // file:line
	Confidence   string
	Regression   string // the line `task regression` printed
}

// NotABug reports the pass answered the report and found nothing to fix.
func (b Brief) NotABug() bool { return strings.HasPrefix(b.Reproduction, NotABug) }

// ParseBrief reads a brief's header. A text with no reproduction line is
// not a brief, because that line is the pass's outcome.
func ParseBrief(text string) (Brief, bool) {
	var b Brief

	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}

		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}

		value = strings.TrimSpace(value)

		switch strings.ToLower(strings.TrimSpace(key)) {
		case "task":
			b.Task = value
		case "reproduction":
			b.Reproduction = value
		case "cause":
			b.Cause = value
		case "confidence":
			b.Confidence = value
		case "regression of":
			b.Regression = value
		}
	}

	return b, b.Reproduction != ""
}

// ReadBrief is the brief saved for key, false when none parses. A file that
// exists and does not parse is false with its Path set.
func ReadBrief(root storage.Root, key string) (Brief, bool) {
	if root == "" || key == "" {
		return Brief{}, false
	}

	return ReadBriefAt(root.DebugBrief(key), key)
}

// ReadBriefAt is the brief at path, for key. A file that exists and does
// not parse is false with its Path set, so a caller can tell it from a
// missing one.
func ReadBriefAt(path, key string) (Brief, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Brief{}, false
	}

	b, ok := ParseBrief(string(raw))
	b.Key, b.Path = key, path

	return b, ok
}

// SetHeader writes one `key: value` line into a brief's header, in place of
// a line of that key or after the header's last line.
func SetHeader(path, key, value string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	lines := strings.Split(string(raw), "\n")
	line, at, last := key+": "+value, -1, -1

	for i, l := range lines {
		if strings.HasPrefix(l, "## ") {
			break
		}

		k, _, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}

		last = i

		if strings.EqualFold(strings.TrimSpace(k), key) {
			at = i
		}
	}

	switch {
	case at >= 0:
		lines[at] = line
	default:
		lines = append(lines[:last+1], append([]string{line}, lines[last+1:]...)...)
	}

	// path is a brief under the storage root, which the callers resolve
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600) //nolint:gosec // see above
}

// Bind moves a raw report's brief to the task made from it, so the task
// reads as debugged, and names the task in its header.
func Bind(root storage.Root, from, id string) (string, error) {
	from, err := filepath.Abs(from)
	if err != nil {
		return "", err
	}

	// only a brief debug saved is moved: any other file with a reproduction
	// line, such as a captured task's own file, stays where it is
	if filepath.Dir(from) != filepath.Clean(root.Debug()) {
		return "", fmt.Errorf("%s is not under %s, where debug saves its briefs", from, root.Debug())
	}

	raw, err := os.ReadFile(from)
	if err != nil {
		return "", err
	}

	if _, ok := ParseBrief(string(raw)); !ok {
		return "", fmt.Errorf("%s is not a debug brief: it has no reproduction line", from)
	}

	to := root.DebugBrief(id)
	if to == from {
		return to, SetHeader(to, "task", id)
	}

	if _, err := os.Stat(to); err == nil {
		return "", fmt.Errorf("%s already has a debug brief at %s", id, to)
	}

	if err := os.MkdirAll(root.Debug(), 0o750); err != nil {
		return "", err
	}

	if err := os.Rename(from, to); err != nil {
		return "", err
	}

	return to, SetHeader(to, "task", id)
}
