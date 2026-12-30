package records

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/storage"
)

const audited = "window: all\n\n## Bugs\n\n### B1 - one - verified\n- ids: a-1\n\n## Phases\n\n- **a-2** - two\n  severity: low\n"

func TestAuditsAreCounted(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	dir := filepath.Join(root.Path(), storage.AuditsDir)
	// findings past what a listing reads of an explain
	write(t, filepath.Join(dir, "long.md"), "window: long\n\n"+strings.Repeat("words\n", headSize)+audited)
	write(t, filepath.Join(dir, "huge.md"), "window: huge\n\n"+audited+strings.Repeat("words\n", MaxSize/6+1))
	write(t, filepath.Join(dir, "other.md"), "window: other\n\n## Bugs\n\nsome\n")

	recs, err := List(root, Filter{Kind: Audit})
	if err != nil || len(recs) != 3 {
		t.Fatalf("listed %v, %v", names(recs), err)
	}

	for _, r := range recs {
		if known := r.Bugs != nil && *r.Bugs == 1 && r.Findings != nil &&
			*r.Findings == 2; known != (r.Name == "long") {
			t.Errorf("%s counts bugs %v and findings %v", r.Name, r.Bugs, r.Findings)
		}
	}
}

func TestLinkTaskKeepsTheReport(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	file := filepath.Join(root.Path(), storage.AuditsDir, "old.md")
	write(t, file, audited)

	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}

	if path, err := LinkTask(root, "old", "AB-1", []string{"B1", "a-2"}); err != nil || path != file {
		t.Fatalf("LinkTask = %s, %v", path, err)
	}

	rec, text, err := Open(root, Audit, "old")
	if err != nil || text != audited+"\n## Tasks\n\n- AB-1: B1, a-2\n" {
		t.Errorf("the report is now %q, %v", text, err)
	}

	if !rec.Written.Equal(at) {
		t.Errorf("dated %v, want the time it was written", rec.Written)
	}

	if _, err := LinkTask(root, "old", "AB-1", []string{"zz-1"}); err == nil {
		t.Error("a finding the report lacks was tied")
	}

	if _, err := LinkTask(root, "../old", "AB-1", []string{"B1"}); err == nil {
		t.Error("a name outside the folder was opened")
	}
}
