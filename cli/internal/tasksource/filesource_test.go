package tasksource_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func filesTarget(t *testing.T) *target.Target {
	t.Helper()

	tg := testkit.DeclaredTracker(t, facts.TrackerFiles)
	tg.Effective.IDPrefix = "WIN"
	tg.Effective.TasksDir = tg.Layout.StorageRoot.Tasks()
	tg.Effective.TrackerStatus = map[string]string{"finished": facts.FilesClosed}

	return tg
}

func writeTask(t *testing.T, tg *target.Target, name, text string) {
	t.Helper()

	if err := os.MkdirAll(tg.Effective.TasksDir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(tg.Effective.TasksDir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTask(t *testing.T, tg *target.Target, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(tg.Effective.TasksDir, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func wref(n string) ref.Ref { return ref.Ref{ID: "WIN-" + n, Number: n} }

func TestFilesTrackerIsPicked(t *testing.T) {
	tg := filesTarget(t)
	if _, ok := tasksource.TrackerFor(tg).(tasksource.FilesSource); !ok {
		t.Fatalf("TasksFor = %T, want FilesSource", tasksource.TrackerFor(tg))
	}
}

// One file that does not parse fails only the verbs that name its task.
func TestFilesMalformedFileStaysLocal(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "001-good.md", "# Good\n")
	writeTask(t, tg, "002-bad.md", "---\nstatus: [open\n---\n# Bad\n")

	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	if rows, err := src.List(ctx, 0); err != nil || len(rows) != 1 || rows[0].ID != "WIN-1" {
		t.Errorf("list = %+v, %v; want WIN-1 alone", rows, err)
	}

	if _, _, err := src.Read(ctx, wref("1")); err != nil {
		t.Errorf("read of the good task: %v", err)
	}

	if _, _, err := src.Read(ctx, wref("2")); err == nil || !strings.Contains(err.Error(), "frontmatter") {
		t.Errorf("read of the bad task err = %v", err)
	}

	if r, _, err := src.Create(ctx, io.Discard, tasksource.NewTask{Doc: "# Next\n"}); err != nil || r.ID != "WIN-3" {
		t.Errorf("create = %+v, %v; want WIN-3", r, err)
	}
}

// A comment quoting an After: line neither stacks the task nor takes the
// line a later SetAfter writes.
func TestFilesLinksStayAboveComments(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "005-a.md", "# A\n\nBody.\n\n## Comments\n\n### then\n\nAfter: WIN-1\n")

	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	if rows, _ := src.List(ctx, 0); len(rows) != 1 || rows[0].After != "" {
		t.Errorf("rows = %+v, want no After from a comment", rows)
	}

	if err := src.SetAfter(ctx, io.Discard, wref("5"), wref("2")); err != nil {
		t.Fatal(err)
	}

	text := readTask(t, tg, "005-a.md")
	if !strings.Contains(text, "Body.\n\nAfter: WIN-2\n\n## Comments") || !strings.Contains(text, "After: WIN-1") {
		t.Errorf("after SetAfter:\n%s", text)
	}

	if rows, _ := src.List(ctx, 0); rows[0].After != "WIN-2" {
		t.Errorf("After = %q, want WIN-2", rows[0].After)
	}
}

func TestFilesReadAHandWrittenFile(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "001-first-cut.md", "# First cut\n\nDo the thing.\n")

	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	// any padding names the one file, and the id comes back unpadded
	for _, n := range []string{"1", "001", "0001"} {
		doc, k, err := src.Read(ctx, wref(n))
		if err != nil {
			t.Fatalf("read %s: %v", n, err)
		}

		if !strings.HasPrefix(doc, "# WIN-1: First cut\n\nOPEN · file://") || !strings.Contains(doc, "Do the thing.") {
			t.Errorf("read %s = %q", n, doc)
		}

		if k.ID != "WIN-1" || k.Title != "First cut" {
			t.Errorf("ref = %+v", k)
		}
	}

	info, err := src.Info(ctx, wref("1"))
	if err != nil || info.Closed || !info.Stated || info.Body != "Do the thing." {
		t.Errorf("info = %+v, %v", info, err)
	}

	if _, _, err := src.Read(ctx, wref("2")); err == nil || !strings.Contains(err.Error(), "no task WIN-2") {
		t.Errorf("missing task err = %v", err)
	}

	writeTask(t, tg, "1-dup.md", "# Dup\n")

	if _, _, err := src.Read(ctx, wref("1")); err == nil || !strings.Contains(err.Error(), "two files") {
		t.Errorf("duplicate number err = %v", err)
	}
}

func TestFilesCreateUpdateCommentAndClose(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "007-old.md", "# Old\n")

	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	r, url, err := src.Create(ctx, io.Discard, tasksource.NewTask{
		Doc:    "# Add a cache\n\nBody text.\n\nAfter: WIN-7\n",
		Props:  hostops.Props{Priority: "high", Labels: []string{"perf"}, Set: []string{"area=cli"}},
		Parent: wref("7"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// no file:// url reaches a ref, a row or a create, so linked text never carries a path
	if r.ID != "WIN-8" || url != "" {
		t.Fatalf("created %+v with url %q", r, url)
	}

	if k, _ := src.Ref(ctx, r); k.URL != "" {
		t.Errorf("ref url = %q, want none", k.URL)
	}

	if u, _ := src.URL(ctx, r); !strings.HasSuffix(u, "/008-add-a-cache.md") {
		t.Errorf("url verb = %q, want the file", u)
	}

	text := readTask(t, tg, "008-add-a-cache.md")
	for _, want := range []string{"status: open", "priority: high", "labels: [perf]", "area: cli", "created: ", "# Add a cache", "After: WIN-7", "Parent: WIN-7"} {
		if !strings.Contains(text, want) {
			t.Errorf("created file lacks %q:\n%s", want, text)
		}
	}

	if err := src.Update(
		ctx,
		io.Discard,
		r,
		hostops.Props{Status: "in-progress", Labels: []string{"perf", "cache"}},
	); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if _, err := src.Comment(ctx, io.Discard, r, "a note"); err != nil {
			t.Fatal(err)
		}
	}

	text = readTask(t, tg, "008-add-a-cache.md")
	if !strings.Contains(text, "status: in-progress") || !strings.Contains(text, "labels: [perf, cache]") ||
		strings.Count(text, "## Comments") != 1 || strings.Count(text, "a note") != 2 {
		t.Errorf("after update and comments:\n%s", text)
	}

	kids, err := src.Children(ctx, wref("7"))
	if err != nil || len(kids) != 1 || kids[0].ID != "WIN-8" || kids[0].After != "WIN-7" || kids[0].State != "open" {
		t.Errorf("children = %+v, %v", kids, err)
	}

	if parent, err := src.Parent(ctx, r); err != nil || parent != "WIN-7" {
		t.Errorf("parent = %q, %v", parent, err)
	}

	if rows, err := src.Search(ctx, "CACHE"); err != nil || len(rows) != 1 || rows[0].ID != "WIN-8" {
		t.Errorf("search = %+v, %v", rows, err)
	}

	if err := src.Update(ctx, io.Discard, r, hostops.Props{Status: facts.FilesClosed}); err != nil {
		t.Fatal(err)
	}

	if rows, _ := src.List(ctx, 0); len(rows) != 1 || rows[0].ID != "WIN-7" {
		t.Errorf("list after close = %+v, want only WIN-7", rows)
	}

	if k, _ := src.Ref(ctx, r); !k.Closed {
		t.Errorf("ref after close = %+v, want closed", k)
	}

	if err := src.Relink(ctx, io.Discard, r, "", ""); err != nil {
		t.Fatal(err)
	}

	if parent, _ := src.Parent(ctx, r); parent != "" {
		t.Errorf("parent after unlink = %q", parent)
	}
}

func TestFilesConcurrentCreatesTakeDistinctNumbers(t *testing.T) {
	tg := filesTarget(t)
	src := tasksource.NewFilesSource(tg)

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		ids = map[string]bool{}
	)

	for range 8 {
		wg.Go(func() {
			r, _, err := src.Create(context.Background(), io.Discard, tasksource.NewTask{Doc: "# Same title\n"})
			if err != nil {
				t.Error(err)

				return
			}

			mu.Lock()
			ids[r.ID] = true
			mu.Unlock()
		})
	}

	wg.Wait()

	if len(ids) != 8 {
		t.Errorf("8 creates gave %d ids: %v", len(ids), ids)
	}
}

func TestFilesUpdateRefusesABadSet(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "001-a.md", "# A\n")

	err := tasksource.NewFilesSource(tg).
		Update(context.Background(), io.Discard, wref("1"), hostops.Props{Set: []string{"novalue"}})
	if err == nil || readTask(t, tg, "001-a.md") != "# A\n" {
		t.Errorf("bad --set: err %v, file %q", err, readTask(t, tg, "001-a.md"))
	}
}

func TestFilesSetBody(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "001-a.md", "---\nstatus: open\n---\n# A\n\nOld.\n\n## Comments\n\n### then\n\nhi\n")

	src := tasksource.NewFilesSource(tg)

	b, err := src.Body(t.Context(), wref("1"))
	if err != nil || b.Text != "Old." || !b.Plain || b.Local {
		t.Fatalf("body = %+v, %v", b, err)
	}

	if err := src.SetBody(t.Context(), wref("1"), "Older.", "New."); !errors.Is(err, tasksource.ErrBodyChanged) {
		t.Errorf("over an edit: err = %v, want ErrBodyChanged", err)
	}

	if err := src.SetBody(t.Context(), wref("1"), "Old.", "New.\n"); err != nil {
		t.Fatal(err)
	}

	want := "---\nstatus: open\n---\n# A\n\nNew.\n\n## Comments\n\n### then\n\nhi\n"
	if got := readTask(t, tg, "001-a.md"); got != want {
		t.Errorf("file = %q, want %q", got, want)
	}
}

