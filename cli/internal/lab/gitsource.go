package lab

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A Tree is one side of a git change: a commit, or a worktree's files on
// disk, which hold work no commit records yet.
type Tree struct {
	Commit string
	Dir    string
}

// A GitChange is a change read from a repository: the before commit against
// an after tree, with a transcript read from Claude Code session logs.
type GitChange struct {
	Repo     string
	Before   string
	After    Tree
	Info     RunInfo
	Sessions []string
	// Branch keeps only the session entries made on it. Empty keeps all,
	// because a worktree's folder holds its own branch's sessions alone.
	Branch string
	Inputs []Input
}

// GitSource is a source of the one run a change is.
func GitSource(c GitChange) Source {
	return &gitSource{run: &gitRun{c: c}}
}

type gitSource struct{ run *gitRun }

func (s *gitSource) Runs(context.Context) ([]RunInfo, error) {
	return []RunInfo{s.run.c.Info}, nil
}

func (s *gitSource) Open(_ context.Context, id string) (Run, error) {
	if id != s.run.c.Info.ID {
		return nil, fmt.Errorf("run %q: %w", id, fs.ErrNotExist)
	}

	return s.run, nil
}

type gitRun struct{ c GitChange }

func (r *gitRun) Info() RunInfo { return r.c.Info }

// Live is true for a worktree, whose files change as its agent works.
func (r *gitRun) Live() bool { return r.c.After.Dir != "" }

// Files lists the before commit's paths, then lets git name what changed.
// Renames stay off, because lab shows one path on each side and has no
// rename status.
func (r *gitRun) Files(ctx context.Context) ([]File, error) {
	before, err := r.lsTree(ctx, r.c.Before)
	if err != nil {
		return nil, err
	}

	statuses := map[string]Status{}
	links := map[string]bool{}

	for p, link := range before {
		statuses[p] = Unchanged
		links[p] = link
	}

	diffArgs := []string{"diff", "--name-status", "-z", "--no-renames", r.c.Before}
	dir := r.c.Repo

	if r.c.After.Dir == "" {
		diffArgs = append(diffArgs, r.c.After.Commit)

		after, err := r.lsTree(ctx, r.c.After.Commit)
		if err != nil {
			return nil, err
		}

		for p, link := range after {
			links[p] = links[p] || link
		}
	} else {
		// run in the worktree, so git compares the commit with its files on
		// disk. Untracked files git would track are listed below as added.
		dir = r.c.After.Dir
	}

	out, err := gitRaw(ctx, dir, diffArgs...)
	if err != nil {
		return nil, err
	}

	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		statuses[fields[i+1]] = statusOf(fields[i])
	}

	if r.c.After.Dir != "" {
		out, err := gitRaw(ctx, r.c.After.Dir, "ls-files", "--others", "--exclude-standard", "-z")
		if err != nil {
			return nil, err
		}

		for p := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
			if p != "" {
				statuses[p] = Added
			}
		}

		for p, s := range statuses {
			if s == Deleted {
				continue
			}

			// p is a path git listed inside the worktree
			info, err := os.Lstat(filepath.Join(r.c.After.Dir, filepath.FromSlash(p))) //nolint:gosec // see above
			if err == nil {
				links[p] = links[p] || info.Mode()&fs.ModeSymlink != 0
			}
		}
	}

	files := make([]File, 0, len(statuses))
	for p, s := range statuses {
		files = append(files, File{Path: p, Status: s, Link: links[p]})
	}

	slices.SortFunc(files, func(x, y File) int { return strings.Compare(x.Path, y.Path) })

	return files, nil
}

func statusOf(letter string) Status {
	switch letter {
	case "A":
		return Added
	case "D":
		return Deleted
	default:
		return Modified
	}
}

func (r *gitRun) Content(ctx context.Context, side Side, p string) ([]byte, error) {
	switch {
	case side == Before:
		return r.blob(ctx, r.c.Before, p)
	case side == After && r.c.After.Dir == "":
		return r.blob(ctx, r.c.After.Commit, p)
	case side == After:
		return readIn(r.c.After.Dir, p)
	}

	return nil, fmt.Errorf("side %q is neither %s nor %s", side, Before, After)
}

