package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "run.state")

	if Exists(path) {
		t.Fatal("Exists before the write")
	}

	for _, body := range []string{"first\n", "second\n"} {
		if err := WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("read %q, %v; want %q", got, err, body)
		}
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v; want 0600", info.Mode().Perm(), err)
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want the file alone", len(entries))
	}
}

func TestWriteFileMissingDir(t *testing.T) {
	t.Parallel()

	if err := WriteFile(filepath.Join(t.TempDir(), "no", "such"), nil, 0o600); err == nil {
		t.Error("a missing directory wrote")
	}
}

func TestIsFileIsDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	file := filepath.Join(dir, "f")

	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if !IsFile(file) || IsDir(file) || IsFile(dir) || !IsDir(dir) {
		t.Errorf("IsFile/IsDir disagree with a file and a dir")
	}

	if missing := filepath.Join(dir, "none"); IsFile(missing) || IsDir(missing) {
		t.Errorf("a missing path reads as present")
	}
}

// Of many writers of one name exactly one wins, and its file stays as written.
func TestCreateFileNeverReplaces(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "a.md")
	errs := make(chan error, 8)

	for range cap(errs) {
		go func() { errs <- CreateFile(path, []byte("mine"), 0o600) }()
	}

	won := 0

	for range cap(errs) {
		switch err := <-errs; {
		case err == nil:
			won++
		case !errors.Is(err, fs.ErrExist):
			t.Errorf("a taken name = %v, want fs.ErrExist", err)
		}
	}

	if won != 1 {
		t.Errorf("%d writers created the file, want 1", won)
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("directory holds %d entries, want the file alone", len(entries))
	}
}
