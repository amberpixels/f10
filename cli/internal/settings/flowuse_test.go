package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/settings"
)

const flowsInUse = `---
visibility: stealth
flows:
  default: plan implement pr
  # with care
  careful: # slow
    - plan
    - judge # twice
    - implement
    - pr
  local: plan implement commit
flow_by_area:
  money: careful # it matters
  docs: default
untracked: [local]
---
`

// branch records flow on a branch of the task.
func (b *bench) branch(name, task, flow string) {
	b.t.Helper()
	b.repo.Git("branch", name)

	for key, value := range map[branchmeta.Key]string{branchmeta.Task: task, branchmeta.Flow: flow} {
		if err := branchmeta.Set(b.ctx, b.dir, name, key, value); err != nil {
			b.t.Fatal(err)
		}
	}
}

// batch writes a batch that holds the task, and runs it when asked.
func (b *bench) batch(task, flow string, runs bool) {
	b.t.Helper()

	root := filepath.Join(b.dir, ".f10")
	rec := &drivestore.Record{
		Args:  []string{task},
		Flow:  flow,
		Tasks: []drivestore.Task{{ID: task, Phase: drivestore.PhaseRunning}},
	}

	if err := drivestore.Create(root, rec); err != nil {
		b.t.Fatal(err)
	}

	if runs {
		lease, err := drivestore.Acquire(root, drivestore.DriveKey(rec.Number), rec.Number)
		if err != nil {
			b.t.Fatal(err)
		}

		b.t.Cleanup(lease.Release)
	}
}

func (b *bench) flowOf(branch string) string {
	return branchmeta.Out(b.ctx, b.dir, branch, branchmeta.Flow)
}

// A renamed flow takes along whatever names it, and nothing else changes.
func TestRenameAFlow(t *testing.T) {
	b := newBench(t, strings.Replace(flowsInUse, "[local]", "[local, careful]", 1))
	b.put(b.project, strings.Replace(b.read(b.project), "  money: careful # it matters\n", "", 1))
	b.branch("one", "AB-1", "careful")
	b.branch("two", "AB-2", "default")

	want := strings.NewReplacer("  careful: # slow", "  slow: # slow", "[local, careful]", "[local, slow]").
		Replace(b.read(b.project))

	out := b.must(settings.Change{Name: "flows.careful", Rename: "slow"})
	if b.read(b.project) != want || out.Now.Name != "flows.slow" || out.Now.Text != "plan judge implement pr" {
		t.Errorf("now %+v and the file is\n%s", out.Now, b.read(b.project))
	}

	if len(out.Notes) > 0 {
		t.Errorf("a comment that went along is said to be left: %q", out.Notes)
	}

	if b.flowOf("one") != "slow" || b.flowOf("two") != "default" {
		t.Errorf("the branches name %q and %q", b.flowOf("one"), b.flowOf("two"))
	}
}

