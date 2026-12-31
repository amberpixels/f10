package settings_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

const written = `---
# who may know
visibility: stealth   # nobody
tracker:
  kind: github
  title: "{id}: {title}"

flows:
  # the usual way
  default: plan implement pr
  local: [implement, commit]
ceiling: { finish: off }
---
# demo

watch: this line is text, not a setting
`

// A bench is a project and a user's directory a change can write to.
type bench struct {
	t         *testing.T
	repo      testkit.GitRepo
	project   string // its project.md
	user, dir string
	ctx       context.Context //nolint:containedctx // a test's own
}

func newBench(t *testing.T, body string) *bench {
	t.Helper()

	// git answers with real paths, and a temp dir may be under a link
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	b := &bench{t: t, user: t.TempDir(), dir: filepath.Join(root, "demo"), ctx: t.Context()}
	t.Setenv(storage.UserDirEnv, b.user)

	b.repo = testkit.InitRepo(t, b.dir, "main")
	b.repo.Git("commit", "-q", "--allow-empty", "-m", "first")
	b.project = filepath.Join(b.dir, ".f10", "instructions", "project.md")

	if body != "" {
		b.put(b.project, body)
	}

	return b
}

func (b *bench) put(path, body string) {
	b.t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		b.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) read(path string) string {
	b.t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		b.t.Fatal(err)
	}

	return string(data)
}

func (b *bench) apply(c settings.Change) (settings.Changed, error) {
	return settings.Apply(b.ctx, b.dir, c)
}

func (b *bench) must(c settings.Change) settings.Changed {
	b.t.Helper()

	out, err := b.apply(c)
	if err != nil {
		b.t.Fatalf("%+v: %v", c, err)
	}

	return out
}

// refused checks the error and that the file is as it was.
func (b *bench) refused(c settings.Change, path, want string) {
	b.t.Helper()

	before, _ := os.ReadFile(path)
	_, err := b.apply(c)
	after, _ := os.ReadFile(path)

	if err == nil || !strings.Contains(err.Error(), want) {
		b.t.Errorf("%+v: %v, want %q", c, err, want)
	}

	if !bytes.Equal(before, after) {
		b.t.Errorf("%+v was refused and changed the file:\n%s", c, after)
	}
}

func TestSetChangeAndUnset(t *testing.T) {
	b := newBench(t, written)

	out := b.must(settings.Change{Name: "merge_method", Value: "rebase"})
	want := strings.Replace(
		written,
		"ceiling: { finish: off }\n",
		"ceiling: { finish: off }\nmerge_method: rebase\n",
		1,
	)

	if b.read(b.project) != want || !out.Written || out.Old != "" || out.New != "rebase" || out.File != b.project {
		t.Fatalf("set: %+v\n%s", out, b.read(b.project))
	}

	out = b.must(settings.Change{Name: "merge_method", Value: "squash"})
	if b.read(b.project) != strings.Replace(want, "rebase", "squash", 1) || out.Old != "rebase" ||
		out.Now.Text != "squash" {
		t.Fatalf("change: %+v\n%s", out, b.read(b.project))
	}

	if out = b.must(settings.Change{Name: "merge_method", Value: "squash"}); out.Written {
		t.Errorf("the same value was written again: %+v", out)
	}

	out = b.must(settings.Change{Name: "merge_method", Unset: true})
	if b.read(b.project) != written || out.Old != "squash" || out.Now.Text != "" || out.Now.Note == "" {
		t.Fatalf("unset: %+v\n%s", out, b.read(b.project))
	}

	b.must(settings.Change{Name: "flows.local", Value: "implement cleanup commit"})

	if got := b.read(b.project); !strings.Contains(got, "  local: [implement, cleanup, commit]\n") {
		t.Errorf("a flow kept as a list: %s", got)
	}

	if fi, err := os.Stat(b.project); err != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, %v", fi.Mode(), err)
	}
}

