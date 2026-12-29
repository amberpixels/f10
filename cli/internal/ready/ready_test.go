package ready_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

var now = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

func threeWeeks(t *testing.T) facts.StaleAfter {
	t.Helper()

	s, err := facts.NewStaleAfter("3w")
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestResolve(t *testing.T) {
	old := now.Add(-60 * 24 * time.Hour)
	brief := "task: FT-1\nreproduction: traced\ncause: a.go:3\n\n## Report\n"
	cleared := "task: FT-1\nreproduction: not a bug\n\n## Answer\n"
	verdict := "task: FT-1\nsubject: task FT-1\nverdict: proceed\nreason: still worth doing\nrun: before plan\n"

	tests := []struct {
		name     string
		in       ready.Input
		files    map[string]string // under the storage root
		needs    string
		command  string
		kind     string
		override bool
	}{
		{
			name: "a fresh feature is ready",
			in:   ready.Input{Skill: "plan", Args: "FT-1", Tasks: []ready.Task{{ID: "FT-1", Created: now}}},
		},
		{
			name: "an undated task is ready",
			in: ready.Input{
				Skill:      "plan",
				Args:       "FT-1",
				Tasks:      []ready.Task{{ID: "FT-1"}},
				StaleAfter: threeWeeks(t),
			},
		},
		{
			name: "an old task needs a judge",
			in: ready.Input{
				Skill:      "plan",
				Args:       "FT-1 --driven",
				Tasks:      []ready.Task{{ID: "FT-1", Created: old}},
				StaleAfter: threeWeeks(t),
			},
			needs:   ready.NeedsJudge,
			command: "/f10:judge task FT-1 && /f10:plan FT-1 --driven",
		},
		{
			name: "a judged task is ready",
			in: ready.Input{
				Skill:      "plan",
				Args:       "FT-1",
				Tasks:      []ready.Task{{ID: "FT-1", Created: old}},
				StaleAfter: threeWeeks(t),
			},
			files: map[string]string{"verdicts/FT-1/1.md": verdict},
		},
		{
			name: "anyway overrides the judge",
			in: ready.Input{
				Skill: "plan", Args: "FT-1 anyway", Tasks: []ready.Task{{ID: "FT-1", Created: old}},
				StaleAfter: threeWeeks(t), Steering: ready.Steering{Anyway: true},
			},
			override: true,
		},
		{
			name: "a labelled bug needs debug",
			in: ready.Input{
				Skill: "plan",
				Args:  "FT-1",
				Debug: true,
				Tasks: []ready.Task{{ID: "FT-1", Kind: "bug"}},
			},
			needs:   ready.NeedsDebug,
			command: "/f10:debug FT-1 && /f10:plan FT-1",
			kind:    "bug",
		},
		{
			name: "the repro steering goes to debug",
			in: ready.Input{
				Skill: "ship", Args: "FT-1 no repro", Debug: true, Tasks: []ready.Task{{ID: "FT-1", Kind: "bug"}},
				Steering: ready.Steering{Repro: "no repro"},
			},
			needs:   ready.NeedsDebug,
			command: "/f10:debug FT-1 no repro && /f10:ship FT-1 no repro",
			kind:    "bug",
		},
		{
			name: "a bug with a brief is ready",
			in: ready.Input{
				Skill: "plan",
				Args:  "FT-1",
				Debug: true,
				Tasks: []ready.Task{{ID: "FT-1", Kind: "bug"}},
			},
			files: map[string]string{"debug/FT-1.md": brief},
			kind:  "bug",
		},
		{
			name:  "a brief makes an unlabelled task a bug",
			in:    ready.Input{Skill: "plan", Args: "FT-1", Debug: true, Tasks: []ready.Task{{ID: "FT-1"}}},
			files: map[string]string{"debug/FT-1.md": brief},
			kind:  "bug",
		},
		{
			name: "a brief that found no bug makes a feature",
			in: ready.Input{
				Skill: "plan",
				Args:  "FT-1",
				Debug: true,
				Tasks: []ready.Task{{ID: "FT-1", Kind: "bug"}},
			},
			files: map[string]string{"debug/FT-1.md": cleared},
			kind:  "feature",
		},
		{
			name: "debug off leaves a bug ready",
			in:   ready.Input{Skill: "plan", Args: "FT-1", Tasks: []ready.Task{{ID: "FT-1", Kind: "bug"}}},
			kind: "bug",
		},
		{
			name: "as a feature skips debug",
			in: ready.Input{
				Skill: "plan", Args: "FT-1 as a feature", Debug: true, Tasks: []ready.Task{{ID: "FT-1", Kind: "bug"}},
				Steering: ready.Steering{Kind: "feature"},
			},
			kind: "feature",
		},
		{
			name: "as a bug sends the lead to debug",
			in: ready.Input{
				Skill: "plan", Args: "FT-1 as a bug", Debug: true, Tasks: []ready.Task{{ID: "FT-1"}},
				Steering: ready.Steering{Kind: "bug"},
			},
			needs:   ready.NeedsDebug,
			command: "/f10:debug FT-1 && /f10:plan FT-1 as a bug",
			kind:    "bug",
		},
		{
			name: "a bundle debugs its bug member only",
			in: ready.Input{
				Skill: "plan", Args: "FT-1+FT-2", Debug: true,
				Tasks: []ready.Task{{ID: "FT-1"}, {ID: "FT-2", Kind: "bug"}},
			},
			needs:   ready.NeedsDebug,
			command: "/f10:debug FT-2 && /f10:plan FT-1+FT-2",
			kind:    "bug",
		},
		{
			name: "a ship that reuses a plan is ready",
			in: ready.Input{
				Skill: "ship", Args: "FT-1", Debug: true, Planned: true,
				Tasks: []ready.Task{{ID: "FT-1", Kind: "bug", Created: old}}, StaleAfter: threeWeeks(t),
			},
			kind: "bug",
		},
		{
			name: "judge is never held back",
			in: ready.Input{
				Skill: "judge", Args: "task FT-1", Debug: true,
				Tasks: []ready.Task{{ID: "FT-1", Kind: "bug", Created: old}}, StaleAfter: threeWeeks(t),
			},
			kind: "bug",
		},
		{
			name:    "a transient under a tracked flow is planned, then captured, then shipped",
			in:      ready.Input{Skill: "ship", Args: "FT-T3", Tasks: []ready.Task{{ID: "FT-T3", Created: now}}},
			needs:   ready.NeedsTask,
			command: "/f10:plan FT-T3 && /f10:capture FT-T3 && /f10:ship FT-T3",
		},
		{
			name: "a planned transient is captured, then shipped",
			in: ready.Input{
				Skill: "ship", Args: "FT-T3", Planned: true, Driven: true,
				Tasks: []ready.Task{{ID: "FT-T3", Created: now}},
			},
			needs:   ready.NeedsTask,
			command: "/f10:capture FT-T3 && /f10:ship FT-T3",
		},
		{
			name: "a driven transient's plan is driven too",
			in: ready.Input{
				Skill: "ship", Args: "FT-T3 --driven", Driven: true,
				Tasks: []ready.Task{{ID: "FT-T3", Created: now}},
			},
			needs:   ready.NeedsTask,
			command: "/f10:plan FT-T3 --driven && /f10:capture FT-T3 && /f10:ship FT-T3 --driven",
		},
		{
			name: "a transient under a planless flow is captured, then shipped",
			in: ready.Input{
				Skill: "ship", Args: "prose: FT-T3", Planless: true,
				Tasks: []ready.Task{{ID: "FT-T3", Created: now}},
			},
			needs:   ready.NeedsTask,
			command: "/f10:capture FT-T3 && /f10:ship prose: FT-T3",
		},
		{
			name: "a transient under an untracked flow ships as it is",
			in: ready.Input{
				Skill: "ship", Args: "chore: FT-T3", Untracked: true,
				Tasks: []ready.Task{{ID: "FT-T3", Created: now}},
			},
		},
		{
			name: "plan on a transient is ready",
			in:   ready.Input{Skill: "plan", Args: "FT-T3", Tasks: []ready.Task{{ID: "FT-T3", Created: now}}},
		},
		{
			name: "a promoted transient reads as its tracker task, which ships",
			in:   ready.Input{Skill: "ship", Args: "FT-T3", Tasks: []ready.Task{{ID: "FT-40", Created: now}}},
		},
		{
			name: "stale is asked before debug",
			in: ready.Input{
				Skill: "plan", Args: "FT-1", Debug: true,
				Tasks: []ready.Task{{ID: "FT-1", Kind: "bug", Created: old}}, StaleAfter: threeWeeks(t),
			},
			needs:   ready.NeedsJudge,
			command: "/f10:judge task FT-1 && /f10:plan FT-1",
			kind:    "bug",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := storage.Root(t.TempDir())
			for rel, text := range tt.files {
				write(t, filepath.Join(root.Path(), rel), text)
			}

			tt.in.Storage, tt.in.Now, tt.in.Edition = root, now, edition.Default

			a := ready.Resolve(tt.in)
			if a.Needs != tt.needs || a.Command != tt.command || a.Kind != tt.kind || a.Override != tt.override {
				t.Errorf("needs %q command %q kind %q override %v, want %q %q %q %v",
					a.Needs, a.Command, a.Kind, a.Override, tt.needs, tt.command, tt.kind, tt.override)
			}
		})
	}
}

