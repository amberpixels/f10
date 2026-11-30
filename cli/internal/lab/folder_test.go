package lab

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// writeFiles writes each slash path under dir with its body.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for p, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadTranscript(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		TranscriptFile: "{\"type\":\"a\"}\nnot json\n{\"type\":\"b\"}\n",
		TimesFile:      "5\n9\n", // one short: the last line keeps 0
	})

	lines, err := ReadTranscript(dir)
	if err != nil {
		t.Fatal(err)
	}

	want := []Line{{5, `{"type":"a"}`}, {9, "not json"}, {0, `{"type":"b"}`}}
	if len(lines) != len(want) {
		t.Fatalf("lines = %v, want %v", lines, want)
	}

	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %v, want %v", i, lines[i], want[i])
		}
	}
}

func TestReadTranscriptMissing(t *testing.T) {
	t.Parallel()

	if _, err := ReadTranscript(t.TempDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestReadSet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"b.json":     `{"scenario":"b","run_dir":"b"}`,
		"a.json":     `{"scenario":"a"}`,
		"list.json":  `[1,2]`,
		"bad.json":   `{`,
		"notes.txt":  "x",
		"b/inner.md": "x",
	})

	entries, err := ReadSet(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 2 || entries[0].File != "a.json" || entries[1].File != "b.json" {
		t.Fatalf("entries = %+v, want a.json and b.json", entries)
	}

	if entries[0].RunDir != "" || entries[1].RunDir != "b" {
		t.Errorf("run dirs = %q, %q, want \"\", b", entries[0].RunDir, entries[1].RunDir)
	}

	if string(entries[1].Summary) != `{"scenario":"b","run_dir":"b"}` {
		t.Errorf("summary = %s", entries[1].Summary)
	}
}