// A file states its kind in the frontmatter first, then on a Kind: line
// above the comments, and only then through its labels. Read's header, Info
// and Children answer alike, so no reader is left on the labels.
func TestFilesKindIsReadFromTheFileFirst(t *testing.T) {
	cases := map[string]struct {
		file, shown, stated string
	}{
		"the key":                {"---\nkind: bug\n---\n# T\n\nParent: WIN-1\n", "bug", "bug"},
		"the body line":          {"# T\n\nKind: feature\nParent: WIN-1\n", "feature", "feature"},
		"written before the key": {"---\nstatus: open\n---\n# T\n\nKind: Bug\nParent: WIN-1\n", "bug", "bug"},
		"the key wins": {
			"---\nkind: refactor\n---\n# T\n\nKind: bug\nParent: WIN-1\n",
			"refactor",
			"refactor",
		},
		"the key over a label": {
			"---\nkind: feature\nlabels: [bug]\n---\n# T\n\nParent: WIN-1\n",
			"feature",
			"feature",
		},
		"an unknown key": {
			"---\nkind: chore\n---\n# T\n\nKind: spike\nParent: WIN-1\n", "spike", "spike",
		},
		"an unknown line":   {"---\nlabels: [bug]\n---\n# T\n\nKind: chore\nParent: WIN-1\n", "bug", ""},
		"labels only":       {"---\nlabels: [regression]\n---\n# T\n\nParent: WIN-1\n", "bug", ""},
		"a comment's line":  {"# T\n\nParent: WIN-1\n\n## Comments\n\nKind: bug\n", "", ""},
		"nothing stated":    {"# T\n\nParent: WIN-1\n", "", ""},
		"an indented quote": {"# T\n\nParent: WIN-1\n\n  Kind: bug\n", "", ""},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tg := filesTarget(t)
			writeTask(t, tg, "001-parent.md", "# Parent\n")
			writeTask(t, tg, "002-t.md", c.file)

			src := tasksource.NewFilesSource(tg)
			ctx := context.Background()

			doc, _, err := src.Read(ctx, wref("2"))
			if err != nil {
				t.Fatal(err)
			}

			header := strings.SplitN(doc, "\n", 4)[2]
			if got := strings.Contains(header, " · kind: "+c.shown+" · "); got != (c.shown != "") ||
				(c.shown == "" && strings.Contains(header, "kind: ")) {
				t.Errorf("header = %q, want kind %q", header, c.shown)
			}

			info, err := src.Info(ctx, wref("2"))
			if err != nil || info.Kind != c.stated {
				t.Errorf("info kind = %q, %v, want %q", info.Kind, err, c.stated)
			}

			kids, err := src.Children(ctx, wref("1"))
			if err != nil || len(kids) != 1 || kids[0].Kind != c.stated {
				t.Errorf("children = %+v, %v, want kind %q", kids, err, c.stated)
			}
		})
	}
}

