package records

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/stack"
)

// A State is what can be said of the code since a record was written.
type State string

// The states.
const (
	Counted    State = "counted"     // Commits says how many
	BranchGone State = "branch gone" // the branch was here and is not
	Rewritten  State = "rewritten"   // the branch no longer holds the record's commit
	Unknown    State = "unknown"     // Reason says why
)

// Moved is how far the code has moved since a record was written.
type Moved struct {
	State   State
	Commits int
	// Gone is set beside a count too: the record's branch is gone, and its
	// paths were counted on Against instead
	Gone    bool
	Against string // the branch compared with
	Reason  string
}

// A Mover answers Moved for one listing's records. It reads the refs once
// and gives records written at one place one answer. A git failure is an
// Unknown with its reason, never an error, so it fails no listing.
type Mover struct {
	dir     string
	refs    map[string]string // full refname to sha
	refsErr error
	trunk   string
	known   map[string]Moved
}

// NewMover reads the refs of the repository at dir.
func NewMover(ctx context.Context, dir string) *Mover {
	m := &Mover{dir: dir, refs: map[string]string{}, known: map[string]Moved{}}

	out, err := gitx.Exec(ctx, dir, "for-each-ref", "--format=%(refname) %(objectname)",
		"refs/heads", "refs/remotes/origin")
	m.refsErr = err

	for line := range strings.SplitSeq(out, "\n") {
		if ref, sha, ok := strings.Cut(line, " "); ok {
			m.refs[ref] = sha
		}
	}

	if err == nil {
		m.trunk, _ = stack.LocalDefault(ctx, dir)
	}

	return m
}

// HasBranch reports a ref of branch here or on origin.
func (m *Mover) HasBranch(branch string) bool { return len(m.tips(branch)) > 0 }

// Of is how far the code has moved since r was written.
func (m *Mover) Of(ctx context.Context, r Record) Moved {
	key := strings.Join(append([]string{string(r.Kind), r.Branch, r.Explain.BranchRef, r.Commit}, r.Paths...), "\x00")

	got, ok := m.known[key]
	if !ok {
		got = m.of(ctx, r)
		m.known[key] = got
	}

	return got
}

var commitID = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// SameAt reports that the code r explains reads at commit as it did when r was
// written, under r's paths when it has any. Mover counts on r's own branch,
// which says nothing of another checkout. What git cannot compare is not the same.
func SameAt(ctx context.Context, dir string, r Record, commit string) bool {
	if !commitID.MatchString(r.Commit) || !commitID.MatchString(commit) {
		return false
	}

	if r.Commit == commit {
		return true
	}

	_, same, err := gitx.Read(ctx, dir, append([]string{"diff", "--quiet", r.Commit, commit, "--"}, r.Paths...)...)

	return same && err == nil
}

func unknown(reason string) Moved { return Moved{State: Unknown, Reason: reason} }

// tips are the branch's local tip, then origin's, the ones that exist.
func (m *Mover) tips(branch string) []string {
	var out []string

	for _, prefix := range []string{"refs/heads/", "refs/remotes/origin/"} {
		if sha := m.refs[prefix+branch]; branch != "" && sha != "" {
			out = append(out, sha)
		}
	}

	return slices.Compact(out)
}

func (m *Mover) of(ctx context.Context, r Record) Moved {
	switch {
	case !commitID.MatchString(r.Commit):
		// read from a file, and handed to git as an argument
		return unknown("the record names no commit")
	case m.refsErr != nil:
		return unknown("git could not read the branches: " + firstLine(m.refsErr))
	}

	branch := r.Branch
	// an audit's report names no branch before it had the line, and a file is
	// compared even when it was explained with no branch checked out
	// a started audit's own branch only marks where it began: nobody commits
	// to it, so it would read as current until it is removed
	started := r.Kind == Audit && strings.HasPrefix(branch, string(Audit)+"/")
	if started || branch == "" && (r.Kind == Audit || len(r.Paths) > 0) {
		branch = m.trunk
	}

	gone := false

	if !m.HasBranch(branch) {
		here := r.Explain.BranchRef != explain.RefNone && branch != ""

		switch {
		case len(r.Paths) > 0 && m.HasBranch(m.trunk):
			gone, branch = here, m.trunk
		case branch == "":
			return unknown("no branch was checked out")
		case !here:
			return unknown("the branch " + branch + " was never in this clone")
		default:
			return Moved{State: BranchGone, Gone: true, Against: branch}
		}
	}

	out := m.count(ctx, r, branch, gone)
	out.Gone, out.Against = gone, branch

	return out
}

// count compares r's commit with branch, one of whose tips exists.
func (m *Mover) count(ctx context.Context, r Record, branch string, gone bool) Moved {
	if !gitx.HasCommit(ctx, m.dir, r.Commit) {
		if gone {
			return Moved{State: BranchGone}
		}

		return unknown("this clone no longer holds the commit")
	}

	tips := m.tips(branch)

	var since *Moved

	// the local branch and origin's may each be ahead, so the larger count
	// stands: a commit fetched and not pulled has moved the code too
	for _, tip := range tips {
		on, err := gitx.IsAncestor(ctx, m.dir, r.Commit, tip)
		if err != nil {
			return unknown("git could not compare the commits: " + firstLine(err))
		}

		if !on {
			continue
		}

		if got := m.commits(ctx, r, tip); since == nil || got.Commits > since.Commits {
			since = &got
		}
	}

	if since != nil {
		return *since
	}

	if len(r.Paths) > 0 {
		// a squash or a rebase makes new commits of the same content
		if _, same, err := gitx.Read(ctx, m.dir,
			m.withPaths([]string{"diff", "--quiet", r.Commit, tips[0]}, r.Paths)...); err == nil && same {
			return Moved{State: Counted}
		}

		// the branch is another one than the record's, so nothing was rewritten
		if gone || r.Branch != branch {
			return m.commits(ctx, r, tips[0])
		}
	}

	if gitx.Out(ctx, m.dir, "rev-parse", "--is-shallow-repository") == "true" {
		return unknown("this clone is shallow, so the commits between are missing")
	}

	return Moved{State: Rewritten}
}

func (m *Mover) commits(ctx context.Context, r Record, tip string) Moved {
	out, err := gitx.Exec(ctx, m.dir, m.withPaths([]string{"rev-list", "--count", r.Commit + ".." + tip}, r.Paths)...)
	if err != nil {
		return unknown("git could not count the commits: " + firstLine(err))
	}

	n, err := strconv.Atoi(out)
	if err != nil {
		return unknown("git gave no count")
	}

	return Moved{State: Counted, Commits: n}
}

// withPaths limits a git command to paths, each read as a name and never as
// a pattern.
func (m *Mover) withPaths(args, paths []string) []string {
	if len(paths) == 0 {
		return args
	}

	return slices.Concat([]string{"--literal-pathspecs"}, args, []string{"--"}, paths)
}

func firstLine(err error) string {
	if exit, ok := errors.AsType[*gitx.ExitError](err); ok && strings.TrimSpace(exit.Stderr) != "" {
		err = errors.New(strings.TrimSpace(exit.Stderr))
	}

	line, _, _ := strings.Cut(err.Error(), "\n")

	return line
}
