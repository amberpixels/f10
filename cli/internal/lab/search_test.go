package lab

import (
	"context"
	"io/fs"
	"strings"
	"testing"
)

// memRun is a run held in memory: its after tree, and the paths deleted.
type memRun struct {
	after   map[string]string
	deleted []string
}

func (m memRun) Info() RunInfo { return RunInfo{ID: "mem"} }

func (m memRun) Files(context.Context) ([]File, error) {
	files := []File{}
	for p := range m.after {
		files = append(files, File{Path: p, Status: Modified})
	}

	for _, p := range m.deleted {
		files = append(files, File{Path: p, Status: Deleted})
	}

	return files, nil
}

func (m memRun) Content(_ context.Context, side Side, p string) ([]byte, error) {
	body, ok := m.after[p]
	if side != After || !ok {
		return nil, fs.ErrNotExist
	}

	return []byte(body), nil
}

func (memRun) Transcript(context.Context) ([]Event, error) { return nil, nil }
func (memRun) Inputs(context.Context) ([]Input, error)     { return nil, nil }
func (memRun) Diff(context.Context) ([]byte, error)        { return nil, nil }

func TestSearch(t *testing.T) {
	t.Parallel()

	run := memRun{
		after: map[string]string{
			"a.go":    "package a\n\nfunc Needle() {}\n",
			"b.txt":   "NEEDLE here\r\nand needle there\n",
			"bin.dat": "needle\x00binary",
			"long.md": strings.Repeat("é", 400) + "needle",
		},
		deleted: []string{"gone.go"},
	}

	got, err := Search(t.Context(), run, "needle", 10)
	if err != nil {
		t.Fatal(err)
	}

	lines := map[string][]int{}
	for _, m := range got.Matches {
		lines[m.Path] = append(lines[m.Path], m.Line)

		if strings.HasSuffix(m.Text, "\r") || len(m.Text) > searchMaxLine+len("…") {
			t.Errorf("%s:%d text %q not trimmed", m.Path, m.Line, m.Text)
		}
	}

	if len(lines["a.go"]) != 1 || lines["a.go"][0] != 3 || len(lines["b.txt"]) != 2 ||
		len(lines["long.md"]) != 1 || lines["bin.dat"] != nil || got.Truncated {
		t.Errorf("matches = %+v", got)
	}

	capped, err := Search(t.Context(), run, "needle", 2)
	if err != nil {
		t.Fatal(err)
	}

	if len(capped.Matches) != 2 || !capped.Truncated {
		t.Errorf("capped = %+v, want 2 matches and truncated", capped)
	}
}
