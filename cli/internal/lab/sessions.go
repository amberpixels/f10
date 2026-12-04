package lab

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// SessionDir is the folder Claude Code writes cwd's session logs to under
// configDir: every character of the path but a letter or a digit turns
// into a hyphen. The encoding is Claude Code's, not a published contract.
func SessionDir(configDir, cwd string) string {
	name := []byte(cwd)
	for i, c := range name {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			name[i] = '-'
		}
	}

	return filepath.Join(configDir, "projects", string(name))
}

// Sessions is dir's session logs in the order they started. Subagent logs
// sit in folders below and stay out, because the timeline is the main
// agent's. A missing folder has none.
func Sessions(dir string) []string {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))

	starts := map[string]time.Time{}
	for _, p := range paths {
		starts[p] = firstTime(p)
	}

	slices.SortStableFunc(paths, func(a, b string) int {
		return cmpTime(starts[a], starts[b], a, b)
	})

	return paths
}

func cmpTime(x, y time.Time, a, b string) int {
	if c := x.Compare(y); c != 0 {
		return c
	}

	return strings.Compare(a, b)
}

// A sessionEntry is the part of a session log line lab reads.
type sessionEntry struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	GitBranch string    `json:"gitBranch"`
}

// firstTime is the first timestamp a session log holds, zero when none.
func firstTime(path string) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxSessionLine)

	for sc.Scan() {
		var e sessionEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && !e.Timestamp.IsZero() {
			return e.Timestamp
		}
	}

	// an unreadable log sorts first, as one with no timestamp does
	_ = sc.Err()

	return time.Time{}
}

// maxSessionLine caps one log line; a line carrying a large tool result
// can pass bufio's 64 KiB default.
const maxSessionLine = 64 << 20

// ReadSessions is the user and assistant entries of the logs, in order,
// each kept as Claude Code wrote it. Those carry the same type and message
// fields as an eval transcript's stream-json events, so one timeline reads
// both. A branch keeps only the entries made on it. AtMS counts from the
// first kept entry; a bad line is skipped. A log is streamed, because a
// checkout's folder can hold hundreds of MB of other work.
func ReadSessions(paths []string, branch string) ([]Event, error) {
	events := []Event{}

	var first time.Time

	for _, p := range paths {
		if err := readSession(p, branch, &first, &events); err != nil {
			return nil, err
		}
	}

	return events, nil
}

func readSession(path, branch string, first *time.Time, events *[]Event) error {
	f, err := os.Open(path) //nolint:gosec // a log Sessions listed under the folder the caller found
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxSessionLine)

	for sc.Scan() {
		line := sc.Bytes()

		var e sessionEntry
		if json.Unmarshal(line, &e) != nil || (e.Type != "user" && e.Type != "assistant") {
			continue
		}

		if branch != "" && e.GitBranch != branch {
			continue
		}

		if first.IsZero() {
			*first = e.Timestamp
		}

		var at int64
		if !e.Timestamp.IsZero() && !first.IsZero() {
			at = max(0, e.Timestamp.Sub(*first).Milliseconds())
		}

		*events = append(*events, Event{AtMS: at, Event: json.RawMessage(bytes.Clone(bytes.TrimSpace(line)))})
	}

	return sc.Err()
}