func TestRefusedChanges(t *testing.T) {
	b := newBench(t, written)

	for _, c := range []struct{ name, value, want string }{
		{"merge_method", "octopus", `"octopus" is not one of squash, merge, rebase`},
		{"flow_by_area.docs", "nosuch", "names no flow"},
		{"pace", "nosuch", `no pace "nosuch"`},
		{"agents.nosuch", "opus", "no flow has a nosuch entry"},
		{"tracker.dir", "tasks", "only a files tracker"},
		{"edition", "acme", "changed by hand"},
		{"layering", "extends", "only a worktree's own"},
	} {
		b.refused(settings.Change{Name: c.name, Value: c.value}, b.project, c.want)
	}

	b.refused(settings.Change{Name: "watch", Value: "off", User: true}, b.project, "leave out --global")

	// a mistake that is there already
	for _, broken := range []string{
		"---\nwatch: maybe\n---\n", "---\nnosuch: x\n---\n", "---\na: [\n---\n", "---\nwatch: off\n",
	} {
		b.put(b.project, broken)
		b.refused(settings.Change{Name: "merge_method", Value: "squash"}, b.project, "has a mistake in it already")
	}

	if err := os.Remove(b.project); err != nil {
		t.Fatal(err)
	}

	b.refused(settings.Change{Name: "merge_method", Value: "squash"}, b.project, "f10 init")
}

func TestAFileWithNoBlockGetsOne(t *testing.T) {
	b := newBench(t, "# demo\n")
	b.must(settings.Change{Name: "traces", Value: "on"})

	if got := b.read(b.project); got != "---\ntraces: on\n---\n# demo\n" {
		t.Errorf("got %q", got)
	}
}

func TestStatusOffHoldsNoMoment(t *testing.T) {
	b := newBench(t, "---\ntracker:\n  kind: github\n  status:\n    started: Doing\n---\n")
	b.must(settings.Change{Name: "tracker.status", Value: "off"})

	if got := b.read(b.project); got != "---\ntracker:\n  kind: github\n  status: off\n---\n" {
		t.Errorf("got %q", got)
	}

	b.refused(settings.Change{Name: "tracker.status.started", Value: "Doing"}, b.project, "config unset tracker.status")
}

func TestBothPlaces(t *testing.T) {
	b := newBench(t, written)

	for _, c := range []struct{ name, file, mine, ours, back string }{
		{"reports", facts.UserInboxFile, "notify", "pane", "status"},
		{"pace", facts.UserPacesFile, "slow", "fast", "medium"},
		{"agents.review", facts.UserAgentsFile, "opus", "haiku", ""},
	} {
		path := filepath.Join(b.user, c.file)

		out := b.must(settings.Change{Name: c.name, Value: c.mine, User: true})
		if out.File != path || out.Now.Text != c.mine || !out.Now.Origin.ByUser() {
			t.Errorf("%s for the person: %+v", c.name, out)
		}

		if out = b.must(settings.Change{Name: c.name, Value: c.ours}); out.File != b.project || out.Now.Text != c.ours {
			t.Errorf("%s for the project: %+v", c.name, out)
		}

		// the project's wins, and the write says so
		out = b.must(settings.Change{Name: c.name, Unset: true, User: true})
		out2 := b.must(settings.Change{Name: c.name, Value: c.mine, User: true})

		if out.Now.Text != c.ours || out2.Now.Text != c.ours || len(out2.Notes) != 1 ||
			!strings.Contains(out2.Notes[0], "project.md sets it too") {
			t.Errorf("%s under the project's: %+v\n%+v", c.name, out, out2)
		}

		if out = b.must(settings.Change{Name: c.name, Unset: true}); out.Now.Text != c.mine {
			t.Errorf("%s back to the person's: %+v", c.name, out)
		}

		if out = b.must(settings.Change{Name: c.name, Unset: true, User: true}); out.Now.Text != c.back {
			t.Errorf("%s back to the default: %+v", c.name, out)
		}
	}

	b.must(settings.Change{Name: "workdays", Value: "mon, tue"})
	b.must(settings.Change{Name: "workdays", Value: "wed, thu", User: true})

	if got := b.read(filepath.Join(b.user, facts.UserStandupFile)); got != "---\nworkdays: [wed, thu]\n---\n" {
		t.Errorf("standup.md = %q", got)
	}

	if !strings.Contains(b.read(b.project), "workdays: [mon, tue]\n") {
		t.Errorf("project.md = %q", b.read(b.project))
	}
}

