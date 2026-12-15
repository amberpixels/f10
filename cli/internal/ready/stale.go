package ready

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/verdict"
)

// The words Staleness answers with, which `task stale` prints.
const (
	StaleFresh   = "fresh"
	StaleJudged  = "judged"
	StaleNeeds   = "needs judge"
	StaleUndated = "undated"
)

// Staleness says whether a task older than stale_after still needs a judge.
// A proceed on the task within stale_after clears it, searched in every root
// a worktree's verdicts may sit in.
func Staleness(created time.Time, staleAfter facts.StaleAfter, now time.Time, roots []string, id string) string {
	d := staleAfter.Duration

	switch {
	case !staleAfter.On():
		return StaleFresh
	case created.IsZero():
		return StaleUndated
	case !staleAfter.Stale(created, now):
		return StaleFresh
	}

	var (
		newest   string
		newestAt time.Time
	)

	for _, root := range roots {
		for _, path := range verdict.Series(storage.Root(root).Verdicts(id)) {
			if at := proceedAt(path); !at.IsZero() && now.Sub(at) <= d && at.After(newestAt) {
				newest, newestAt = path, at
			}
		}
	}

	if newest == "" {
		return StaleNeeds
	}

	return StaleJudged + " " + newest
}

// proceedAt is when a verdict file said proceed on the task itself, zero
// for any other file. A proceed on its plan or its change says nothing
// about whether the task is still worth doing.
func proceedAt(path string) time.Time {
	raw, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}

	v, err := verdict.Parse(string(raw))
	if err != nil || v.Verdict != "proceed" || !strings.HasPrefix(v.Subject, "task ") {
		return time.Time{}
	}

	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}

	return fi.ModTime()
}

// WriteOverride records the user's `anyway` on a stale task as a verdict
// file, so every later run reads the task as judged.
func WriteOverride(root storage.Root, id string) (string, error) {
	dir := root.Verdicts(id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("recording the override: %w", err)
	}

	next := 1
	if files := storage.Numbered(dir); len(files) > 0 {
		next = storage.NumberOf(files[len(files)-1]) + 1
	}

	path := filepath.Join(dir, strconv.Itoa(next)+".md")
	text := "task: " + id + "\nsubject: task " + id + "\nverdict: proceed\n" +
		"reason: planned anyway by the user\nrun: before plan\ndecision: overridden\n"

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "", fmt.Errorf("recording the override: %w", err)
	}

	return path, nil
}
