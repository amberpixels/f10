package lab

import (
	"context"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

// gitChange is a repo whose branch adds, edits, deletes and links files
// past the fork point, with an ignored file and an unchanged one.
func gitChange(t *testing.T) (gitxtest.Repo, string) {
	t.Helper()

	r := gitxtest.Init(t, t.TempDir(), "main")
	writeFiles(t, r.Dir, map[string]string{
		".gitignore": "build/\n",
		"same.txt":   "same\n",
		"edited.txt": "one\n",
		"gone.txt":   "x\n",
	})
	r.Git("add", "-A")
	r.Git("commit", "-m", "base")
	fork := strings.TrimSpace(r.Git("rev-parse", "HEAD"))

	r.Git("checkout", "-b", "feature")
	writeFiles(t, r.Dir, map[string]string{"edited.txt": "two\n", "new/added.txt": "n\n", "build/out.bin": "o"})

	if err := os.Symlink("same.txt", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}

	r.Git("rm", "-q", "gone.txt")
	r.Git("add", "-A")
	r.Git("commit", "-m", "work")

	return r, fork
}

func statuses(t *testing.T, run Run) map[string]File {
	t.Helper()

	files, err := run.Files(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.IsSortedFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) }) {
		t.Errorf("files not sorted: %v", files)
	}

	byPath := map[string]File{}
	for _, f := range files {
		byPath[f.Path] = f
	}

	return byPath
}

func openChange(t *testing.T, c GitChange) Run {
	t.Helper()

	c.Info = RunInfo{ID: "FT-1"}

	run, err := GitSource(c).Open(t.Context(), "FT-1")
	if err != nil {
		t.Fatal(err)
	}

	return run
}

// Commit against commit: every status, a link, and the ignored file absent.
func TestGitRunCommits(t *testing.T) {
	t.Parallel()

	r, fork := gitChange(t)
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	run := openChange(t, GitChange{Repo: r.Dir, Before: fork, After: Tree{Commit: head}})

	got := statuses(t, run)
	want := map[string]File{
		".gitignore":    {Path: ".gitignore", Status: Unchanged},
		"same.txt":      {Path: "same.txt", Status: Unchanged},
		"edited.txt":    {Path: "edited.txt", Status: Modified},
		"gone.txt":      {Path: "gone.txt", Status: Deleted},
		"new/added.txt": {Path: "new/added.txt", Status: Added},
		"link":          {Path: "link", Status: Added, Link: true},
	}

	if len(got) != len(want) {
		t.Errorf("files = %v, want %v", got, want)
	}

	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s = %+v, want %+v", p, got[p], w)
		}
	}

	// the blob keeps its last newline, as the worktree side does
	for side, body := range map[Side]string{Before: "one\n", After: "two\n"} {
		b, err := run.Content(t.Context(), side, "edited.txt")
		if err != nil || string(b) != body {
			t.Errorf("%s edited.txt = %q, %v; want %q", side, b, err, body)
		}
	}

	if b, err := run.Content(t.Context(), After, "link"); err != nil || string(b) != "same.txt" {
		t.Errorf("link = %q, %v; want its target", b, err)
	}

	if _, err := run.Content(t.Context(), Before, "new/added.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("before new/added.txt = %v, want ErrNotExist", err)
	}
}

// Commit against a worktree: uncommitted, untracked and deleted work shows,
// ignored files do not, and a path out of the tree fails.
func TestGitRunWorktree(t *testing.T) {
	t.Parallel()

	r, fork := gitChange(t)
	writeFiles(t, r.Dir, map[string]string{"same.txt": "changed on disk\n", "untracked.txt": "u\n"})

	if err := os.Remove(filepath.Join(r.Dir, "edited.txt")); err != nil {
		t.Fatal(err)
	}

	run := openChange(t, GitChange{Repo: r.Dir, Before: fork, After: Tree{Dir: r.Dir}})
	got := statuses(t, run)

	for p, s := range map[string]Status{
		"same.txt":      Modified,
		"untracked.txt": Added,
		"edited.txt":    Deleted,
		"new/added.txt": Added,
		".gitignore":    Unchanged,
	} {
		if got[p].Status != s {
			t.Errorf("%s = %q, want %q", p, got[p].Status, s)
		}
	}

	if _, ok := got["build/out.bin"]; ok {
		t.Error("an ignored file is listed")
	}

	if !got["link"].Link {
		t.Error("the worktree's link is not marked")
	}

	if b, err := run.Content(t.Context(), After, "same.txt"); err != nil || string(b) != "changed on disk\n" {
		t.Errorf("after same.txt = %q, %v", b, err)
	}

	for _, p := range []string{"../outside", ".git/config"} {
		if _, err := run.Content(t.Context(), After, p); err == nil {
			t.Errorf("%s read, want refused", p)
		}
	}

	src := GitSource(GitChange{Info: RunInfo{ID: "FT-1"}})
	if _, err := src.Open(t.Context(), "FT-2"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open(other) = %v, want ErrNotExist", err)
	}
}

// A commit's search is one git grep, case-insensitive and literal, with
// links left out and the limit kept.
func TestGitRunSearch(t *testing.T) {
	t.Parallel()

	r, fork := gitChange(t)
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	run := openChange(t, GitChange{Repo: r.Dir, Before: fork, After: Tree{Commit: head}})

	s, ok := run.(interface {
		Search(ctx context.Context, q string, limit int) (Matches, error)
	})
	if !ok {
		t.Fatal("a git run does not search on its own")
	}

	found, err := s.Search(t.Context(), "SAME", 10)
	if err != nil || len(found.Matches) != 1 || found.Matches[0] != (Match{Path: "same.txt", Line: 1, Text: "same"}) {
		t.Errorf("search = %+v, %v; want same.txt:1 alone, the link left out", found, err)
	}

	found, err = s.Search(t.Context(), "same", 0)
	if err != nil || len(found.Matches) != 0 || !found.Truncated {
		t.Errorf("limited search = %+v, %v; want none kept, truncated", found, err)
	}

	found, err = s.Search(t.Context(), "nowhere", 10)
	if err != nil || len(found.Matches) != 0 {
		t.Errorf("no match = %+v, %v", found, err)
	}
}

// A worktree's file list follows the disk while lab serves it, because its
// agent may still be adding and deleting files.
func TestWorktreeFilesStayLive(t *testing.T) {
	t.Parallel()

	r, fork := gitChange(t)
	srv := httptest.NewServer(Handler(GitSource(GitChange{
		Repo: r.Dir, Before: fork, After: Tree{Dir: r.Dir}, Info: RunInfo{ID: "FT-1"},
	})))
	t.Cleanup(srv.Close)

	if _, _, body := get(t, srv, "/api/runs/FT-1/files"); strings.Contains(body, "later.txt") {
		t.Fatal("later.txt listed before it exists")
	}

	writeFiles(t, r.Dir, map[string]string{"later.txt": "l\n"})

	if _, _, body := get(t, srv, "/api/runs/FT-1/files"); !strings.Contains(body, `"later.txt"`) {
		t.Errorf("files after a new file = %s, want later.txt listed", body)
	}
}