func TestPersonalFiles(t *testing.T) {
	b := newBench(t, "") // none of these needs a project

	for _, c := range []struct{ name, value, file, want string }{
		{"notify", "say hi", facts.UserInboxFile, "---\nnotify: say hi\n---\n"},
		{"board.groups.my work", b.dir, facts.UserBoardFile, "---\ngroups:\n  my work: [" + b.dir + "]\n---\n"},
		{"atlas.projects.demo", "{role: a demo, status: active}", facts.UserAtlasFile, "---\nprojects:\n  demo: {role: a demo, status: active}\n---\n"},
		{"remote.port", "8000", facts.UserRemoteFile, "{\n  \"port\": 8000\n}\n"},
	} {
		path := filepath.Join(b.user, c.file)
		out := b.must(settings.Change{Name: c.name, Value: c.value})

		if got := b.read(path); got != c.want || out.File != path || out.Now.Text == "" {
			t.Errorf("%s: %+v\n%q", c.name, out, got)
		}

		if out = b.must(settings.Change{Name: c.name, Unset: true}); !out.Written || out.Old == "" {
			t.Errorf("%s unset: %+v", c.name, out)
		}
	}

	b.refused(
		settings.Change{Name: "atlas.projects.demo", Value: "{status: gone}"},
		filepath.Join(b.user, facts.UserAtlasFile),
		"is not one of",
	)
	b.refused(
		settings.Change{Name: "board.groups.x", Value: "/no/such"},
		filepath.Join(b.user, facts.UserBoardFile),
		"not a git checkout",
	)
	b.refused(
		settings.Change{Name: "board.people", Value: "[{host: x}]"},
		filepath.Join(b.user, facts.UserBoardFile),
		"has no name",
	)
	b.refused(
		settings.Change{Name: "remote.port", Value: "99999"},
		filepath.Join(b.user, facts.UserRemoteFile),
		"not a port number",
	)

	paces := filepath.Join(b.user, facts.UserPacesFile)
	b.put(paces, "---\npaces: {fast: {rounds: 9}}\n---\n")
	b.refused(settings.Change{Name: "pace", Value: "fast", User: true}, paces, "has a mistake in it already")
}

// A pace of the person's that this project names cannot go from under it.
func TestAPersonsFileCannotBreakTheProject(t *testing.T) {
	b := newBench(t, "---\npace: mine\n---\n")
	paces := filepath.Join(b.user, facts.UserPacesFile)
	b.put(paces, "---\npaces: {mine: {demo: off}}\n---\n")
	b.refused(settings.Change{Name: "paces.mine", Unset: true, User: true}, paces, "this project would then be wrong")
}

// Two groups whose names differ in case are two groups, and a pace's step
// reads in any case.
func TestCase(t *testing.T) {
	b := newBench(t, "---\nflow_by_area: {Docs: default}\npaces: {fast: {Judge: off}}\n---\n")
	b.must(settings.Change{Name: "flow_by_area.docs", Value: "default"})

	if out := b.must(settings.Change{Name: "flow_by_area.DOCS", Unset: true}); out.Written {
		t.Errorf("another area was unset: %+v", out)
	}

	if out := b.must(settings.Change{Name: "paces.fast.judge", Value: "{effort: high}"}); out.Old != "off" {
		t.Errorf("the step was not found: %+v", out)
	}

	if got := b.read(
		b.project,
	); got != "---\nflow_by_area: {Docs: default, docs: default}\npaces: {fast: {Judge: {effort: high}}}\n---\n" {
		t.Errorf("got %q", got)
	}
}

func TestARemoteSettingFromNothing(t *testing.T) {
	b := newBench(t, "")
	path := filepath.Join(b.user, facts.UserRemoteFile)

	b.must(settings.Change{Name: "remote.port", Value: "8000"})

	if fi, err := os.Stat(filepath.Dir(path)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the tokens' directory is open to others: %v, %v", fi, err)
	}

	b.put(path, "null\n")
	b.must(settings.Change{Name: "remote.port", Value: "8000"})
}

func TestFromAWorktree(t *testing.T) {
	b := newBench(t, written)
	wt := filepath.Join(filepath.Dir(b.dir), "demo-wt")
	b.repo.Git("worktree", "add", "-q", "-b", "x", wt)

	out, err := settings.Apply(b.ctx, wt, settings.Change{Name: "traces", Value: "on"})
	if err != nil || out.File != b.project || out.Now.Text != "on" || len(out.Notes) > 0 {
		t.Fatalf("%+v, %v", out, err)
	}

	// a worktree with a layer of its own keeps its value, and main's changes
	own := filepath.Join(wt, ".f10", "instructions", "project.md")
	b.put(own, "---\ntraces: off\n---\n")

	out, err = settings.Apply(b.ctx, wt, settings.Change{Name: "traces", Unset: true})
	if err != nil || out.File != b.project || out.Now.Text != "off" || out.Now.File != own {
		t.Fatalf("%+v, %v", out, err)
	}

	out, err = settings.Apply(b.ctx, wt, settings.Change{Name: "traces", Value: "on"})
	if err != nil || len(out.Notes) != 1 || !strings.Contains(out.Notes[0], own) ||
		b.read(own) != "---\ntraces: off\n---\n" {
		t.Fatalf("%+v, %v", out, err)
	}
}