// Create and update write the kind and the milestone as keys, and a kind
// alone is a write. The kind's labels stay beside the key.
func TestFilesWriteKindAndMilestone(t *testing.T) {
	tg := filesTarget(t)
	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	var warn strings.Builder

	r, _, err := src.Create(ctx, &warn, tasksource.NewTask{
		Doc:   "# Fix the retry\n",
		Props: hostops.Props{Kind: "bug", Labels: []string{"bug"}, Milestone: "v2"},
	})
	if err != nil {
		t.Fatal(err)
	}

	text := readTask(t, tg, "001-fix-the-retry.md")
	for _, want := range []string{"kind: bug", "milestone: v2", "labels: [bug]"} {
		if !strings.Contains(text, want) {
			t.Errorf("created file lacks %q:\n%s", want, text)
		}
	}

	updates := []struct {
		props hostops.Props
		want  []string
	}{
		{hostops.Props{Milestone: "v3"}, []string{"kind: bug", "milestone: v3"}},
		{hostops.Props{Kind: "feature"}, []string{"kind: feature", "milestone: v3", "labels: [bug]"}},
		{hostops.Props{Kind: "spike", Milestone: "v4"}, []string{"kind: spike", "milestone: v4"}},
	}
	for _, u := range updates {
		if err := src.Update(ctx, &warn, r, u.props); err != nil {
			t.Fatal(err)
		}

		text = readTask(t, tg, "001-fix-the-retry.md")
		for _, want := range u.want {
			if !strings.Contains(text, want) {
				t.Errorf("after %+v the file lacks %q:\n%s", u.props, want, text)
			}
		}
	}

	if err := src.Update(ctx, &warn, r, hostops.Props{}); err != nil ||
		readTask(t, tg, "001-fix-the-retry.md") != text {
		t.Errorf("an empty update wrote the file: %v", err)
	}

	if warn.Len() > 0 {
		t.Errorf("warned %q, want nothing dropped", warn.String())
	}
}

