package taskwrite_test

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksize"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func sizing(t *testing.T, size, by string) taskwrite.Sizing {
	t.Helper()

	s, err := taskwrite.NewSizing(size, by, "")
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func sizeRow(t *testing.T, tg *target.Target, id string) tasksize.Row {
	t.Helper()

	return tasksize.Read(t.Context(), tg.RefProject(t.Context()), id)[id]
}

// A tracker of files keeps the size. A skill changes a skill's, no skill
// changes a person's, and a person changes any.
func TestSetSizeKeepsAPersons(t *testing.T) {
	tg, _ := promoteTarget(t)

	r, _, err := taskwrite.Create(t.Context(), io.Discard, tg, taskwrite.New{
		Doc: "# Add it\n", Size: sizing(t, "small", "capture"),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct{ size, by, want, wantBy, warn string }{
		{"medium", "plan", "medium", "plan", ""},
		{"Very-Large", "", "very large", "person", ""},
		{"small", "implement", "very large", "person", "the size stays very large, because a person set it"},
		{"small", "", "small", "person", ""},
	} {
		var warn bytes.Buffer

		if err := taskwrite.SetSize(t.Context(), &warn, tg, r, sizing(t, step.size, step.by)); err != nil {
			t.Fatal(err)
		}

		info, err := tasksource.TasksFor(tg).Info(t.Context(), r)
		if err != nil || info.Size != step.want {
			t.Errorf("%+v: the file holds %q, %v", step, info.Size, err)
		}

		if row := sizeRow(t, tg, r.ID); row.Size != step.want || row.By != step.wantBy || row.Held != step.want {
			t.Errorf("%+v: recorded %+v", step, row)
		}

		if !strings.Contains(warn.String(), step.warn) || step.warn == "" && warn.Len() > 0 {
			t.Errorf("%+v: warned %q", step, warn.String())
		}
	}

	doc, err := taskwrite.Read(t.Context(), tg, r)
	if err != nil || !strings.Contains(doc, "size: small") {
		t.Errorf("read = %q, %v", doc, err)
	}
}

// A size somebody put on the task by hand, which nothing here recorded, is
// left alone by a skill.
func TestSetSizeKeepsOneSetOnTheTracker(t *testing.T) {
	tg, _ := promoteTarget(t)

	r, _, err := taskwrite.Create(t.Context(), io.Discard, tg, taskwrite.New{Doc: "# Add it\n"})
	if err != nil {
		t.Fatal(err)
	}

	if err := tasksource.SetSize(t.Context(), tg, r, "large"); err != nil {
		t.Fatal(err)
	}

	var warn bytes.Buffer
	if err := taskwrite.SetSize(t.Context(), &warn, tg, r, sizing(t, "small", "plan")); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(warn.String(), "stays large, because it was set on the tracker") ||
		sizeRow(t, tg, r.ID).Known() {
		t.Errorf("warned %q, recorded %+v", warn.String(), sizeRow(t, tg, r.ID))
	}
}

// notionTarget is a project in a git repo whose tracker is no host's, with
// the driver script at update when one is given.
func notionTarget(t *testing.T, update string) *target.Target {
	t.Helper()

	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.InitRepo(t, tg.Dir, "main").Commit("2026-12-01T10:00:00Z", "README.md", "hi\n", "init")

	if update == "" {
		return tg
	}

	path := testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())
	script := "#!/bin/sh\ncase \"$1\" in\n" +
		"read) printf '# A\\n\\nTodo · created 2026-12-29\\n\\nText\\n' ;;\n" +
		"update) " + update + " ;;\n*) exit 3 ;;\nesac\n"

	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	return tg
}

// A driver that warns, declines or fails on the flag drops the size. The
// task stands, the ledger holds the size, and a read still shows it.
func TestSetSizeADriverDrops(t *testing.T) {
	for name, update := range map[string]string{
		"warns": "echo 'no field for --size' >&2", "declines": "exit 3", "fails": "echo 'unknown flag' >&2; exit 2",
	} {
		t.Run(name, func(t *testing.T) {
			tg := notionTarget(t, update)
			r := ref.Ref{ID: "FT-12", Number: "12"}

			var warn bytes.Buffer
			if err := taskwrite.SetSize(t.Context(), &warn, tg, r, sizing(t, "large", "capture")); err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(warn.String(), "the tracker did not keep the size large") {
				t.Errorf("warned %q", warn.String())
			}

			if row := sizeRow(t, tg, r.ID); row.Size != "large" || row.Held != "" {
				t.Errorf("recorded %+v", row)
			}

			doc, err := taskwrite.Read(t.Context(), tg, r)
			if err != nil || !strings.Contains(doc, "created 2026-12-29 · size: large") {
				t.Errorf("read = %q, %v", doc, err)
			}
		})
	}
}

func TestSetSizeADriverKeeps(t *testing.T) {
	tg := notionTarget(t, `[ "$2 $3 $4" = "12 --size very large" ]`)
	r := ref.Ref{ID: "FT-12", Number: "12"}

	var warn bytes.Buffer
	if err := taskwrite.SetSize(t.Context(), &warn, tg, r, sizing(t, "very large", "")); err != nil {
		t.Fatal(err)
	}

	if row := sizeRow(t, tg, r.ID); row.Held != "very large" || warn.Len() > 0 {
		t.Errorf("recorded %+v, warned %q", row, warn.String())
	}
}

// With nothing that writes to the tracker the size is this machine's.
func TestSetSizeWithNoTrackerWrites(t *testing.T) {
	tg := notionTarget(t, "")
	r := ref.Ref{ID: "FT-12", Number: "12"}

	if err := taskwrite.SetSize(t.Context(), io.Discard, tg, r, sizing(t, "large", "plan")); err != nil {
		t.Fatal(err)
	}

	if row := sizeRow(t, tg, r.ID); row.Size != "large" || row.By != "plan" {
		t.Errorf("recorded %+v", row)
	}
}

func TestPromoteCarriesTheSize(t *testing.T) {
	tg, _ := promoteTarget(t)

	old := ref.Ref{ID: "FT-T1", Number: "T1"}
	if err := taskwrite.SetSize(t.Context(), io.Discard, tg, old, sizing(t, "large", "")); err != nil {
		t.Fatal(err)
	}

	r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err != nil {
		t.Fatal(err)
	}

	if row := sizeRow(t, tg, r.ID); row.Size != "large" || row.By != tasksize.ByPerson || row.Held != "large" {
		t.Errorf("recorded %+v", row)
	}
}

func TestNewSizingRefuses(t *testing.T) {
	for _, c := range [][3]string{{"huge", "", ""}, {"small", "judge", ""}, {"", "plan", ""}, {"", "", "because"}} {
		if s, err := taskwrite.NewSizing(c[0], c[1], c[2]); err == nil {
			t.Errorf("%v = %+v, want a refusal", c, s)
		}
	}
}