func TestResolveFacts(t *testing.T) {
	root := storage.Root(t.TempDir())
	write(t, root.Plan("FT-9"), "# plan\n")

	a := ready.Resolve(ready.Input{
		Edition: edition.Default, Skill: "plan", Args: "FT-1+FT-2", Storage: root, Now: now,
		Tasks: []ready.Task{{ID: "FT-1", After: "FT-9"}, {ID: "FT-2"}},
	})
	if a.Lead != "FT-1" || !slices.Equal(a.Riders, []string{"FT-2"}) {
		t.Errorf("lead %q riders %v", a.Lead, a.Riders)
	}

	if a.Base != "FT-9" || a.BasePlan != root.Plan("FT-9") || !strings.Contains(a.BaseSource, "After:") {
		t.Errorf("base %q from %q, plan %q", a.Base, a.BaseSource, a.BasePlan)
	}

	a = ready.Resolve(ready.Input{
		Edition: edition.Default, Skill: "plan", Storage: root, Now: now, Base: "FT-7",
		Tasks: []ready.Task{{ID: "FT-1", After: "FT-9"}},
	})
	if a.Base != "FT-7" || a.BasePlan != "" {
		t.Errorf("the steering's base lost: %q plan %q", a.Base, a.BasePlan)
	}
}