func TestOutOfTree(t *testing.T) {
	b := newBench(t, "")
	path := filepath.Join(b.user, "demo", "instructions", "project.md")
	b.put(path, "---\nstorage: out-of-tree\n---\n")

	if out := b.must(settings.Change{Name: "traces", Value: "on"}); out.File != path {
		t.Errorf("%+v", out)
	}
}

func TestWhatAsks(t *testing.T) {
	for _, c := range []struct {
		body string
		c    settings.Change
		want string // "" when it does not ask
	}{
		{written, settings.Change{Name: "visibility", Value: "public"}, "may name f10"},
		{written, settings.Change{Name: "watch_ci", Value: "on"}, "fix a red PR by itself"},
		{written, settings.Change{Name: "watch_catchup", Value: "on"}, "push them"},
		{written, settings.Change{Name: "watch", Value: "off"}, ""},
		{"---\nwatch: off\n---\n", settings.Change{Name: "watch", Unset: true}, "finish a task by itself"},
		{"---\nwatch: finish\n---\n", settings.Change{Name: "watch", Unset: true}, ""},
		{written, settings.Change{Name: "remote.enabled", Value: "on"}, "with a token"},
		{written, settings.Change{Name: "remote.mcp", Value: "on"}, "MCP tools"},
		{written, settings.Change{Name: "remote.port", Value: "8000"}, ""},
		{written, settings.Change{Name: "flows.default", Value: "plan implement pr finish"}, ""}, // the ceiling holds it
		{written, settings.Change{Name: "ceiling.finish", Unset: true}, ""},                      // no flow finishes
		{"---\nflows: {default: implement pr}\n---\n", settings.Change{Name: "flows.default", Value: "implement pr finish"}, "merge its PR by itself, with nobody asked: default."},
		{"---\nflows: {default: implement pr}\n---\n", settings.Change{Name: "flows", Unset: true}, "merge its PR by itself"},
		{"---\nceiling: {finish: off}\n---\n", settings.Change{Name: "ceiling", Unset: true}, "merge its PR by itself"},
		{"---\nceiling: {finish: off}\n---\n", settings.Change{Name: "ceiling.except", Value: "ultra"}, "default at pace ultra"},
		{
			"---\npace: safe\npaces: {safe: {finish: off}}\n---\n",
			settings.Change{Name: "paces.safe.finish", Unset: true},
			"no pace", // the default pace would be gone
		},
		{
			"---\npace: safe\npaces: {safe: {finish: off, demo: off}}\n---\n",
			settings.Change{Name: "paces.safe.finish", Unset: true},
			"merge its PR by itself",
		},
		{
			"---\npace: safe\npaces: {safe: {finish: off}}\n---\n",
			settings.Change{Name: "pace", Value: "fast"},
			"merge its PR by itself",
		},
		{"# demo\n", settings.Change{Name: "pace", Value: "fast", User: true}, ""}, // it finishes now too
	} {
		b := newBench(t, c.body)
		_, err := b.apply(c.c)

		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v on %q: %v, want %q", c.c, c.body, err, c.want)

			continue
		}

		if _, asked := errors.AsType[*settings.AskError](err); !asked {
			continue
		}

		c.c.Yes = true
		if out, err := b.apply(c.c); err != nil || !out.Written {
			t.Errorf("%+v, agreed to: %+v, %v", c.c, out, err)
		}
	}
}

// The person's pace asks too, also where the project here has a ceiling that
// hides what it does elsewhere.
func TestAPersonsPaceAsks(t *testing.T) {
	b := newBench(t, written)
	b.put(filepath.Join(b.user, facts.UserPacesFile), "---\npaces: {safe: {finish: off}}\npace: safe\n---\n")
	b.refused(settings.Change{Name: "pace", Value: "fast", User: true}, filepath.Join(b.user, facts.UserPacesFile),
		"merge its PR by itself")
}

