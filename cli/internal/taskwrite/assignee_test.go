package taskwrite_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/transient"
)

const assigned = "driver update 12 --assignee ann"

func TestCreateGivesTheTaskToTheDefaultAssignee(t *testing.T) {
	for _, c := range []struct {
		name, setting string
		n             taskwrite.New
		answers       map[string]shell.Result
		// calls are the driver's calls past the create, its url and api-url
		calls string
		warn  string
	}{
		{name: "no setting"},
		{
			name: "me", setting: "Me",
			answers: map[string]shell.Result{"driver me": {Stdout: "ann\n"}, assigned: {}},
			calls:   "driver me, " + assigned,
		},
		{name: "a name asks nobody", setting: "ann", answers: map[string]shell.Result{assigned: {}}, calls: assigned},
		{
			name: "the call's own wins", setting: facts.AssigneeMe,
			n: taskwrite.New{Props: hostops.Props{Assignee: "bo"}},
		},
		{name: "the call wants no one", setting: facts.AssigneeMe, n: taskwrite.New{Unassigned: true}},
		{
			name: "nobody can say who", setting: facts.AssigneeMe,
			answers: map[string]shell.Result{"driver me": {Code: 3}}, calls: "driver me",
			warn: "FT-12 was created, but it has no assignee: the driver does not say who \"me\" is",
		},
		{
			name: "refused", setting: "ann",
			answers: map[string]shell.Result{assigned: {Code: 1, Stderr: "no such user"}}, calls: assigned,
			warn: "FT-12 was created, but it has no assignee: ",
		},
		{
			name: "dropped", setting: "ann",
			answers: map[string]shell.Result{assigned: {Stderr: "no field for it"}}, calls: assigned,
			warn: "FT-12 was created, but its assignee ann is not confirmed: no field for it",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, tg := driverTarget(t)
			tg.Effective.CreateAssignee = c.setting

			f.Script("driver create", "12\n")
			f.Script("driver create --assignee bo", "12\n")

			for key, res := range c.answers {
				f.Answers[key] = []shell.Result{res}
			}

			var warn bytes.Buffer

			c.n.Doc = "# Add it\n"

			r, _, err := taskwrite.Create(t.Context(), &warn, tg, c.n)
			if err != nil || r.ID != "FT-12" {
				t.Fatalf("create = %q, %v", r.ID, err)
			}

			var calls []string

			for _, call := range f.Calls {
				if call == "driver me" || strings.HasPrefix(call, "driver update") {
					calls = append(calls, call)
				}
			}

			if got := strings.Join(calls, ", "); got != c.calls {
				t.Errorf("calls = %q, want %q", got, c.calls)
			}

			if c.warn == "" && warn.Len() > 0 || !strings.Contains(warn.String(), c.warn) ||
				strings.Count(warn.String(), "\n") > 1 {
				t.Errorf("warn = %q, want one line with %q", warn.String(), c.warn)
			}
		})
	}
}

func TestPromoteAssigns(t *testing.T) {
	for _, c := range []struct {
		name, want string
		p          taskwrite.Promotion
	}{
		{"by default", "ann", taskwrite.Promotion{}},
		{"to a named person", "bo", taskwrite.Promotion{Assignee: "bo"}},
		{"to no one", "", taskwrite.Promotion{Unassigned: true}},
	} {
		tg, _ := promoteTarget(t)
		tg.Effective.CreateAssignee = "ann"
		c.p.ID = "FT-T1"

		r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, c.p)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		doc, err := os.ReadFile(filepath.Join(tg.Effective.TasksDir, taskFile(t, tg.Effective.TasksDir)))
		if err != nil {
			t.Fatal(err)
		}

		if has := strings.Contains(string(doc), "assignee: "+c.want); has != (c.want != "") ||
			c.want == "" && strings.Contains(string(doc), "assignee") {
			t.Errorf("%s: %s reads\n%s", c.name, r.ID, doc)
		}
	}
}

func taskFile(t *testing.T, dir string) string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("tasks = %q, %v; want one", files, err)
	}

	return filepath.Base(files[0])
}