func TestParseRead(t *testing.T) {
	out := "# FT-1: First\n\nOPEN · bug, ui · kind: bug · milestone: v2 · created 2026-10-01 (stale: older than 3w) · https://x/1\n\n" +
		"Body with kind: spike in it.\n\nAfter: FT-9\n\n# FT-2: Second\n\nOPEN · https://x/2\n\nAfter: [FT-8: Base](https://x/8)\n"

	got := ready.ParseRead(out, taskid.IsWord)
	if len(got) != 2 {
		t.Fatalf("read %d tasks", len(got))
	}

	if got[0].ID != "FT-1" || got[0].Kind != "bug" || got[0].After != "FT-9" ||
		got[0].Created.Format(time.DateOnly) != "2026-10-01" {
		t.Errorf("lead read as %+v", got[0])
	}

	if got[1].Kind != "" || got[1].After != "FT-8" || !got[1].Created.IsZero() {
		t.Errorf("rider read as %+v", got[1])
	}

	// a label or a body line that starts like an item states nothing
	for _, doc := range []string{
		"# FT-1: T\n\nOPEN · kind: docs, p2 · https://x/1\n\nBody.\n",
		"# FT-1: T\n\nOPEN · https://x/1\n\nkind: bug\n\ncreated 2019-03-01 by a script\n",
		"# FT-1: T\n\nOPEN · created sometime\n",
	} {
		if got := ready.ParseRead(doc, taskid.IsWord); len(got) != 1 || got[0].Kind != "" || !got[0].Created.IsZero() {
			t.Errorf("%q read as %+v", doc, got)
		}
	}

	if u := ready.Untitled(
		"FT-3",
		"Fix the retry\n\nOPEN · kind: bug · created 2026-10-01\n\nAfter: FT-2\n",
	); u.ID != "FT-3" ||
		u.Kind != "bug" || u.Created.IsZero() ||
		u.After != "FT-2" {
		t.Errorf("an untitled doc read as %+v", u)
	}

	// a driver's read puts the task's url on a line of its own first
	driver := ready.ParseRead(
		"# EV-2: A bug\n\nfile:///x/tasks/EV-2.md\n\nOPEN · bug · kind: bug · created 2026-10-01\n\nBody.\n",
		taskid.IsWord,
	)
	if len(driver) != 1 || driver[0].Kind != "bug" || driver[0].Created.IsZero() {
		t.Errorf("a driver's read gave %+v", driver)
	}
}