// readIn reads p inside dir through a root, so ../ and a link pointing out
// fail. A link reads as its target, and .git is never served.
func readIn(dir, p string) ([]byte, error) {
	if p == ".git" || strings.HasPrefix(p, ".git/") {
		return nil, fmt.Errorf("%s: %w", p, fs.ErrNotExist)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	name := filepath.FromSlash(p)

	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}

	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := root.Readlink(name)

		return []byte(target), err
	case info.IsDir():
		return nil, fmt.Errorf("%s: %w", p, fs.ErrNotExist)
	}

	return root.ReadFile(name)
}

func (r *gitRun) Transcript(context.Context) ([]Event, error) {
	return ReadSessions(r.c.Sessions, r.c.Branch)
}

func (r *gitRun) Inputs(context.Context) ([]Input, error) {
	if r.c.Inputs == nil {
		return []Input{}, nil
	}

	return r.c.Inputs, nil
}

// Search reads a commit with one git grep, because the generic search
// would spawn a cat-file per file of the tree. A worktree reads from disk.
func (r *gitRun) Search(ctx context.Context, query string, limit int) (Matches, error) {
	if r.c.After.Dir != "" {
		return Search(ctx, r, query, limit)
	}

	out := Matches{Matches: []Match{}}

	links, err := r.lsTree(ctx, r.c.After.Commit)
	if err != nil {
		return out, err
	}

	body, err := gitRaw(ctx, r.c.Repo, "grep", "-I", "-i", "-F", "-n", "-z", "-e", query, r.c.After.Commit)
	if err != nil {
		// exit 1 is no match, which git reports with no stderr
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
			return out, nil
		}

		return out, err
	}

	prefix := r.c.After.Commit + ":"

	for line := range strings.SplitSeq(strings.TrimSuffix(string(body), "\n"), "\n") {
		// <commit>:<path> NUL <line> NUL <text>
		parts := strings.SplitN(line, "\x00", 3)
		if len(parts) != 3 {
			continue
		}

		p := strings.TrimPrefix(parts[0], prefix)
		if links[p] {
			continue
		}

		n, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}

		if len(out.Matches) == limit {
			out.Truncated = true

			break
		}

		out.Matches = append(out.Matches, Match{Path: p, Line: n, Text: cut(strings.TrimRight(parts[2], "\r"))})
	}

	return out, nil
}

// Diff is empty: git holds no patch of its own, and the UI diffs each file.
func (r *gitRun) Diff(context.Context) ([]byte, error) { return []byte{}, nil }

// lsTree is a commit's files by path, true for a link.
func (r *gitRun) lsTree(ctx context.Context, commit string) (map[string]bool, error) {
	out, err := gitRaw(ctx, r.c.Repo, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}

	tree := map[string]bool{}

	for entry := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}

		// a submodule is a commit, not a file either side can show
		if strings.Contains(meta, " commit ") {
			continue
		}

		tree[p] = strings.HasPrefix(meta, "120000 ")
	}

	return tree, nil
}

// blob is a path as the commit holds it. A link's blob is its target, as
// the folder source reads a link.
func (r *gitRun) blob(ctx context.Context, commit, p string) ([]byte, error) {
	body, err := gitRaw(ctx, r.c.Repo, "cat-file", "blob", commit+":"+p)
	if err != nil {
		return nil, fmt.Errorf("%s at %s: %w", p, commit, fs.ErrNotExist)
	}

	return body, nil
}

// gitRaw is git's stdout untrimmed, because a blob's last newline is part of
// the file.
var gitRaw = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// a worktree an agent is using must not have its index refreshed under it
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("git %s: %s", args[0], msg)
		}

		return nil, errors.Join(fmt.Errorf("git %s", args[0]), err)
	}

	return out, nil
}
