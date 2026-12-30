package records

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func names(recs []Record) string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = string(r.Kind) + ":" + r.Name
	}

	return strings.Join(out, " ")
}

const oldRecord = "# merge vs rebase\n\n**Merge adds one new commit.**\n\n> Q: why?\n\nBecause.\n\n## Settled\n\n- it does\n"

// store is a storage root with a record of each shape f10 ever wrote.
func store(t *testing.T) storage.Root {
	t.Helper()

	root := storage.Root(t.TempDir())
	dir := root.Explains()

	write(t, filepath.Join(dir, "merge-vs-rebase.md"), oldRecord)
	write(t, filepath.Join(dir, "FT-1.md"), "# FT-1: Retry\n\nthe live one\n")
	write(t, filepath.Join(dir, "archive", "FT-1.md"), "# FT-1: Retry\n\nthe first one\n")
	write(t, filepath.Join(dir, "archive", "FT-1.1.md"), "# FT-1: Retry\n\nthe second one\n")

	old := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i, f := range []string{"archive/FT-1.md", "archive/FT-1.1.md", "FT-1.md", "merge-vs-rebase.md"} {
		at := old.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(f)), at, at); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := explain.Save(dir, explain.Draft{
		Meta: explain.Meta{
			Subject: "Grace period", Task: "ft-1", Mode: explain.ModePlain,
			Written: time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC),
		},
		Beats: []explain.Beat{{Text: "one"}},
	}); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(dir, "x.draft.md"), "# a draft\n")
	write(t, filepath.Join(dir, ".x.md.1.tmp"), "half a file")
	write(
		t,
		filepath.Join(root.Path(), storage.AuditsDir, "2026-11-11-1242-7b91a65.md"),
		"# Audit\n\nwindow: since v1\nbase: v1 abc\nhead: 7b91a650eb11 (main)\nreviewers: cli, docs\n\n## Verdict\n\nhead: not this\n",
	)
	write(
		t,
		filepath.Join(root.Path(), storage.AuditsDir, "2026-11-12-0900-aaaaaaa.md"),
		"head: aaaaaaa\n\n## Verdict\n",
	)

	return root
}

func TestList(t *testing.T) {
	t.Parallel()

	root := store(t)

	for _, c := range []struct {
		name   string
		filter Filter
		want   string
	}{
		{"all", Filter{}, "explain:ft-1.20261230-010203 audit:2026-11-12-0900-aaaaaaa audit:2026-11-11-1242-7b91a65 " +
			"explain:merge-vs-rebase explain:FT-1 explain:archive/FT-1.1 explain:archive/FT-1"},
		{"by task", Filter{Task: "FT-1"}, "explain:ft-1.20261230-010203 explain:FT-1 explain:archive/FT-1.1 explain:archive/FT-1"},
		{"by subject", Filter{Subject: "GRACE"}, "explain:ft-1.20261230-010203"},
		{"audits by window", Filter{Kind: Audit, Subject: "v1"}, "audit:2026-11-11-1242-7b91a65"},
		{"an audit has no task", Filter{Kind: Audit, Task: "FT-1"}, ""},
	} {
		recs, err := List(root, c.filter)
		if err != nil || names(recs) != c.want {
			t.Errorf("%s:\n got %s (%v)\nwant %s", c.name, names(recs), err, c.want)
		}
	}

	audits, _ := List(root, Filter{Kind: Audit})
	if a := audits[1]; a.Commit != "7b91a650eb11" || a.Subject != "since v1" || a.Reviewers != "cli, docs" ||
		!a.Written.Equal(time.Date(2026, 11, 11, 12, 42, 0, 0, time.Local)) {
		t.Errorf("audit read as %+v", a)
	}

	// a report with neither a window nor a title still has a row to print
	if audits[0].Subject != "2026-11-12-0900-aaaaaaa" {
		t.Errorf("subject %q, want the file's name", audits[0].Subject)
	}

	if recs, err := List(storage.Root(filepath.Join(t.TempDir(), "none")), Filter{}); err != nil || len(recs) != 0 {
		t.Errorf("no storage root = %v, %v", recs, err)
	}
}

// The live record and the first archived one share a file name, and each
// opens as itself.
func TestOpenTellsSameNamesApart(t *testing.T) {
	t.Parallel()

	root := store(t)

	for name, want := range map[string]string{
		"FT-1": "the live one", "archive/FT-1": "the first one", "archive/FT-1.1": "the second one",
	} {
		if _, text, err := Open(root, Explain, name); err != nil || !strings.Contains(text, want) {
			t.Errorf("%s = %q, %v, want %q", name, text, err, want)
		}
	}
}

func TestNothingOutsideTheFoldersOpens(t *testing.T) {
	t.Parallel()

	root := store(t)
	outside := filepath.Join(t.TempDir(), "secret.md")
	write(t, outside, "# secret\n")
	write(t, filepath.Join(root.Path(), "secret.md"), "# secret\n")
	write(t, filepath.Join(root.Path(), "explains-private", "secret.md"), "# secret\n")

	if err := os.Symlink(outside, filepath.Join(root.Explains(), "link.md")); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		"../secret", "../explains-private/secret", strings.TrimSuffix(outside, ".md"), "link", "archive/../../secret",
		"archive", "", "x.draft", "2026-11-11-1242-7b91a65",
	} {
		if _, text, err := Open(root, Explain, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q = %q, %v, want ErrNotFound", name, text, err)
		}
	}

	// a link put in place of the folder after a listing leads nowhere either
	elsewhere := storage.Root(t.TempDir())
	if err := os.Symlink(root.Explains(), elsewhere.Explains()); err != nil {
		t.Fatal(err)
	}

	if recs, err := List(elsewhere, Filter{Kind: Explain}); err == nil || len(recs) != 0 {
		t.Errorf("a linked folder listed %v, %v", recs, err)
	}
}
