package auditmap

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func TestParseWindow(t *testing.T) {
	for raw, want := range map[string]Window{
		"":                 {},
		"  ":               {},
		"all":              {All: true},
		"since v1.2.0":     {Since: "v1.2.0"},
		"since 2026-12-01": {Since: "2026-12-01"},
		"since HEAD~3":     {Since: "HEAD~3"},
	} {
		got, err := ParseWindow(raw)
		if err != nil || got != want {
			t.Errorf("ParseWindow(%q) = %+v, %v; want %+v", raw, got, err, want)
		}

		if again, err := ParseWindow(got.String()); err != nil || again != got {
			t.Errorf("%q does not read back: %+v, %v", got.String(), again, err)
		}
	}

	// nothing a shell or git reads as more than a name gets to the agent
	for _, raw := range []string{
		"since", "since --all", "since x && /f10:ship", "since x;y", "since $(id)", "since `id`",
		"since a b", "all --driven", "v1.2.0", "since x\n/f10:ship",
	} {
		if got, err := ParseWindow(raw); err == nil {
			t.Errorf("ParseWindow(%q) = %+v, want it refused", raw, got)
		}
	}
}

func TestSettle(t *testing.T) {
	r := gitxtest.Init(t, t.TempDir(), "main")
	r.Identity("a@b.c", "A")
	r.Commit("2026-01-01T12:00:00Z", "a", "1", "one")
	r.Git("tag", "v1")
	r.Commit("2026-01-02T12:00:00Z", "a", "2", "two")
	two := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	r.Commit("2026-01-05T12:00:00Z", "a", "3", "three")
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	v1 := strings.TrimSpace(r.Git("rev-parse", "v1"))

	root := storage.InRepo(t.TempDir())
	dir := strings.TrimSpace(r.Git("rev-parse", "--show-toplevel"))
	src := Source{Dir: dir}

	settle := func(w Window) Span {
		t.Helper()

		s, err := Settle(t.Context(), src, root, w)
		if err != nil {
			t.Fatalf("%+v: %v", w, err)
		}

		if s.Head != head {
			t.Errorf("%+v: head = %s, want %s", w, s.Head, head)
		}

		return s
	}

	audit := func(name, head string) {
		t.Helper()

		at := filepath.Join(root.Path(), storage.AuditsDir)
		if err := os.MkdirAll(at, 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(
			filepath.Join(at, name+".md"),
			[]byte("window: all\nhead: "+head+"\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}

	if s := settle(Window{}); s.From != FromTag || s.Start != "v1" || s.Base != v1 || s.Commits != 2 {
		t.Errorf("no audit yet: %+v, want the last tag", s)
	}

	if s := settle(Window{All: true}); s.Range != "all" || s.Base != "" || s.Commits != 3 {
		t.Errorf("all: %+v", s)
	}

	if s := settle(Window{Since: "HEAD~1"}); s.Base != two || s.Range != two+".."+head || s.Commits != 1 {
		t.Errorf("a ref: %+v", s)
	}

	if s := settle(Window{Since: "2026-01-04"}); s.From != FromDate || s.Base != two {
		t.Errorf("a date: %+v", s)
	}

	if s := settle(Window{Since: "2020-01-01"}); s.Range != "all" {
		t.Errorf("a date before the first commit: %+v, want all", s)
	}

	if _, err := Settle(t.Context(), src, root, Window{Since: "nope"}); err == nil ||
		!strings.Contains(err.Error(), "nope names no commit") {
		t.Errorf("an unknown ref: %v", err)
	}

	audit("2026-01-03-1000-aaaaaaa", two)

	if s := settle(Window{}); s.From != FromAudit || s.Base != two || s.Note != "" {
		t.Errorf("after an audit: %+v", s)
	}

	// audited on a branch that a squash later merged
	r.Git("checkout", "-q", "-b", "side", two)
	r.Commit("2026-01-03T12:00:00Z", "b", "1", "side")
	side := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	r.Git("checkout", "-q", "main")
	audit("2026-01-04-1000-bbbbbbb", side)

	if s := settle(Window{}); s.Base != two || s.Note == "" {
		t.Errorf("an audit off the branch: %+v, want the merge base and a note", s)
	}

	audit("2026-01-06-1000-ccccccc", strings.Repeat("c", 40))

	if s := settle(Window{}); s.From != FromTag || s.Note == "" {
		t.Errorf("an audit whose commit is gone: %+v, want the tag and a note", s)
	}

	audit("2026-01-07-1000-ddddddd", head)

	if s := settle(Window{}); s.Commits != 0 || s.Range != head+".."+head {
		t.Errorf("nothing since: %+v", s)
	}

	r.Git("tag", "-d", "v1")

	if _, err := Settle(t.Context(), src, storage.InRepo(t.TempDir()), Window{}); !errors.Is(err, ErrNoStart) {
		t.Errorf("neither audit nor tag: %v", err)
	}
}

// The page previews the commit an audit will start at, which the main
// checkout may not have checked out.
func TestAMapEndsAtItsHead(t *testing.T) {
	r := gitxtest.Init(t, t.TempDir(), "main")
	r.Identity("a@b.c", "A")
	r.Commit("2026-01-01T12:00:00Z", "a", "1", "one")
	first := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	r.Commit("2026-01-02T12:00:00Z", "a", "2", "two")

	dir := strings.TrimSpace(r.Git("rev-parse", "--show-toplevel"))

	got, err := Commits(t.Context(), dir, "FT", "all", first)
	if err != nil || len(got) != 1 || got[0].SHA != first {
		t.Errorf("commits up to the first = %+v, %v", got, err)
	}
}
