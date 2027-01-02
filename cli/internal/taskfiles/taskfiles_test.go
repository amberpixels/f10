package taskfiles_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

func write(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// notTaskFiles are the folders of the storage root that hold no file about
// one task to list on its page.
var notTaskFiles = map[string]string{
	"audits":       "about the project",
	"explains":     "listed on their own, through records",
	"images":       "copies of what the tracker holds",
	"lore":         "entries, not documents",
	"tasks":        "the tracker's own store",
	"transient":    "the tasks themselves",
	"instructions": "the project's settings",
	"driver":       "the tracker's driver",
	"state":        "f10's own bookkeeping",
}

// Every folder the storage root names is a kind's or is known to hold no task
// files, so a new kind cannot be left out of the lists.
func TestEveryStorageFolderIsKnown(t *testing.T) {
	t.Parallel()

	root := storage.InRepo(t.TempDir())
	known := map[string]bool{}

	for dir := range notTaskFiles {
		known[dir] = true
	}

	for _, k := range taskfiles.All() {
		known[k.Dir] = true
	}

	paths := map[string]string{}
	for _, dir := range root.TaskFileDirs() {
		paths["TaskFileDirs "+dir] = dir
	}

	v := reflect.ValueOf(root)
	for i := range v.NumMethod() {
		m, name := v.Method(i), v.Type().Method(i).Name
		if m.Type().NumOut() != 1 || m.Type().Out(0).Kind() != reflect.String {
			continue
		}

		in := make([]reflect.Value, m.Type().NumIn())
		for n := range in {
			if m.Type().In(n).Kind() != reflect.String {
				t.Fatalf("Root.%s takes a %s: teach this test to call it", name, m.Type().In(n))
			}

			in[n] = reflect.ValueOf("FT-9")
		}

		paths["Root."+name] = m.Call(in)[0].String()
	}

	if len(paths) < 20 {
		t.Fatalf("only %d paths were read off the storage root", len(paths))
	}

	for from, path := range paths {
		rel, err := filepath.Rel(root.Path(), path)
		if path == "" || err != nil || rel == "." {
			continue
		}

		dir, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		if !known[dir] {
			t.Errorf("%s is in %s/, which no kind in taskfiles.All names: add its kind there, "+
				"or name the folder in notTaskFiles with why it holds no task files", from, dir)
		}
	}
}

func names(files []*taskfiles.File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Kind+":"+f.Name)
	}

	return out
}

// A finished spike's report is found beside the archived plans, and is not
// taken for a plan.
func TestAFinishedSpikeKeepsItsReport(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	write(t, filepath.Join(root.Archive(), "FT-9.md"), "# plan")
	write(t, filepath.Join(root.Archive(), "FT-9.spike.md"), "# answer")

	got := names(taskfiles.All().List(root, "FT-9"))
	if want := []string{"plan:archive/FT-9", "spike:archive/FT-9.spike"}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
}

func TestNotes(t *testing.T) {
	t.Parallel()

	prior := "task: FT-9\nround: 2\nverdict: clean\n\n## Prior round\n\n### 1.1 A slip - fixed\nwhere: a.go:1\n\n## Findings\n"

	for _, c := range []struct{ kind, body, want string }{
		{"brief", "reproduction: full\nconfidence: likely\n", "Cause likely"},
		{"brief", "reproduction: not a bug\n", "Not a bug"},
		{"brief", "reproduction: full\n", ""},
		{"brief", "no header", ""},
		{"verdict", "subject: task FT-9\nverdict: stop\n", "Stop"},
		{"verdict", "subject: task FT-9\nverdict: maybe\n", ""},
		{"findings", prior, "Clean"},
		{"findings", "task: FT-9\nround: 1\nverdict: findings\n\n## Findings\n\n### 1.1 A\nverdict: fix\n\n### 1.2 B\n", "2 found, 1 fixed"},
	} {
		root := storage.Root(t.TempDir())
		path := map[string]string{
			"brief": root.DebugBrief("FT-9"), "verdict": filepath.Join(root.Verdicts("FT-9"), "1.md"),
			"findings": filepath.Join(root.Reviews("FT-9"), "2.md"),
		}[c.kind]
		write(t, path, c.body)

		files := taskfiles.All().List(root, "FT-9")
		if len(files) != 1 || files[0].Facts().Note != c.want {
			t.Errorf("%s %q: %v, want one file with the note %q", c.kind, c.body, files, c.want)
		}

		// a verdict that does not parse is still headed by what it judged
		if c.kind == "verdict" && files[0].Title != "task FT-9" {
			t.Errorf("title = %q, want its subject", files[0].Title)
		}
	}
}

// The title, the note and a view's facts come from one read of the file.
func TestAFileIsReadOnce(t *testing.T) {
	t.Parallel()

	root, reads := storage.Root(t.TempDir()), 0
	write(t, root.Plan("FT-9"), "# plan")

	f := taskfiles.Registry{{
		Word: "plan", Titled: true,
		Find: func(root *taskfiles.Folders, task string) []*taskfiles.File {
			return []*taskfiles.File{{Name: task, Path: root.Plan(task)}}
		},
		Read: func(text, _ string) taskfiles.Facts {
			reads++

			return taskfiles.Facts{Subject: text}
		},
	}}.List(root, "FT-9")[0]

	first, second := f.Facts(), f.Facts()
	if first.Subject != "# plan" || second.Subject != "# plan" || f.Title != "# plan" || reads != 1 {
		t.Errorf("%d reads, facts %+v and %+v, title %q", reads, first, second, f.Title)
	}
}

// A link is not followed, so a listing never reaches outside the root.
func TestALinkIsNotListed(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	secret := filepath.Join(t.TempDir(), "secret.md")

	write(t, secret, "outside")
	write(t, root.Plan("FT-8"), "")

	if err := os.Symlink(secret, root.Plan("FT-9")); err != nil {
		t.Fatal(err)
	}

	if got := taskfiles.All().List(root, "FT-9"); len(got) != 0 {
		t.Errorf("listed %v", names(got))
	}
}

// Current leaves out what a finished PR left: archived files, and a verdict
// and a demo finish keeps in place, once they are older than its end.
func TestCurrentIsTheOpenPRs(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	verdict, demo := filepath.Join(root.Verdicts("FT-9"), "1.md"), filepath.Join(root.Demo("FT-9"), storage.DemoHTML)

	write(t, root.Plan("FT-9"), "# plan")
	write(t, filepath.Join(storage.ArchiveOf(root.Handoffs()), "FT-9.md"), "old")
	write(t, verdict, "verdict: proceed\n")
	write(t, demo, "<p>")
	write(t, filepath.Join(root.Demo("FT-9"), "a.png"), "png")

	current := func() []string {
		var out []string
		for word := range taskfiles.All().Current(root, "FT-9") {
			out = append(out, word)
		}

		slices.Sort(out)

		return out
	}

	if got, want := current(), []string{"demo", "plan", "verdict"}; !slices.Equal(got, want) {
		t.Errorf("before any PR ended = %v, want %v", got, want)
	}

	end := time.Now().Add(-time.Hour)

	series := filepath.Join(storage.ArchiveOf(root.Reviews("")), "FT-9.1")
	write(t, filepath.Join(series, "1.md"), "findings")

	if err := (archive.SeriesEnd{PR: 3, Head: "abc", At: end}).Write(series); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{verdict, demo} {
		if err := os.Chtimes(p, end.Add(-time.Hour), end.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	if got, want := current(), []string{"plan"}; !slices.Equal(got, want) {
		t.Errorf("on a follow-up = %v, want %v", got, want)
	}
}