// Writing the kind key drops the body's Kind: line, whichever flag wrote the
// key, so the file never states two kinds. A comment quoting one is left.
func TestFilesKindWriteDropsTheBodyLine(t *testing.T) {
	const file = "---\nstatus: open\n---\n# T\n\nKind: feature\nAfter: WIN-1\n\nBody.\n\n## Comments\n\nKind: feature\n"

	cases := map[string]struct {
		props hostops.Props
		drops bool
		key   string
	}{
		"--kind":            {hostops.Props{Kind: "bug"}, true, "kind: bug"},
		"--set kind":        {hostops.Props{Set: []string{"kind=bug"}}, true, "kind: bug"},
		"another property":  {hostops.Props{Status: "started"}, false, "status: started"},
		"a milestone alone": {hostops.Props{Milestone: "v2"}, false, "milestone: v2"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tg := filesTarget(t)
			writeTask(t, tg, "002-t.md", file)

			if err := tasksource.NewFilesSource(tg).
				Update(context.Background(), io.Discard, wref("2"), c.props); err != nil {
				t.Fatal(err)
			}

			text := readTask(t, tg, "002-t.md")
			head, comments, _ := strings.Cut(text, "## Comments")

			if got := !strings.Contains(head, "Kind: feature"); got != c.drops {
				t.Errorf("body line dropped = %v, want %v:\n%s", got, c.drops, text)
			}

			if !strings.Contains(head, c.key) || !strings.Contains(head, "After: WIN-1\n\nBody.") ||
				!strings.Contains(comments, "Kind: feature") {
				t.Errorf("file after the update:\n%s", text)
			}
		})
	}
}

