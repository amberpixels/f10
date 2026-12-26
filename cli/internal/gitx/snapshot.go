package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// KeptRefs is where Keep pins a commit: outside refs/heads and refs/remotes,
// so no default push sends it and no branch listing shows it.
const KeptRefs = "refs/reviewed/"

// SnapshotMaxFile is the largest untracked file a snapshot takes in: a
// review leaves a larger one unread, so the snapshot leaves it out too.
const SnapshotMaxFile = 300 * 1024

// A Snapshot is what a checkout held when it was read.
type Snapshot struct {
	Head   string // HEAD, short
	Commit string // the working tree as a commit on HEAD; empty when the tree is HEAD's
}

// Dirty reports a tree that differed from HEAD.
func (s Snapshot) Dirty() bool { return s.Commit != "" }

// Keep pins sha under a ref named by sha itself, so the ref never moves and
// a squash merge or a deleted branch cannot take the commit away.
func Keep(ctx context.Context, dir, sha string) error {
	full, err := Exec(ctx, dir, "rev-parse", "--verify", sha+"^{commit}")
	if err != nil {
		return err
	}

	_, err = Exec(ctx, dir, "update-ref", KeptRefs+full, full)

	return err
}

// TakeSnapshot keeps what dir's tree holds now: HEAD when the tree is
// clean, else a commit of the tracked changes and the untracked text files
// under SnapshotMaxFile. It goes through a copy of the index, so the index,
// the tree and the stash stay as they were. The commit carries a fixed
// identity and HEAD's dates, so the same tree gives the same sha.
func TakeSnapshot(ctx context.Context, dir string) (Snapshot, error) {
	head, err := Exec(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return Snapshot{}, err
	}

	snap := Snapshot{Head: Out(ctx, dir, "rev-parse", "--short", "HEAD")}

	tree, err := workingTree(ctx, dir)
	if err != nil {
		return Snapshot{}, err
	}

	if tree == Out(ctx, dir, "rev-parse", "HEAD^{tree}") {
		return snap, Keep(ctx, dir, head)
	}

	date := Out(ctx, dir, "show", "-s", "--format=%cI", "HEAD", "--")
	env := []string{
		"GIT_AUTHOR_NAME=reviewed", "GIT_AUTHOR_EMAIL=reviewed@localhost", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=reviewed", "GIT_COMMITTER_EMAIL=reviewed@localhost", "GIT_COMMITTER_DATE=" + date,
	}

	snap.Commit, err = gitEnv(ctx, dir, env, nil, "commit-tree", tree, "-p", head, "-m", "the tree a review read")
	if err != nil {
		return Snapshot{}, err
	}

	return snap, Keep(ctx, dir, snap.Commit)
}

// workingTree writes dir's working tree as a tree object and returns its sha.
func workingTree(ctx context.Context, dir string) (string, error) {
	// from the top, so the paths ls-files names are the ones add reads
	dir, err := Toplevel(ctx, dir)
	if err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp("", "index-*")
	if err != nil {
		return "", err
	}

	defer os.Remove(tmp.Name())

	env := []string{"GIT_INDEX_FILE=" + tmp.Name()}

	// seeded from the real index, unchanged files keep their stat data and are not hashed again
	if err := copyIndex(ctx, dir, tmp); err != nil {
		if _, err := gitEnv(ctx, dir, env, nil, "read-tree", "HEAD"); err != nil {
			return "", err
		}
	}

	if _, err := gitEnv(ctx, dir, env, nil, "add", "-u"); err != nil {
		return "", err
	}

	untracked, err := Exec(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}

	var paths bytes.Buffer

	for p := range strings.SplitSeq(untracked, "\x00") {
		if p != "" && readable(filepath.Join(dir, p)) {
			paths.WriteString(p)
			paths.WriteByte(0)
		}
	}

	if paths.Len() > 0 {
		// literal, or a name like [id].go or :top.go would be read as a glob or as pathspec magic
		literal := append([]string{"GIT_LITERAL_PATHSPECS=1"}, env...)

		_, err := gitEnv(ctx, dir, literal, &paths, "add", "--pathspec-from-file=-", "--pathspec-file-nul")
		if err != nil {
			return "", err
		}
	}

	return gitEnv(ctx, dir, env, nil, "write-tree")
}

func copyIndex(ctx context.Context, dir string, to *os.File) error {
	defer to.Close()

	path, err := Exec(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}

	from, err := os.Open(path)
	if err != nil {
		return err
	}

	defer from.Close()

	_, err = io.Copy(to, from)

	return err
}

// readable reports an untracked file a review reads whole: a regular text
// file no larger than SnapshotMaxFile.
func readable(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > SnapshotMaxFile {
		return false
	}

	f, err := os.Open(path)
	if err != nil {
		return false
	}

	defer f.Close()

	// git calls a file binary by a NUL in its first 8000 bytes
	head := make([]byte, 8000)
	n, _ := io.ReadFull(f, head)

	return !bytes.Contains(head[:n], []byte{0})
}

// gitEnv runs git with extra environment and an optional stdin, which Exec
// has no room for; a snapshot's calls are local, so they need none of
// Exec's network care.
func gitEnv(ctx context.Context, dir string, env []string, stdin io.Reader, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = stdin

	var stderr strings.Builder

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("git %s: %s", args[0], msg)
		}

		return "", errors.Join(fmt.Errorf("git %s", args[0]), err)
	}

	return strings.TrimSpace(string(out)), nil
}