// The new id is saved before the default assignee is written. An interrupt
// there then leaves a promotion the next run completes, with no second task.
func TestPromoteSavesTheIDBeforeItAssigns(t *testing.T) {
	tg, _ := promoteTarget(t)
	tg.Effective.TrackerKind = facts.TrackerNotion
	tg.Effective.CreateAssignee = facts.AssigneeMe

	root := tg.Layout.StorageRoot
	testkit.WriteDriver(t, root.Path())

	saved := filepath.Join(tg.Dir, "saved")
	driver := "#!/bin/sh\ncase \"$1\" in\n" +
		"create) echo 12 ;;\n" +
		"me) cat '" + transient.Archive(root) + "'/*.md > '" + saved + "'; echo 'not signed in' >&2; exit 1 ;;\n" +
		"*) exit 3 ;;\nesac\n"

	if err := os.WriteFile(filepath.Join(root.Path(), "driver"), []byte(driver), 0o700); err != nil {
		t.Fatal(err)
	}

	var warn bytes.Buffer

	r, _, err := taskwrite.Promote(t.Context(), &warn, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err != nil || r.ID != "FT-12" || !strings.Contains(warn.String(), "it has no assignee") {
		t.Fatalf("promote = %q, %v, warn %q", r.ID, err, warn.String())
	}

	data, err := os.ReadFile(saved)
	if err != nil || !strings.Contains(string(data), "FT-12") {
		t.Errorf("the transient held\n%s\n%v; want the new id in it already", data, err)
	}

	if got := transient.Promoted(root, "FT-T1"); got != "FT-12" {
		t.Errorf("alias = %q, want the promotion completed", got)
	}
}

// A promotion cut short after its create still settles who has the task when
// it is run again.
func TestPromoteCompletedAssigns(t *testing.T) {
	for _, c := range []struct {
		name, setting string
		owed          bool
		p             taskwrite.Promotion
		want, warn    string
	}{
		{name: "an owed default", setting: "ann", owed: true, want: "ann"},
		{name: "nothing owed", setting: "ann", want: "eve"},
		{name: "a named person", setting: "ann", owed: true, p: taskwrite.Promotion{Assignee: "bo"}, want: "bo"},
		{name: "no one, in time", setting: "ann", owed: true, p: taskwrite.Promotion{Unassigned: true}, want: "eve"},
		{
			name: "no one, too late", setting: "ann", p: taskwrite.Promotion{Unassigned: true}, want: "eve",
			warn: "an assignee it has stays",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			tg, _ := promoteTarget(t)

			r, _, err := tasksource.TrackerFor(tg).Create(t.Context(), io.Discard, tasksource.NewTask{
				Doc: "# Cached\n", Props: hostops.Props{Assignee: "eve"},
			})
			if err != nil {
				t.Fatal(err)
			}

			meta := map[string]string{transient.KeyPromoted: r.ID}
			if c.owed {
				meta[transient.KeyAssign] = transient.AssignDefault
			}

			old := ref.Ref{ID: "FT-T1", Number: "T1"}

			if err := tasksource.Locked(tasksource.TransientSource(tg), func(tx tasksource.Tx) error {
				return tx.SetMeta(old, meta)
			}); err != nil {
				t.Fatal(err)
			}

			var warn bytes.Buffer

			tg.Effective.CreateAssignee, c.p.ID = c.setting, "FT-T1"

			if _, _, err := taskwrite.Promote(t.Context(), &warn, tg, c.p); err != nil {
				t.Fatal(err)
			}

			rows, err := tasksource.TrackerFor(tg).List(t.Context(), 0)
			if err != nil || len(rows) != 1 || rows[0].Assignee != c.want {
				t.Errorf("rows = %+v, %v; want one task for %s", rows, err, c.want)
			}

			if !strings.Contains(warn.String(), c.warn) || c.warn == "" && warn.Len() > 0 {
				t.Errorf("warn = %q, want %q", warn.String(), c.warn)
			}

			if left := transient.Meta(transient.File(tg.Layout.StorageRoot, "FT-T1"), transient.KeyAssign); left != "" {
				t.Errorf("the mark stays: %q", left)
			}
		})
	}
}
