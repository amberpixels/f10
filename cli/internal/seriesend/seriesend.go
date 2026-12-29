// Package seriesend reads and writes the end of an archived review series:
// the file that says which PR the series reviewed and how it closed. It
// sits below the board and the archive, which both read it.
package seriesend

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

// An End is what an archived series records in its closed file: the PR
// (#204, or none), the commit it ended at, and when. A restart is rounds
// ended by a rebase before any PR existed: still the same PR, so it counts
// for no lore change.
type End struct {
	PR      int // 0 for none
	Head    string
	At      time.Time
	Restart bool
	// Part is a PR declared to deliver part of its task, and Left its line
	// on what the task still owes: the board reads them here once the merged
	// PR has left its window
	Part bool
	Left string
}

func (e End) Write(dir string) error {
	at := e.At
	if at.IsZero() {
		at = time.Now()
	}

	pr := "none"
	if e.PR > 0 {
		pr = strconv.Itoa(e.PR)
	}

	body := fmt.Sprintf("pr: %s\nhead: %s\nclosed: %s\n", pr, e.Head, at.UTC().Format(time.RFC3339))
	if e.Restart {
		body += "restart: yes\n"
	}

	if e.Part {
		body += "part: yes\n"

		if left := strings.Join(strings.Fields(e.Left), " "); left != "" {
			body += "left: " + left + "\n"
		}
	}

	if err := os.WriteFile(filepath.Join(dir, ClosedFile), []byte(body), 0o600); err != nil {
		return fmt.Errorf("recording the end of the review series at %s: %w", dir, err)
	}

	return nil
}

// Same compares by PR number, else by head.
func (e End) Same(o End) bool {
	if e.PR > 0 && e.PR == o.PR {
		return true
	}

	return e.Head != "" && e.Head == o.Head
}

// ClosedFile is the name of the file inside an archived series.
const ClosedFile = "closed"

// Read is zero for a series archived before the file existed.
func Read(dir string) End {
	raw, err := os.ReadFile(filepath.Join(dir, ClosedFile))
	if err != nil {
		return End{}
	}

	var e End

	for line := range strings.SplitSeq(string(raw), "\n") {
		key, value, _ := strings.Cut(line, ":")

		switch value = strings.TrimSpace(value); key {
		case "pr":
			e.PR = taskid.RequestNumber(value) // #7 or !7 in a file older than the bare number
		case "head":
			e.Head = value
		case "closed":
			e.At, _ = time.Parse(time.RFC3339, value)
		case "restart":
			e.Restart = value == "yes"
		case "part":
			e.Part = value == "yes"
		case "left":
			e.Left = value
		}
	}

	return e
}

// Name is <id>.<n>, the name of an archived series and of a later
// PR's lore change alike.
func Name(id string, n int) string { return id + "." + strconv.Itoa(n) }

// Number is n from a name Name wrote for id.
func Number(name, id string) (int, bool) {
	rest, ok := strings.CutPrefix(name, id+".")
	n, err := strconv.Atoi(rest)

	return n, ok && err == nil && n > 0
}

// Numbers is the archived series of id, ascending.
func Numbers(archived, id string) []int {
	entries, _ := os.ReadDir(archived)

	var out []int

	for _, e := range entries {
		if n, ok := Number(e.Name(), id); ok && e.IsDir() {
			out = append(out, n)
		}
	}

	slices.Sort(out)

	return out
}

// ClosedPRs is the archived series that each ended a PR, oldest first: a
// restart is left out.
func ClosedPRs(dir string) []string {
	archived, id := storage.ArchiveOf(filepath.Dir(dir)), filepath.Base(dir)

	var out []string

	for _, n := range Numbers(archived, id) {
		path := filepath.Join(archived, Name(id, n))
		if !Read(path).Restart {
			out = append(out, path)
		}
	}

	return out
}