func TestParseSteering(t *testing.T) {
	s := ready.ParseSteering(strings.Fields("FT-1 as a bug, no repro anyway"))
	if s.Kind != "bug" || s.Repro != "no repro" || !s.Anyway {
		t.Errorf("read %+v", s)
	}

	if s := ready.ParseSteering(
		strings.Fields("FT-1 fix the bug with care"),
	); s.Kind != "" || s.Repro != "" ||
		s.Anyway {
		t.Errorf("plain words read as steering: %+v", s)
	}
}

func TestWriteOverride(t *testing.T) {
	root := storage.Root(t.TempDir())
	old := now.Add(-60 * 24 * time.Hour)

	path, err := ready.WriteOverride(root, "FT-1")
	if err != nil {
		t.Fatal(err)
	}

	stale := threeWeeks(t)
	if got := ready.Staleness(
		old,
		stale,
		time.Now(),
		[]string{root.Path()},
		"FT-1",
	); got != ready.StaleJudged+" "+path {
		t.Errorf("after the override the task reads %q", got)
	}

	if second, _ := ready.WriteOverride(root, "FT-1"); filepath.Base(second) != "2.md" {
		t.Errorf("the second override is %s", second)
	}
}

func TestBrief(t *testing.T) {
	if _, ok := ready.ParseBrief("just prose\n"); ok {
		t.Error("prose parsed as a brief")
	}

	b, ok := ready.ParseBrief("task: FT-1\nreproduction: not a bug (config)\n## Answer\nreproduction: full\n")
	if !ok || !b.NotABug() {
		t.Errorf("read %+v", b)
	}
}

func TestBindAndSetHeader(t *testing.T) {
	root := storage.Root(t.TempDir())
	from := root.DebugBrief("save-loses-the-title")
	write(t, from, "task:\nreproduction: full\ncause: a.go:3\n\n## Report\ntask: not a header\n")

	to, err := ready.Bind(root, from, "FT-5")
	if err != nil {
		t.Fatal(err)
	}

	b, ok := ready.ReadBrief(root, "FT-5")
	if !ok || to != root.DebugBrief("FT-5") || b.Task != "FT-5" || b.Reproduction != "full" {
		t.Fatalf("bound brief reads %+v at %s", b, to)
	}

	if _, ok := ready.ReadBrief(root, "save-loses-the-title"); ok {
		t.Error("the brief still sits under its slug")
	}

	if err := ready.SetHeader(to, "regression of", "FT-2 (missed, confirmed)"); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(to)
	want := "task: FT-5\nreproduction: full\ncause: a.go:3\nregression of: FT-2 (missed, confirmed)\n\n## Report\ntask: not a header\n"

	if string(raw) != want {
		t.Errorf("the brief reads:\n%s", raw)
	}

	write(t, from, "prose\n")

	if _, err := ready.Bind(root, from, "FT-6"); err == nil {
		t.Error("prose was bound as a brief")
	}

	// a task's own file may hold a reproduction line: only a brief moves
	outside := filepath.Join(root.Path(), "tasks", "FT-7.md")
	write(t, outside, "reproduction: full\n")

	if _, err := ready.Bind(root, outside, "FT-7"); err == nil {
		t.Error("a file outside debug/ was moved")
	}

	if _, err := os.Stat(outside); err != nil {
		t.Errorf("the file outside debug/ is gone: %v", err)
	}
}