// --set kind= takes what --kind takes: an unknown word, or a second kind
// beside --kind, is refused before anything is written.
func TestFilesSetKindIsRefusedLikeKind(t *testing.T) {
	const file = "---\nstatus: open\n---\n# T\n\nKind: refactor\n"

	cases := map[string]struct {
		props hostops.Props
		want  string
	}{
		"an unknown word": {hostops.Props{Set: []string{"kind=chore"}}, "a kind is one of"},
		"two kinds":       {hostops.Props{Kind: "feature", Set: []string{"kind=bug"}}, "name two kinds"},
		"beside a status": {hostops.Props{Status: "started", Set: []string{"kind=chore"}}, "nothing was written"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tg := filesTarget(t)
			writeTask(t, tg, "002-t.md", file)

			err := tasksource.NewFilesSource(tg).Update(context.Background(), io.Discard, wref("2"), c.props)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}

			if got := readTask(t, tg, "002-t.md"); got != file {
				t.Errorf("the refused update wrote the file:\n%s", got)
			}
		})
	}

	tg := filesTarget(t)
	writeTask(t, tg, "002-t.md", file)

	// the same kind twice, in any case, is one kind
	same := hostops.Props{Kind: "bug", Set: []string{"kind=Bug"}}
	if err := tasksource.NewFilesSource(tg).Update(context.Background(), io.Discard, wref("2"), same); err != nil {
		t.Fatal(err)
	}

	if got := readTask(t, tg, "002-t.md"); !strings.Contains(got, "kind: bug") || strings.Contains(got, "Kind:") {
		t.Errorf("after the update:\n%s", got)
	}
}

// A Kind: line that stood as a paragraph of its own leaves one blank line
// behind, not two.
func TestFilesKindDropLeavesNoGap(t *testing.T) {
	cases := map[string][2]string{
		"a paragraph of its own": {"# T\n\nKind: bug\n\nSome text.\n", "# T\n\nSome text.\n"},
		"beside another line":    {"# T\n\nKind: bug\nAfter: WIN-1\n\nText.\n", "# T\n\nAfter: WIN-1\n\nText.\n"},
		"the last line":          {"# T\n\nText.\n\nKind: bug\n", "# T\n\nText.\n"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tg := filesTarget(t)
			writeTask(t, tg, "002-t.md", c[0])

			err := tasksource.NewFilesSource(tg).
				Update(context.Background(), io.Discard, wref("2"), hostops.Props{Kind: "spike"})
			if err != nil {
				t.Fatal(err)
			}

			_, body, _ := strings.Cut(readTask(t, tg, "002-t.md"), "---\n# T")
			if got := "# T" + body; strings.TrimRight(got, "\n") != strings.TrimRight(c[1], "\n") {
				t.Errorf("body = %q, want %q", got, c[1])
			}
		})
	}
}