// acme puts the bench under an edition that bakes a merge method and a model.
func (b *bench) acme() {
	b.t.Helper()

	root := b.t.TempDir()
	b.put(filepath.Join(root, ".edition"), "name: acme\nbaked: true\n")
	b.put(filepath.Join(root, "instructions", "project.md"), "---\nmerge_method: squash\nagents: {review: opus}\n---\n")
	b.t.Setenv(edition.RootEnv, root)

	b.ctx = edition.With(b.t.Context(), edition.Of("acme"))
}

func TestUnderAnEdition(t *testing.T) {
	b := newBench(t, "---\nedition: acme\n---\n")
	b.acme()

	b.refused(settings.Change{Name: "merge_method", Value: "merge"}, b.project, "the edition bakes squash")

	out := b.must(settings.Change{Name: "merge_method", Value: "squash"})
	if out.Written || len(out.Notes) != 1 || !strings.Contains(out.Notes[0], "sets this value already") {
		t.Errorf("the baked value: %+v", out)
	}

	out = b.must(settings.Change{Name: "agents.review", Value: "haiku", User: true})
	if !out.Written || out.Now.Text != "opus" ||
		!strings.Contains(strings.Join(out.Notes, " "), "the edition sets it") {
		t.Errorf("under the baked value: %+v", out)
	}

	// a flow over a skill the edition cuts would stop every command
	b.ctx = edition.With(t.Context(), edition.Of("acme").WithCuts([]string{"demo"}, nil))
	b.refused(
		settings.Change{Name: "flows.default", Value: "implement demo pr"},
		b.project,
		"is a skill the acme edition cuts",
	)
}

func TestManyAtOnce(t *testing.T) {
	b := newBench(t, written)

	var wg sync.WaitGroup

	for i := range 20 {
		wg.Go(func() {
			name := fmt.Sprintf("flow_by_area.area %d", i)
			if _, err := b.apply(settings.Change{Name: name, Value: "default"}); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}

	wg.Wait()

	for i := range 20 {
		if !strings.Contains(b.read(b.project), fmt.Sprintf("  area %d: default\n", i)) {
			t.Errorf("area %d was lost", i)
		}
	}
}

// Of the changes made from one reading of a file, one is written: each of the
// others would undo what its caller has not seen.
func TestOneReadingWritesOnce(t *testing.T) {
	for name, c := range map[string]struct {
		file  string
		names func(i int) string
	}{
		"project": {"", func(i int) string { return fmt.Sprintf("flow_by_area.area %d", i) }},
		"person":  {facts.UserPacesFile, func(i int) string { return fmt.Sprintf("paces.p%d.demo", i) }},
		"remote": {facts.UserRemoteFile, func(i int) string {
			return []string{"remote.port", "remote.local_port"}[i%2]
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, written)

			path, value := filepath.Join(b.user, c.file), "off"
			switch name {
			case "project":
				path, value = b.project, "default"
			case "remote":
				value = "8000"
			}

			mark := settings.MarkFile(path)
			if (mark == settings.Absent) != (name != "project") {
				t.Fatalf("mark = %s", mark)
			}

			var (
				wg      sync.WaitGroup
				mu      sync.Mutex
				written []string
			)

			for i := range 8 {
				wg.Go(func() {
					out, err := b.apply(
						settings.Change{Name: c.names(i), Value: value, User: name != "project", Yes: true, Mark: mark},
					)

					mu.Lock()
					defer mu.Unlock()

					stale, refused := errors.AsType[*settings.StaleError](err)

					switch {
					case err == nil:
						written = append(written, out.Mark)
					case !refused || stale.File.Mark == mark || stale.Now.Name != c.names(i):
						t.Errorf("%d: %v", i, err)
					}
				})
			}

			wg.Wait()

			if len(written) != 1 || written[0] != settings.MarkFile(path) {
				t.Errorf("written %q, the file is %s", written, settings.MarkFile(path))
			}
		})
	}
}

// f10 web is served on the local port, so a change of it waits.
func TestTheNoteOfALocalPort(t *testing.T) {
	b := newBench(t, "")

	for name, want := range map[string]string{
		"remote.local_port": "until the daemon starts again", "remote.port": "within a minute",
	} {
		if out := b.must(
			settings.Change{Name: name, Value: "8000"},
		); !strings.Contains(
			strings.Join(out.Notes, " "),
			want,
		) {
			t.Errorf("%s: %q", name, out.Notes)
		}
	}
}

func TestALinkStaysOne(t *testing.T) {
	b := newBench(t, written)
	file := filepath.Join(t.TempDir(), "inbox.md")
	link := filepath.Join(b.user, facts.UserInboxFile)

	b.put(file, "# mine\n")

	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}

	b.must(settings.Change{Name: "reports", Value: "pane", User: true})

	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v, %v", fi, err)
	}

	if got := b.read(file); got != "---\nreports: pane\n---\n# mine\n" {
		t.Errorf("got %q", got)
	}
}

