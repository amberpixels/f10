package lore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// How Why linked the blamed commit to a change.
const (
	ViaTrailer = "trailer"
	ViaAnchor  = "anchor"
)

// WhyResult is what lore knows about one line.
type WhyResult struct {
	Path    string   `json:"path"`
	Line    int      `json:"line"`
	Rev     string   `json:"rev,omitempty"` // the revision the line was read at; the working tree when empty
	Commit  string   `json:"commit"`
	Via     string   `json:"via"`
	Records []Record `json:"records"`
}

// Record is one change's part of a why answer.
type Record struct {
	Change  string  `json:"change"`
	Intent  *Entry  `json:"intent,omitempty"`
	Verdict *Entry  `json:"verdict,omitempty"`
	Entries []Entry `json:"entries"` // decisions, findings and lessons on the line
}

// Why is the lore on line of path: entries anchored there in the changes the
// blamed commit's Change: (else Task:) trailers name, else entries anchored at
// that commit on the path; none is ErrNoRecord. rev blames the file as that
// revision had it, so a rewritten line answers with the change that wrote it.
func (s *Store) Why(ctx context.Context, path string, line int, rev string) (*WhyResult, error) {
	commit, err := s.Git.BlameLine(ctx, path, line, rev)
	if err != nil {
		return nil, err
	}

	trailers, err := s.Git.Trailers(ctx, commit)
	if err != nil {
		return nil, err
	}

	res := &WhyResult{Path: path, Line: line, Rev: rev, Commit: commit, Via: ViaTrailer}

	changes := trailers[TrailerChange]
	if len(changes) == 0 {
		changes = trailers[TrailerTask]
	}

	for _, change := range changes {
		if checkChangeID(change) != nil {
			continue
		}

		entries, err := s.effectiveLoose(change)
		if errors.Is(err, ErrNoRecord) {
			continue
		}

		if err != nil {
			return nil, err
		}

		res.Records = append(res.Records, recordFor(change, entries, onLine(entries, path, line)))
	}

	if len(res.Records) > 0 {
		return res, nil
	}

	res.Via = ViaAnchor

	all, err := s.Changes()
	if err != nil {
		return nil, err
	}

	for _, change := range all {
		entries, err := s.effectiveLoose(change)
		if err != nil {
			return nil, err
		}

		matched, err := s.atCommit(ctx, entries, path, line, commit)
		if err != nil {
			return nil, err
		}

		if len(matched) > 0 {
			res.Records = append(res.Records, recordFor(change, entries, matched))
		}
	}

	if len(res.Records) == 0 {
		return nil, ErrNoRecord
	}

	return res, nil
}

// atCommit keeps the entries anchored on path at the blamed commit, and
// those anchored on the line at an ancestor of it: an anchor written before
// its code was committed names the parent of the commit blame finds.
func (s *Store) atCommit(ctx context.Context, entries []Entry, path string, line int, commit string) ([]Entry, error) {
	near := map[string]bool{}
	for _, e := range onLine(entries, path, line) {
		near[e.ID] = true
	}

	var out []Entry

	for _, e := range filterEntries(entries, func(a Anchor) bool { return a.Path == path }) {
		for _, a := range e.Anchors {
			if a.Path != path {
				continue
			}

			hit := sameCommit(a.Commit, commit)
			if !hit && near[e.ID] {
				ok, err := s.Git.IsAncestor(ctx, a.Commit, commit)
				if err != nil {
					return nil, err
				}

				hit = ok
			}

			if hit {
				out = append(out, e)

				break
			}
		}
	}

	return out, nil
}

// onLine keeps the anchored entries covering the line, and those sharing a
// symbol with an anchor that covers it, so a decision on a function still
// answers after the function grew.
func onLine(entries []Entry, path string, line int) []Entry {
	symbols := map[string]bool{}

	for _, e := range entries {
		for _, a := range e.Anchors {
			if a.Symbol != "" && a.Covers(path, line) {
				symbols[a.Symbol] = true
			}
		}
	}

	return filterEntries(entries, func(a Anchor) bool {
		return a.Covers(path, line) || (a.Path == path && a.Symbol != "" && symbols[a.Symbol])
	})
}

