package auditmap

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Window is what an audit was asked to cover, as typed: everything, since a
// ref or a date, or since the last audit when both are empty.
type Window struct {
	Since string
	All   bool
}

// allWord is the window that covers the whole tree.
const allWord = "all"

var (
	// refWord is what a ref may be made of. An agent types it on a command
	// line, so nothing a shell reads gets through.
	refWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./@^~{}+-]*$`)
	day     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// ParseWindow reads a window as the audit skill takes it: nothing,
// `since <ref | date>` or `all`.
func ParseWindow(args string) (Window, error) {
	switch f := strings.Fields(args); {
	case len(f) == 0:
		return Window{}, nil
	case len(f) == 1 && f[0] == allWord:
		return Window{All: true}, nil
	case len(f) == 2 && f[0] == "since" && refWord.MatchString(f[1]):
		return Window{Since: f[1]}, nil
	}

	return Window{}, errors.New("an audit's window is nothing, `since <ref>`, `since <yyyy-mm-dd>` or `all`")
}

// String is the window as the audit skill takes it, "" since the last audit.
func (w Window) String() string {
	switch {
	case w.All:
		return allWord
	case w.Since != "":
		return "since " + w.Since
	}

	return ""
}

// How a span's start was found.
const (
	FromAudit = "last audit"
	FromTag   = "last tag"
	FromRef   = "ref"
	FromDate  = "date"
	FromStart = "all"
)

// A Span is a window settled against the repository.
type Span struct {
	// Range is what the map takes: `<base>..<head>`, or `all`
	Range string `json:"range"`
	// From is how the start was found, and Start what it was found as: a
	// tag, a ref, a date or an audit's name
	From  string `json:"from"`
	Start string `json:"start,omitempty"`
	Base  string `json:"base,omitempty"` // the start's commit, "" for all
	Head  string `json:"head"`
	// Commits is how many the range holds, 0 when nothing shipped since
	Commits int `json:"commits"`
	// Note says why the start is not the one asked for
	Note string `json:"note,omitempty"`
}

// ErrNoStart is a project with neither an audit nor a tag to start from.
var ErrNoStart = errors.New("there is no earlier audit and no tag to start from: name a ref or a date, or take all")

// Settle finds where w starts, against the audits saved under root.
func Settle(ctx context.Context, src Source, root storage.Root, w Window) (Span, error) {
	head, err := commitOf(ctx, src.Dir, src.head())
	if err != nil {
		return Span{}, fmt.Errorf("reading the audit's head: %w", err)
	}

	s := Span{Head: head}

	switch {
	case w.All:
		s.From = FromStart
	case w.Since == "":
		err = s.sinceLast(ctx, src.Dir, root)
	case day.MatchString(w.Since):
		err = s.sinceDate(ctx, src.Dir, w.Since)
	default:
		s.From, s.Start = FromRef, w.Since

		if s.Base, err = commitOf(ctx, src.Dir, w.Since); err != nil {
			err = fmt.Errorf("%s names no commit here", w.Since)
		}
	}

	if err != nil {
		return Span{}, err
	}

	s.Range = allWord
	revs := []string{s.Head}

	if s.Base != "" {
		s.Range = s.Base + ".." + s.Head
		revs = []string{s.Range}
	}

	out, err := gitx.Exec(
		ctx,
		src.Dir,
		slices.Concat([]string{"rev-list", "--count", "--no-merges"}, revs, []string{"--"})...)
	if err != nil {
		return Span{}, fmt.Errorf("counting the window's commits: %w", err)
	}

	if s.Commits, err = strconv.Atoi(strings.TrimSpace(out)); err != nil {
		return Span{}, fmt.Errorf("counting the window's commits: %w", err)
	}

	return s, nil
}

// sinceLast starts where the newest audit ended, else at the last tag.
func (s *Span) sinceLast(ctx context.Context, dir string, root storage.Root) error {
	audits, err := records.List(root, records.Filter{Kind: records.Audit})
	if err != nil {
		return err
	}

	i := slices.IndexFunc(audits, func(r records.Record) bool { return r.Commit != "" })
	if i >= 0 {
		last := audits[i]
		s.From, s.Start = FromAudit, last.Name

		at, err := commitOf(ctx, dir, last.Commit)
		if err == nil {
			on, err := gitx.IsAncestor(ctx, dir, at, s.Head)
			if err != nil {
				return err
			}

			if on {
				s.Base = at

				return nil
			}

			// a squash merge leaves the audited head off the branch
			if base := gitx.Out(ctx, dir, "merge-base", at, s.Head); base != "" {
				s.Base = base
				s.Note = "the last audit's commit is not on this branch, so the window starts where the two part"

				return nil
			}
		}

		s.Note = "git no longer has the last audit's commit, so the window starts at the last tag"
	}

	tag := gitx.Out(ctx, dir, "describe", "--tags", "--abbrev=0", s.Head)
	if tag == "" {
		return ErrNoStart
	}

	s.From, s.Start = FromTag, tag

	s.Base, err = commitOf(ctx, dir, "refs/tags/"+tag)

	return err
}

// sinceDate starts at the last commit before the day began. A day older than
// the first commit covers everything.
func (s *Span) sinceDate(ctx context.Context, dir, date string) error {
	at, err := time.ParseInLocation(time.DateOnly, date, time.Local)
	if err != nil {
		return fmt.Errorf("%s is not a date", date)
	}

	s.From, s.Start = FromDate, date

	s.Base, err = gitx.Exec(ctx, dir, "rev-list", "-1", "--before="+at.Format(time.RFC3339), s.Head, "--")
	s.Base = strings.TrimSpace(s.Base)

	return err
}

// commitOf is the commit rev names.
func commitOf(ctx context.Context, dir, rev string) (string, error) {
	out, err := gitx.Exec(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")

	return strings.TrimSpace(out), err
}