// An area follows too, and the steps can change in the same write.
func TestRenameAFlowAnAreaNames(t *testing.T) {
	b := newBench(t, flowsInUse)
	b.must(
		settings.Change{
			Name:   "flows.careful",
			Rename: "slow",
			Value:  `[{"step":"plan"},{"step":"implement"},{"step":"judge"},{"step":"pr"}]`,
		},
	)

	want := strings.NewReplacer(
		"careful:", "slow:", "money: careful", "money: slow",
		"    - judge # twice\n    - implement\n", "    - implement\n    - judge # twice\n",
	).Replace(flowsInUse)
	if got := b.read(b.project); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestWhatKeepsAFlowsName(t *testing.T) {
	b := newBench(t, flowsInUse)

	for name, c := range map[string]settings.Change{
		"because a task that names no flow":   {Name: "flows.default", Rename: "usual"},
		"start --local` takes it":             {Name: "flows.local", Rename: "here"},
		"there is a local already":            {Name: "flows.careful", Rename: "local"},
		"is not a lowercase name":             {Name: "flows.careful", Rename: "Slow"},
		"is reserved":                         {Name: "flows.careful", Rename: "next"},
		"only a flow takes another one":       {Name: "agents.review", Rename: "judge"},
		"not both":                            {Name: "flows.careful", Rename: "slow", Unset: true},
		"flows.nosuch is not there":           {Name: "flows.nosuch", Rename: "slow"},
		`"money" maps to "careful", which na`: {Name: "flows.careful", Unset: true},
	} {
		b.refused(c, b.project, name)
	}
}

// A batch that runs keeps a flow's name in memory, also when only the
// task's branch records it. A stopped one reads the branch again.
func TestABatchHoldsAFlow(t *testing.T) {
	for _, c := range []struct {
		name, batch, branch string
		runs, held          bool
	}{
		{"named by the batch", "Careful", "", false, true},
		{"recorded, running", "", "careful", true, true},
		{"recorded, another flow's batch", "default", "careful", true, true},
		{"recorded, stopped", "", "careful", false, false},
		{"not in use", "", "default", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBench(t, strings.Replace(flowsInUse, "  money: careful # it matters\n", "", 1))
			b.batch("AB-1", c.batch, c.runs)

			if c.branch != "" {
				b.branch("one", "AB-1", c.branch)
			}

			rename := settings.Change{Name: "flows.careful", Rename: "slow"}
			remove := settings.Change{Name: "flows.careful", Unset: true, Yes: true}

			if c.held {
				b.refused(rename, b.project, "f10 stop AB-1")
				b.refused(remove, b.project, "f10 stop AB-1")

				return
			}

			b.must(rename)

			if c.branch == "careful" && b.flowOf("one") != "slow" {
				t.Errorf("the branch names %q", b.flowOf("one"))
			}

			b.must(settings.Change{Name: "flows.slow", Unset: true, Yes: true})
		})
	}
}

// Taking a flow away asks where a task or a command still names it.
func TestRemovingAFlowAsks(t *testing.T) {
	b := newBench(
		t,
		strings.NewReplacer("  money: careful # it matters\n", "", "untracked: [local]\n", "").Replace(flowsInUse),
	)
	b.branch("one", "AB-1", "careful")

	b.refused(settings.Change{Name: "flows.careful", Unset: true}, b.project, "AB-1 began with the careful flow")
	b.refused(settings.Change{Name: "flows.local", Unset: true}, b.project, "start --local takes this flow")
	b.refused(
		settings.Change{Name: "flows", Value: "{default: implement pr}"},
		b.project,
		"AB-1 began with the careful flow",
	)

	out := b.must(settings.Change{Name: "flows.careful", Unset: true, Yes: true})
	if len(out.Notes) != 1 || !strings.Contains(out.Notes[0], "with care") ||
		!strings.Contains(b.read(b.project), "# with care") {
		t.Errorf("notes %q", out.Notes)
	}
}

// A try says what the save would, and writes no file of any sort.
func TestATryWritesNothing(t *testing.T) {
	b := newBench(t, flowsInUse)
	files := map[string]string{
		b.project: b.read(b.project), filepath.Join(b.user, "agents.md"): "---\nagents: {review: opus}\n---\n",
		filepath.Join(b.user, "remote", "config.json"): `{"enabled": false}`,
	}

	for path, body := range files {
		b.put(path, body)
	}

	for _, c := range []settings.Change{
		{Name: "flows.careful", Rename: "slow"},
		{Name: "flows.careful", Value: "implement pr finish"},
		{Name: "flows.new", Value: "implement"},
		{Name: "agents", User: true, Value: `{"judge":{"model":"opus"}}`},
		{Name: "remote.port", User: true, Value: "4000"},
		{Name: "remote.enabled", User: true, Value: "on"},
		{Name: "atlas.projects.x", User: true, Value: "{role: r}"},
	} {
		got, err := settings.Try(b.ctx, b.dir, c)
		if err != nil || len(got.Mistakes) > 0 {
			t.Errorf("%+v: %+v, %v", c, got, err)
		}

		asks := c.Name == "remote.enabled" || strings.HasSuffix(c.Value, "finish")
		if (len(got.Asks) > 0) != asks {
			t.Errorf("%+v asks %q", c, got.Asks)
		}
	}

	for path, body := range files {
		if b.read(path) != body {
			t.Errorf("a try changed %s to %s", path, b.read(path))
		}
	}

	if _, err := os.Stat(filepath.Join(b.user, "atlas.md")); err == nil {
		t.Error("a try made atlas.md")
	}
}