// filterEntries keeps the decisions, findings, additions and live lessons
// with an anchor match accepts.
func filterEntries(entries []Entry, match func(Anchor) bool) []Entry {
	var out []Entry

	for _, e := range entries {
		switch e.Kind {
		case KindDecision, KindFinding, KindAddition:
		case KindLesson:
			if e.Retired {
				continue
			}
		case KindIntent, KindVerdict:
			continue
		}

		if slices.ContainsFunc(e.Anchors, match) {
			out = append(out, e)
		}
	}

	return out
}

//nolint:lostfield // picks the intent and latest verdict out of the change
func recordFor(change string, entries, matched []Entry) Record {
	r := Record{Change: change, Entries: matched}

	if r.Entries == nil {
		r.Entries = []Entry{}
	}

	for _, e := range entries {
		switch e.Kind {
		case KindIntent:
			if r.Intent == nil {
				r.Intent = &e
			}
		case KindVerdict:
			if r.Verdict == nil || later(e, *r.Verdict) {
				r.Verdict = &e
			}
		case KindDecision, KindFinding, KindLesson, KindAddition:
		}
	}

	return r
}

// sameCommit matches gitx.SameCommit; lore keeps its own copy because it
// stays extractable (imports_test.go).
func sameCommit(a, b string) bool {
	if len(a) < 7 || len(b) < 7 {
		return false
	}

	a, b = strings.ToLower(a), strings.ToLower(b)

	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// Lessons is every effective, non-retired lesson anchored to path, across
// every change, oldest first.
func (s *Store) Lessons(path string) ([]Entry, error) {
	return s.OnPaths([]string{path}, KindLesson)
}

// Decisions is every effective decision anchored to path, across every
// change, oldest first: what a plan touching the file must not undo blind.
func (s *Store) Decisions(path string) ([]Entry, error) {
	return s.OnPaths([]string{path}, KindDecision)
}

// OnPaths is the effective entries of kinds with an anchor on one of paths,
// retired lessons left out, oldest first. It reads every change once, so a
// caller with many paths asks once rather than per path.
func (s *Store) OnPaths(paths []string, kinds ...Kind) ([]Entry, error) {
	changes, err := s.Changes()
	if err != nil {
		return nil, err
	}

	on := make(map[string]bool, len(paths))
	for _, p := range paths {
		on[p] = true
	}

	var out []Entry

	for _, change := range changes {
		entries, err := s.effectiveLoose(change)
		if err != nil {
			return nil, err
		}

		for _, e := range entries {
			if !slices.Contains(kinds, e.Kind) || e.Retired {
				continue
			}

			if slices.ContainsFunc(e.Anchors, func(a Anchor) bool { return on[a.Path] }) {
				out = append(out, e)
			}
		}
	}

	slices.SortStableFunc(out, func(a, b Entry) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID))
	})

	return out, nil
}

// Settled is a finding settled without a fix, with its anchors on the asked
// paths that still have code at HEAD.
type Settled struct {
	Finding Entry     `json:"finding"`
	Tracked []Tracked `json:"tracked"`
}

// Tracked is one anchor followed from its commit to HEAD. Now is nil when
// the check could not run, and Unchecked then says why.
type Tracked struct {
	Anchor    Anchor  `json:"anchor"`
	Now       *Anchor `json:"now,omitempty"`
	Changed   int     `json:"changed"` // anchored lines changed or deleted since
	Checked   bool    `json:"checked"`
	Unchecked string  `json:"unchecked,omitempty"`
}

