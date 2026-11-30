package lab

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The run folder's layout. f10eval writes it, and lab and the report page
// read it.
const (
	TranscriptFile = "transcript.jsonl"
	TimesFile      = "transcript.times"
	DiffFile       = "diff.patch"
	BeforeDir      = "before"
	AfterDir       = "after"
	InputsDir      = "inputs"
)

// A Line is one transcript line as claude printed it, with its arrival in
// milliseconds since the run's first turn.
type Line struct {
	AtMS int64
	Text string
}

// ReadTranscript is every line of dir's transcript, a bad one included, so a
// caller's index still matches the times file. A missing or short times file
// leaves the times at 0. A missing transcript is fs.ErrNotExist, because a
// run that failed before its first turn has none and each caller decides
// what that means.
func ReadTranscript(dir string) ([]Line, error) {
	body, err := os.ReadFile(filepath.Join(dir, TranscriptFile)) //nolint:gosec // the folder the caller opened
	if err != nil {
		return nil, err
	}

	if len(body) == 0 {
		return []Line{}, nil
	}

	times, _ := os.ReadFile(filepath.Join(dir, TimesFile)) //nolint:gosec // the folder the caller opened
	ms := strings.Fields(string(times))

	texts := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	lines := make([]Line, len(texts))

	for i, text := range texts {
		lines[i].Text = text

		if i < len(ms) {
			lines[i].AtMS, _ = strconv.ParseInt(ms[i], 10, 64)
		}
	}

	return lines, nil
}

// A SetEntry is one report in a set folder. Summary is the report as
// written, because lab reads nothing in it but run_dir. RunDir is empty for
// a report from before run folders.
type SetEntry struct {
	File    string
	RunDir  string
	Summary json.RawMessage
}

// ReadSet is dir's reports in name order. A .json file that is not an
// object is not a report and is skipped.
func ReadSet(dir string) ([]SetEntry, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}

	entries := []SetEntry{}

	for _, name := range names {
		body, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}

		var head struct {
			RunDir string `json:"run_dir"`
		}

		body = bytes.TrimSpace(body)
		if !bytes.HasPrefix(body, []byte("{")) || json.Unmarshal(body, &head) != nil {
			continue
		}

		entries = append(entries, SetEntry{File: filepath.Base(name), RunDir: head.RunDir, Summary: body})
	}

	return entries, nil
}