func TestATrySaysWhereItIsWrong(t *testing.T) {
	b := newBench(t, flowsInUse+"")
	b.put(
		b.project,
		strings.Replace(
			flowsInUse,
			"untracked",
			"agents: {demo: opus}\nservices: {web: {command: x, port: 3000}}\nuntracked",
			1,
		),
	)
	b.put(b.project, strings.Replace(b.read(b.project), "    - pr\n", "    - pr\n    - demo\n", 1))

	for _, c := range []struct {
		change settings.Change
		want   []facts.Mistake
	}{
		{settings.Change{Name: "flows.careful", Value: "implement pr plan"}, []facts.Mistake{{Setting: "flows.careful", Step: 2}}},
		{settings.Change{Name: "flows.new", Value: "implement x-y"}, nil},
		// the models map names a step that no flow has any more
		{settings.Change{Name: "flows.careful", Value: "plan implement pr"}, []facts.Mistake{{Setting: "agents.demo", Step: -1}}},
		{settings.Change{Name: "services.api", Value: `{"command":"y","port":"3000"}`}, []facts.Mistake{
			{Setting: "services.api", Step: -1, Field: "port"}, {Setting: "services.web", Step: -1, Field: "port"},
		}},
		{settings.Change{Name: "flows.careful", Rename: "Bad"}, []facts.Mistake{{Setting: "flows.careful", Step: -1, Field: "name"}}},
		{settings.Change{Name: "flows.Big One", Value: "implement"}, []facts.Mistake{{Setting: "flows.Big One", Step: -1, Field: "name"}}},
		{settings.Change{Name: "services.Big", Value: "{command: x}"}, []facts.Mistake{{Setting: "services.Big", Step: -1, Field: "name"}}},
		{settings.Change{Name: "agents", Value: `{"review":"x:y:z:q"}`}, []facts.Mistake{{Setting: "agents.review", Step: -1}}},
	} {
		got, err := settings.Try(b.ctx, b.dir, c.change)
		if err != nil {
			t.Fatal(err)
		}

		ok := len(got.Mistakes) == len(c.want)
		for i := 0; ok && i < len(c.want); i++ {
			g := got.Mistakes[i]
			ok = g.Text != "" && g.Setting == c.want[i].Setting && g.Step == c.want[i].Step &&
				g.Field == c.want[i].Field
		}

		if !ok {
			t.Errorf("%+v: %+v, want %+v", c.change, got.Mistakes, c.want)
		}
	}
}

func TestANewServerIsABlock(t *testing.T) {
	b := newBench(t, "---\nvisibility: stealth\n---\n")
	b.must(
		settings.Change{
			Name:  "services.web",
			Value: `{"command":"bin/dev","port":"task","port_base":"4000","env":{"A":"1.10"}}`,
		},
	)

	want := "---\nvisibility: stealth\nservices:\n  web:\n    command: bin/dev\n    port: task\n    port_base: 4000\n    env: {A: 1.10}\n---\n"
	if got := b.read(b.project); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The comment beside a model row goes with it.
func TestAModelRowKeepsItsOwnComment(t *testing.T) {
	b := newBench(t, "---\nagents:\n  # cheap is fine\n  review: opus # enough\n---\n")
	out := b.must(settings.Change{Name: "agents", Value: `{"judge":{"model":"opus"}}`})

	if got, want := b.read(
		b.project,
	), "---\nagents:\n  # cheap is fine\n  judge: opus\n---\n"; got != want ||
		len(out.Notes) != 1 {
		t.Errorf("got\n%s\nnotes %q", got, out.Notes)
	}
}