// SettledFindings is the effective wontfix and duplicate findings anchored
// on paths, newest first. A fixed one is left out, as is one whose anchored
// lines all changed or whose file is gone: the code it judged is not there.
func (s *Store) SettledFindings(ctx context.Context, paths []string) ([]Settled, error) {
	entries, err := s.OnPaths(paths, KindFinding)
	if err != nil {
		return nil, err
	}

	on := make(map[string]bool, len(paths))
	for _, p := range paths {
		on[p] = true
	}

	type diffKey struct{ commit, path string }

	type diff struct {
		hunks []Hunk
		err   error
	}

	diffs := map[diffKey]diff{}

	var out []Settled

	for _, e := range entries {
		if e.Status != "wontfix" && e.Status != "duplicate" {
			continue
		}

		var kept []Tracked

		for _, a := range e.Anchors {
			if !on[a.Path] {
				continue
			}

			k := diffKey{a.Commit, a.Path}

			d, ok := diffs[k]
			if !ok {
				d.hunks, d.err = s.Git.Hunks(ctx, a.Commit, a.Path)
				diffs[k] = d
			}

			switch {
			case errors.Is(d.err, ErrNoCommit):
				kept = append(kept, Tracked{Anchor: a, Unchecked: short(a.Commit) + " is not in this clone"})
			case errors.Is(d.err, ErrNotAtCommit):
				kept = append(kept, Tracked{Anchor: a, Unchecked: short(a.Commit) + " does not hold the file"})
			case errors.Is(d.err, ErrNoRecord):
			case d.err != nil:
				return nil, d.err
			default:
				if t := track(a, d.hunks); t.Now != nil {
					kept = append(kept, t)
				}
			}
		}

		if len(kept) > 0 {
			out = append(out, Settled{Finding: e, Tracked: kept})
		}
	}

	slices.Reverse(out)

	return out, nil
}

// track maps the anchor's lines through the hunks: a line inside a hunk's
// old side changed, a line after it moved by the hunk's growth.
func track(a Anchor, hunks []Hunk) Tracked {
	t := Tracked{Anchor: a, Checked: true}
	first, last := 0, 0

	for line := a.Line; line <= max(a.EndLine, a.Line); line++ {
		at, changed := line, false

		for _, h := range hunks {
			end := h.OldLine // an insertion lands after OldLine
			if h.OldCount > 0 {
				end = h.OldLine + h.OldCount - 1
				if line >= h.OldLine && line <= end {
					changed = true

					break
				}
			}

			if line > end {
				at += h.NewCount - h.OldCount
			}
		}

		if changed {
			t.Changed++

			continue
		}

		if first == 0 {
			first = at
		}

		last = at
	}

	if first != 0 {
		now := a
		now.Line, now.EndLine, now.Commit = first, 0, ""

		if last > first {
			now.EndLine = last
		}

		t.Now = &now
	}

	return t
}

// CheckResult is the gate's answer: it passes with no reasons.
type CheckResult struct {
	Change  string   `json:"change"`
	Reasons []string `json:"reasons,omitempty"`
}

// Pass reports whether nothing held the change back.
func (c *CheckResult) Pass() bool { return len(c.Reasons) == 0 }

// Check fails a change with no intent, no verdict or a latest verdict that
// is not a proceed, or a blocker or major finding still open.
func (s *Store) Check(change string) (*CheckResult, error) {
	res := &CheckResult{Change: change}

	entries, err := s.Effective(change)
	if errors.Is(err, ErrNoRecord) {
		res.Reasons = []string{"no entries for " + change}

		return res, nil
	}

	if err != nil {
		return nil, err
	}

	rec := recordFor(change, entries, nil)

	if rec.Intent == nil {
		res.Reasons = append(res.Reasons, "no intent")
	}

	switch v := rec.Verdict; {
	case v == nil:
		res.Reasons = append(res.Reasons, "no verdict")
	case v.Outcome != "proceed" && v.Outcome != "proceed with changes":
		res.Reasons = append(res.Reasons, fmt.Sprintf("the latest verdict, %s, is %s (%s at %s)",
			v.ID, v.Outcome, v.Gate, v.Commit))
	}

	for _, e := range entries {
		if e.Kind == KindFinding && e.Status == "open" && (e.Severity == "blocker" || e.Severity == "major") {
			res.Reasons = append(res.Reasons, fmt.Sprintf("%s finding %s is open: %s",
				e.Severity, e.ID, firstLine(e.Body)))
		}
	}

	return res, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return line
}
