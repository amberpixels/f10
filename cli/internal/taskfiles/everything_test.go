package taskfiles_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

func keyed(files []*taskfiles.File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Key+" "+f.Kind+":"+f.Name)
	}

	slices.Sort(out)

	return out
}

func TestEverythingListsEachFileOnce(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	for _, p := range []string{
		root.Plan("FT-1"), root.DebugBrief("the-page-hangs"), root.Spike("FT-3"),
		filepath.Join(root.Archive(), "FT-1.md"), filepath.Join(root.Archive(), "FT-1.2.md"),
		filepath.Join(root.Archive(), "FT-2.spike.md"), filepath.Join(root.Archive(), "FT-2.spike.2.md"),
		filepath.Join(root.Plans(), "FT-7.5.md"),
		filepath.Join(root.Verdicts("FT-4"), "1.md"), filepath.Join(root.Reviews("main"), "1.md"),
		filepath.Join(storage.ArchiveOf(root.Reviews("")), "FT-1.1", "2.md"),
		filepath.Join(root.Handoffs(), "FT-5.md"),
		filepath.Join(root.Demo("FT-6"), storage.DemoHTML), filepath.Join(root.Demo("FT-6"), "a.png"),
		filepath.Join(root.Spikes(), "notes.py"), filepath.Join(root.Plans(), "two words.md"),
	} {
		write(t, p, "text")
	}

	write(t, filepath.Join(root.Demo("FT-6"), storage.DemoURL), "https://example.com/demo")
	write(t, filepath.Join(root.Demo("FT-8"), storage.DemoURL), "https://example.com/demo")

	secret := t.TempDir()
	write(t, filepath.Join(secret, "1.md"), "outside")

	if err := os.Symlink(secret, root.Verdicts("FT-9")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(secret, "1.md"), root.Plan("FT-9")); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"FT-1 findings:FT-1.1/2", "FT-1 plan:FT-1", "FT-1 plan:archive/FT-1", "FT-1 plan:archive/FT-1.2",
		"FT-2 spike:archive/FT-2.spike", "FT-2 spike:archive/FT-2.spike.2", "FT-3 spike:FT-3",
		"FT-4 verdict:1", "FT-5 handoff:FT-5", "FT-6 demo:report.html", "FT-7.5 plan:FT-7.5", "FT-8 demo:report.url",
		"main findings:1", "the-page-hangs brief:the-page-hangs",
	}

	if got := keyed(taskfiles.All().Everything(root)); !slices.Equal(got, want) {
		t.Errorf("listed\n%v\nwant\n%v", got, want)
	}

	if got := taskfiles.All().Everything(storage.Root(filepath.Join(t.TempDir(), "none"))); len(got) != 0 {
		t.Errorf("a root that is not there gave %v", keyed(got))
	}
}

// A file nobody may read is listed all the same, so no text was read.
func TestEverythingReadsNoText(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	paths := []string{
		root.Plan("FT-1"), root.DebugBrief("FT-1"), filepath.Join(root.Verdicts("FT-1"), "1.md"),
		filepath.Join(root.Reviews("FT-1"), "1.md"), filepath.Join(root.Handoffs(), "FT-1.md"),
		filepath.Join(root.Demo("FT-1"), storage.DemoHTML),
	}

	kinds, read := taskfiles.All(), 0
	for i := range kinds {
		kinds[i].Read = func(string, string) taskfiles.Facts { read++; return taskfiles.Facts{} }
	}

	for _, p := range paths {
		write(t, p, "subject: a title\nverdict: proceed\n")

		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
	}

	if got := kinds.Everything(root); len(got) != len(paths) || read != 0 {
		t.Errorf("listed %v with %d reads, want %d files and none", keyed(got), read, len(paths))
	}
}

// An id typed in another case finds the same files, archived ones too.
func TestAnIdIsFoundInAnyCase(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	write(t, root.Plan("FT-1"), "")
	write(t, filepath.Join(root.Archive(), "FT-1.md"), "")
	write(t, filepath.Join(root.Reviews("FT-1"), "1.md"), "")

	want := names(taskfiles.All().List(root, "FT-1"))
	if got := names(taskfiles.All().List(root, "ft-1")); len(want) != 3 || !slices.Equal(got, want) {
		t.Errorf("ft-1 lists %v, want %v", got, want)
	}
}

func TestANewKindIsListedByItself(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	write(t, filepath.Join(root.Path(), "sketches", "FT-1.md"), "")

	kinds := append(taskfiles.All(), taskfiles.Kind{
		Word: "sketch", Dir: "sketches", Name: "Sketch",
		Find: func(in *taskfiles.Folders, task string) []*taskfiles.File {
			return []*taskfiles.File{{Name: task, Path: filepath.Join(in.Path(), "sketches", task+".md")}}
		},
	})

	if got := kinds.Everything(root); len(got) != 1 || got[0].Label != "Sketch" || got[0].Key != "FT-1" {
		t.Errorf("listed %v", keyed(got))
	}
}

func BenchmarkEverything(b *testing.B) {
	root := storage.Root(b.TempDir())
	put := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}

		if err := os.WriteFile(p, []byte("text"), 0o644); err != nil {
			b.Fatal(err)
		}
	}

	for i := range 300 {
		id := fmt.Sprintf("FT-%d", i+1)
		put(filepath.Join(root.Archive(), id+".md"))
		put(filepath.Join(storage.ArchiveOf(root.Handoffs()), id+".md"))
		put(filepath.Join(root.Verdicts(id), "1.md"))
		put(filepath.Join(storage.ArchiveOf(root.Reviews("")), id+".1", "1.md"))
	}

	for b.Loop() {
		if got := len(taskfiles.All().Everything(root)); got != 1200 {
			b.Fatal(got)
		}
	}
}
