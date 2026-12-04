package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// ErrNotComparable refuses a comparison of two runs that did not start from
// the same task and tree, because their changes would not answer one question.
var ErrNotComparable = errors.New("the two runs cannot be compared")

// A Comparison is two runs of one starting tree, path by path.
type Comparison struct {
	A     RunInfo        `json:"a"`
	B     RunInfo        `json:"b"`
	Files []ComparedFile `json:"files"`
}

// A ComparedFile is one path of either run, with its status in each. Same is
// true when the two after trees hold the same thing there.
type ComparedFile struct {
	Path string `json:"path"`
	A    Status `json:"a"`
	B    Status `json:"b"`
	Same bool   `json:"same"`
	Link bool   `json:"link,omitempty"`
}

// Compare lines up a and b path by path. Their summaries must not name
// different scenarios or arms, and their before trees must match, paths and
// bytes, else the error wraps ErrNotComparable and says why.
func Compare(ctx context.Context, a, b Run) (Comparison, error) {
	if err := sameTask(a.Info(), b.Info()); err != nil {
		return Comparison{}, err
	}

	af, err := a.Files(ctx)
	if err != nil {
		return Comparison{}, err
	}

	bf, err := b.Files(ctx)
	if err != nil {
		return Comparison{}, err
	}

	byPath := func(files []File) map[string]File {
		m := make(map[string]File, len(files))
		for _, f := range files {
			m[f.Path] = f
		}

		return m
	}
	am, bm := byPath(af), byPath(bf)

	if err := sameBefore(ctx, a, b, am, bm); err != nil {
		return Comparison{}, err
	}

	paths := map[string]bool{}
	for p := range am {
		paths[p] = true
	}

	for p := range bm {
		paths[p] = true
	}

	files := make([]ComparedFile, 0, len(paths))

	for p := range paths {
		x, y := am[p], bm[p]
		c := ComparedFile{Path: p, A: statusOr(x), B: statusOr(y), Link: x.Link || y.Link}

		c.Same, err = sameAfter(ctx, a, b, c)
		if err != nil {
			return Comparison{}, err
		}

		files = append(files, c)
	}

	slices.SortFunc(files, func(x, y ComparedFile) int { return strings.Compare(x.Path, y.Path) })

	return Comparison{A: a.Info(), B: b.Info(), Files: files}, nil
}

// sameTask checks what the summaries say. Scenarios can share a fixture, so
// two of them may start from identical trees and still pose different tasks.
// Eval arms prepare one fixture differently, so their trees differ anyway,
// and the arm check names that cause rather than a file.
func sameTask(a, b RunInfo) error {
	type task struct {
		Scenario string `json:"scenario"`
		Arm      string `json:"arm"`
	}

	read := func(r RunInfo) task {
		var t task

		_ = json.Unmarshal(r.Summary, &t)

		return t
	}

	ta, tb := read(a), read(b)
	as, aa, bs, ba := ta.Scenario, ta.Arm, tb.Scenario, tb.Arm

	switch {
	case as != "" && bs != "" && as != bs:
		return fmt.Errorf("%w: different scenarios, %s and %s", ErrNotComparable, as, bs)
	case aa != ba:
		return fmt.Errorf("%w: different arms, %q and %q", ErrNotComparable, aa, ba)
	}

	return nil
}

// Swapped is the same comparison with A and B traded, so one computed pair
// answers either order.
func (c Comparison) Swapped() Comparison {
	files := make([]ComparedFile, len(c.Files))
	for i, f := range c.Files {
		f.A, f.B = f.B, f.A
		files[i] = f
	}

	return Comparison{A: c.B, B: c.A, Files: files}
}

// statusOr is a file's status, unchanged for a path the run does not list:
// neither of its trees holds it, so the run did nothing there.
func statusOr(f File) Status {
	if f.Status == "" {
		return Unchanged
	}

	return f.Status
}

// sameBefore holds when both runs list the same before paths with the same
// bytes. A path is in a run's before tree unless the run added it.
func sameBefore(ctx context.Context, a, b Run, am, bm map[string]File) error {
	inBefore := func(m map[string]File, p string) bool {
		f, ok := m[p]

		return ok && f.Status != Added
	}

	for _, pair := range [][2]map[string]File{{am, bm}, {bm, am}} {
		for p := range pair[0] {
			if inBefore(pair[0], p) != inBefore(pair[1], p) {
				return fmt.Errorf("%w: %s is in one before tree only", ErrNotComparable, p)
			}
		}
	}

	for p := range am {
		if !inBefore(am, p) {
			continue
		}

		same, err := sameContent(ctx, a, b, Before, p)
		if err != nil {
			return err
		}

		if !same {
			return fmt.Errorf("%w: %s differs between the before trees", ErrNotComparable, p)
		}
	}

	return nil
}

// sameAfter reads the two after trees only where the statuses leave it open.
// A run that left a path unchanged holds the shared before there, and one
// that changed it does not, so only a path both changed needs its bytes.
func sameAfter(ctx context.Context, a, b Run, c ComparedFile) (bool, error) {
	touchedA, touchedB := c.A != Unchanged, c.B != Unchanged

	switch {
	case !touchedA && !touchedB:
		return true, nil
	case touchedA != touchedB:
		return false, nil
	case c.A == Deleted || c.B == Deleted:
		return c.A == c.B, nil
	}

	return sameContent(ctx, a, b, After, c.Path)
}

// sameContent compares one side of a path across the two runs. A link reads
// as its target, so two links compare by where they point.
func sameContent(ctx context.Context, a, b Run, side Side, p string) (bool, error) {
	x, err := a.Content(ctx, side, p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	y, err := b.Content(ctx, side, p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	return bytes.Equal(x, y), nil
}
