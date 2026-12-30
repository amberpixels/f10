// Package fixcommit finds where the commit that fixed a review finding is
// now, and reads its diff. A squash or a rebase replaces the commit the
// findings file names, so the answer says how the two relate.
package fixcommit

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/gitx"
)

// MaxDiff is the most of a diff Find returns.
const MaxDiff = 256 << 10

// emptyTree is what a root commit is compared with.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// Place is how the commit found relates to the one recorded.
type Place int

const (
	// NotFound is a commit no branch holds, with none that replaced it.
	NotFound Place = iota
	// Recorded is the commit the findings file names.
	Recorded
	// Rewritten is the commit a rebase made of it.
	Rewritten
	// Landed is the commit the whole task landed in.
	Landed
)

// A Fix is what the findings file and its series say about one fix.
type Fix struct {
	Commit   string   // as recorded, empty in a file older than the line
	Paths    []string // the files the finding names
	Snapshot string   // the tree a dirty round read, empty for a clean one
	End      string   // the head an archived series ended at, empty while it is open
}

// Found is where the fix is, and its diff.
type Found struct {
	Diff

	Place  Place
	Commit string // the full sha, empty for NotFound
	Pushed bool   // a branch of origin holds Commit, so the host has it
}

// Diff is a commit's change, cut to the finding's files.
type Diff struct {
	Of       string // the commit it was read from, empty when no commit could be read
	Text     string
	Whole    bool     // the commit changed none of the finding's files, so nothing was cut away
	Cut      bool     // Text stops at MaxDiff
	Snapshot bool     // it starts at the tree the review read, not at the commit's parent
	Others   []string // the files it changed that Text leaves out
}

var hex = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// Find looks for f's commit in dir. def is the default branch's name.
func Find(ctx context.Context, dir, def string, f Fix) (Found, error) {
	recorded := full(ctx, dir, f.Commit)

	out, err := place(ctx, dir, def, recorded, f.End)
	if err != nil {
		return Found{}, err
	}

	// the recorded commit is pinned, and holds the fix alone where the one
	// the task landed in holds everything
	if of := cmp.Or(recorded, out.Commit); of != "" {
		if out.Diff, err = diff(ctx, dir, of, f); err != nil {
			return Found{}, err
		}
	}

	return out, nil
}

// full is the commit's full sha, or "" when this clone lacks it. The value
// comes from a file, so anything but a sha never reaches git.
func full(ctx context.Context, dir, sha string) string {
	sha = strings.ToLower(strings.TrimSpace(sha))
	if !hex.MatchString(sha) {
		return ""
	}

	return gitx.Out(ctx, dir, "rev-parse", "--verify", "-q", sha+"^{commit}")
}

const (
	remote = "refs/remotes/origin"
	local  = "refs/heads"
)

// place prefers what the host holds, since only that can be linked.
func place(ctx context.Context, dir, def, recorded, end string) (Found, error) {
	if recorded != "" {
		if on, err := held(ctx, dir, recorded, remote); on || err != nil {
			return Found{Place: Recorded, Commit: recorded, Pushed: true}, err
		}

		if sha, err := rewritten(ctx, dir, recorded, "--remotes=origin"); sha != "" || err != nil {
			return Found{Place: Rewritten, Commit: sha, Pushed: true}, err
		}
	}

	// other ends of a series record a branch's head, which is no landing
	if head := full(ctx, dir, end); head != "" {
		if pushed := on(ctx, dir, head, remote+"/"+def); pushed || on(ctx, dir, head, local+"/"+def) {
			return Found{Place: Landed, Commit: head, Pushed: pushed}, nil
		}
	}

	if recorded != "" {
		if on, err := held(ctx, dir, recorded, local); on || err != nil {
			return Found{Place: Recorded, Commit: recorded}, err
		}

		if sha, err := rewritten(ctx, dir, recorded, "--branches"); sha != "" || err != nil {
			return Found{Place: Rewritten, Commit: sha}, err
		}
	}

	return Found{}, nil
}

// on is false for a ref the clone lacks, such as origin's in a local repo.
func on(ctx context.Context, dir, sha, ref string) bool {
	ok, err := gitx.IsAncestor(ctx, dir, sha, ref)

	return err == nil && ok
}

func held(ctx context.Context, dir, sha, refs string) (bool, error) {
	out, err := gitx.Exec(ctx, dir, "for-each-ref", "--count=1", "--contains", sha, "--format=%(refname)", refs)

	return out != "", err
}

// rewritten is the one commit on branches with the author, author time and
// subject of sha. A rebase keeps all three, even where it settled a conflict
// and so changed the patch. Two matches are none, since a wrong commit is
// worse than no link.
func rewritten(ctx context.Context, dir, sha, branches string) (string, error) {
	const same = "%an%x00%ae%x00%at%x00%s"

	key, err := gitx.Exec(ctx, dir, "log", "-1", "--format=%at%x00"+same, sha)
	if err != nil {
		return "", err
	}

	// a commit is rewritten after it was written, so older history is skipped
	at, key, _ := strings.Cut(key, "\x00")

	out, err := gitx.Exec(ctx, dir, "log", branches, "--no-merges", "--since=@"+at, "--format=%H%x00"+same)
	if err != nil {
		return "", err
	}

	found := ""

	for line := range strings.SplitSeq(out, "\n") {
		other, k, _ := strings.Cut(line, "\x00")
		if k != key || other == sha {
			continue
		}

		if found != "" {
			return "", nil
		}

		found = other
	}

	return found, nil
}

func diff(ctx context.Context, dir, sha string, f Fix) (Diff, error) {
	d := Diff{Of: sha}

	base := gitx.Out(ctx, dir, "rev-parse", "--verify", "-q", sha+"^1^{commit}")
	if snap := full(ctx, dir, f.Snapshot); snap != "" && base != "" &&
		gitx.Out(ctx, dir, "rev-parse", "--verify", "-q", snap+"^1^{commit}") == base {
		base, d.Snapshot = snap, true
	}

	if base == "" {
		base = emptyTree
	}

	names, err := gitx.Exec(ctx, dir, "diff", "--name-only", "--no-renames", "-z", base, sha, "--")
	if err != nil {
		return Diff{}, err
	}

	// the user's git config may change the prefixes and quote a name
	args := []string{
		"-c", "core.quotepath=off", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames",
		"--src-prefix=a/", "--dst-prefix=b/", base, sha, "--",
	}

	for name := range strings.SplitSeq(names, "\x00") {
		switch {
		case name == "":
		case slices.Contains(f.Paths, name):
			args = append(args, ":(top,literal)"+name)
		default:
			d.Others = append(d.Others, strings.ToValidUTF8(name, "?"))
		}
	}

	if args[len(args)-1] == "--" {
		d.Whole, d.Others = true, nil
	}

	text, err := gitx.Exec(ctx, dir, args...)
	if err != nil {
		return Diff{}, err
	}

	if len(text) > MaxDiff {
		text, d.Cut = text[:MaxDiff], true
		if i := strings.LastIndexByte(text, '\n'); i > 0 {
			text = text[:i]
		}
	}

	d.Text = strings.ToValidUTF8(text, "?")

	return d, nil
}