// What a change says was there can be given back, which is all an undo is.
func TestUndo(t *testing.T) {
	const body = `---
tracker:
  kind: github
  id: AB-###
  status: {started: Doing}
  create: {labels: [a, "b, c"]}
candidates: {backlog: []}
verify:
  # quick
  - run: just lint
    paths: [cli/**]
  - run: just test
services:
  web: # the app
    command: bin/dev
    port: task
paces: {fast: {review: {by: local, rounds: 2}}}
review: {reviewer: "bot ` + "`x[bot]`" + `", done: posted}
workdays: on
---
`
	for name, value := range map[string]string{
		"tracker.id": "CD-###", "tracker.status": "off", "tracker.create.labels": "x", "candidates.backlog": "Todo",
		"verify": "[{run: x}]", "services.web": "{command: y}", "paces.fast.review": "off", "review": "{done: posted}",
		"paces.fast": "{review: {by: local, depth: light, rounds: 1}, judge: off, demo: off}", "workdays": "mon", "merge_method": "squash", "flows.x": "implement pr",
	} {
		b := newBench(t, body)
		before, _ := settings.Get(b.ctx, b.target(), name, false)
		out := b.must(settings.Change{Name: name, Value: value})
		b.must(settings.Change{Name: name, Value: out.Old, Unset: out.Old == ""})

		if after, _ := settings.Get(b.ctx, b.target(), name, false); !same(t, name, before.Text, after.Text) {
			t.Errorf("%s: %q, then %q", name, before.Text, after.Text)
		}
	}
}

// same compares two texts as values, since a map's keys may change places.
func same(t *testing.T, name, a, b string) bool {
	t.Helper()

	p, err := facts.Find(name, false)
	if err != nil {
		t.Fatal(err)
	}

	x, errA := p.Kind.Parse(a)
	y, errB := p.Kind.Parse(b)

	return a == b || errA == nil && errB == nil && yamledit.Equal(x, y)
}

func (b *bench) target() *target.Target {
	b.t.Helper()

	tg, err := target.At(b.ctx, b.dir, false, "config")
	if err != nil {
		b.t.Fatal(err)
	}

	return tg
}

func TestGet(t *testing.T) {
	b := newBench(t, written)
	b.put(filepath.Join(b.user, facts.UserAgentsFile), "---\nagents: {plan.bug: opus}\n---\n")

	for _, c := range []struct {
		name string
		user bool
		want string
	}{
		{"visibility", false, "stealth"},
		{"watch", false, "finish"},
		{"tracker.id", false, "DEM-###"},
		{"tracker.kind", false, "github"},
		{"flows.default", false, "plan implement pr"},
		{"flows.local", false, "implement commit"},
		{"agents.plan.bug", false, "opus"},
		{"agents.plan.bug", true, "opus"},
		{"agents.review", false, ""},
		{"paces.fast.judge", false, "{effort: low}"},
		{"layering", false, "extends"},
		{"edition", false, ""},
		{"remote.enabled", false, "off"},
		{"workdays", true, "mon, tue, wed, thu, fri"},
		{"ceiling.finish", false, "off"},
	} {
		v, err := settings.Get(b.ctx, b.target(), c.name, c.user)
		if err != nil || v.Text != c.want {
			t.Errorf("%s = %q, %v, want %q", c.name, v.Text, err, c.want)
		}
	}

	v, err := settings.Get(b.ctx, b.target(), "flows", false)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, len(v.Entries))
	for i, e := range v.Entries {
		names[i] = e.Name
	}

	if !slices.Equal(names, []string{"flows.default", "flows.local"}) || !slices.Equal(v.Places, []string{"project"}) {
		t.Errorf("flows = %q in %q", names, v.Places)
	}
}
