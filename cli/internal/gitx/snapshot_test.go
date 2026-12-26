package gitx_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

func snapshotRepo(t *testing.T) gitxtest.Repo {
	t.Helper()

	r := gitxtest.Init(t, t.TempDir(), "main")
	r.Commit("2026-01-02T03:04:05Z", "a.go", "package a\n", "init")

	return r
}

func write(t *testing.T, dir, name string, content []byte) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotOfACleanTreeKeepsHead(t *testing.T) {
	t.Parallel()

	r := snapshotRepo(t)
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))

	snap, err := gitx.TakeSnapshot(t.Context(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}

	if snap.Dirty() || !strings.HasPrefix(head, snap.Head) {
		t.Errorf("got %+v on a clean tree at %s", snap, head)
	}

	if got := strings.TrimSpace(r.Git("rev-parse", gitx.KeptRefs+head)); got != head {
		t.Errorf("the kept ref reads %s, want %s", got, head)
	}
}

// The snapshot holds what a review reads, and taking it changes nothing a
// later commit would see.
func TestSnapshotOfADirtyTree(t *testing.T) {
	t.Parallel()

	r := snapshotRepo(t)
	write(t, r.Dir, "a.go", []byte("package a\n\nvar X = 1\n"))
	write(t, r.Dir, "new.go", []byte("package a\n"))
	write(t, r.Dir, "blob.bin", []byte{1, 0, 2})
	write(t, r.Dir, "big.txt", []byte(strings.Repeat("x", gitx.SnapshotMaxFile+1)))

	before := r.Git("status", "--porcelain")

	snap, err := gitx.TakeSnapshot(t.Context(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}

	if !snap.Dirty() {
		t.Fatal("a dirty tree gave no snapshot")
	}

	if got := r.Git("show", snap.Commit+":a.go"); !strings.Contains(got, "var X = 1") {
		t.Errorf("the tracked change is missing: %q", got)
	}

	files := r.Git("ls-tree", "--name-only", snap.Commit)
	if !strings.Contains(files, "new.go") || strings.Contains(files, "blob.bin") || strings.Contains(files, "big.txt") {
		t.Errorf("the snapshot holds %q, want new.go without the binary and the oversized file", files)
	}

	if got := strings.TrimSpace(r.Git("rev-parse", gitx.KeptRefs+snap.Commit)); got != snap.Commit {
		t.Errorf("the kept ref reads %s, want %s", got, snap.Commit)
	}

	if after := r.Git("status", "--porcelain"); after != before {
		t.Errorf("the tree moved:\n%s\nwas:\n%s", after, before)
	}

	again, err := gitx.TakeSnapshot(t.Context(), r.Dir)
	if err != nil || again.Commit != snap.Commit {
		t.Errorf("the same tree gave %s then %s (%v)", snap.Commit, again.Commit, err)
	}
}

// A tree that differs only by files a review leaves unread is HEAD's.
func TestSnapshotLeavesUnreadFilesOut(t *testing.T) {
	t.Parallel()

	r := snapshotRepo(t)
	write(t, r.Dir, "blob.bin", []byte{1, 0, 2})

	snap, err := gitx.TakeSnapshot(t.Context(), r.Dir)
	if err != nil || snap.Dirty() {
		t.Errorf("got %+v (%v), want HEAD kept", snap, err)
	}
}

// An untracked name is a path, never a pattern: a glob in it must not pull
// in the files a review leaves unread, and pathspec magic must not fail.
func TestSnapshotReadsNamesLiterally(t *testing.T) {
	t.Parallel()

	r := snapshotRepo(t)
	write(t, r.Dir, "[ab].txt", []byte("text\n"))
	write(t, r.Dir, ":top.txt", []byte("text\n"))
	write(t, r.Dir, "a.txt", []byte(strings.Repeat("x", gitx.SnapshotMaxFile+1)))
	write(t, r.Dir, "b.txt", []byte{1, 0, 2})

	snap, err := gitx.TakeSnapshot(t.Context(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}

	files := strings.Fields(r.Git("ls-tree", "--name-only", snap.Commit))
	if strings.Join(files, " ") != ":top.txt [ab].txt a.go" {
		t.Errorf("the snapshot holds %q", files)
	}
}
