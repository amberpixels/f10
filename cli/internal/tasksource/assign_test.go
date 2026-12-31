package tasksource_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

const (
	ghEdit    = "gh issue edit 12 --add-assignee ann"
	ghView    = "gh issue view 12 --json " + testkit.ReadFields
	glabEdit  = "glab issue update 12 --assignee ann"
	glabView  = "glab issue view 12 -F json"
	driverSet = "driver update 12 --assignee ann"
)

// assignTarget is a project tracked on gh or glab. "notion" is a driver on a
// tracker of its own, and "both" is a driver beside GitHub's issues.
func assignTarget(t *testing.T, on string) (*testkit.Fakes, *target.Target) {
	t.Helper()

	f := testkit.NewFakes(t)
	f.AnswerWrites()

	switch on {
	case "gh", "glab":
		return f, testkit.ChildTarget(t, on)
	case "notion":
		tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
		testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

		return f, tg
	default:
		tg := testkit.ChildTarget(t, "gh")
		testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

		return f, tg
	}
}

func TestMe(t *testing.T) {
	declines := shell.Result{Code: trackerdriver.ExitUnsupported}

	for _, c := range []struct {
		name, on string
		answers  map[string]shell.Result
		want     string
		fails    string
	}{
		{"GitHub", "gh", map[string]shell.Result{"gh api user": {Stdout: `{"login":"ann"}`}}, "ann", ""},
		{"GitLab", "glab", map[string]shell.Result{"glab api user": {Stdout: `{"username":"ann"}`}}, "ann", ""},
		{
			"GitHub, signed out", "gh",
			map[string]shell.Result{"gh api user": {Code: 4, Stderr: "run gh auth login"}},
			"", "gh auth login",
		},
		{"a driver", "notion", map[string]shell.Result{"driver me": {Stdout: "Ann Lee\n"}}, "Ann Lee", ""},
		{"a driver without it", "notion", map[string]shell.Result{"driver me": declines}, "", "no `me` verb"},
		{
			"a driver without it, on the host's issues", "both",
			map[string]shell.Result{"driver me": declines, "gh api user": {Stdout: `{"login":"ann"}`}},
			"ann", "",
		},
		{"a driver that fails", "notion", map[string]shell.Result{"driver me": {Code: 1, Stderr: "401"}}, "", "401"},
		{"a driver that prints nothing", "notion", map[string]shell.Result{"driver me": {Stdout: "\n"}}, "", "not one name"},
		{"a driver that prints two", "notion", map[string]shell.Result{"driver me": {Stdout: "Ann\nBo\n"}}, "", "not one name"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, tg := assignTarget(t, c.on)
			for key, res := range c.answers {
				f.Answers[key] = []shell.Result{res}
			}

			got, err := tasksource.Me(t.Context(), tg)
			if got != c.want || (err == nil) != (c.fails == "") ||
				err != nil && !strings.Contains(err.Error(), c.fails) {
				t.Errorf("Me = %q, %v; want %q failing on %q", got, err, c.want, c.fails)
			}
		})
	}
}

// Every tracker answers for each way an assignee can be lost: refused,
// dropped in silence, or written with no way to tell.
func TestAssign(t *testing.T) {
	declines := shell.Result{Code: trackerdriver.ExitUnsupported}
	refused := shell.Result{Code: 1, Stderr: "no such user"}
	gone := shell.Result{Code: 1, Stderr: "HTTP 502"}

	for _, c := range []struct {
		name, on    string
		answers     map[string]shell.Result
		fails       string
		unconfirmed bool
	}{
		{
			"GitHub", "gh",
			map[string]shell.Result{ghEdit: {}, ghView: {Stdout: `{"number":12,"assignees":[{"login":"Ann"}]}`}},
			"", false,
		},
		{"GitHub refuses", "gh", map[string]shell.Result{ghEdit: refused}, "no such user", false},
		{
			"GitHub drops", "gh",
			map[string]shell.Result{ghEdit: {}, ghView: {Stdout: `{"number":12,"assignees":[]}`}},
			"did not keep ann", false,
		},
		{"GitHub unread", "gh", map[string]shell.Result{ghEdit: {}, ghView: gone}, "502", true},
		{
			"GitLab", "glab",
			map[string]shell.Result{glabEdit: {}, glabView: {Stdout: `{"iid":12,"assignees":[{"username":"ann"}]}`}},
			"", false,
		},
		{"GitLab refuses", "glab", map[string]shell.Result{glabEdit: refused}, "no such user", false},
		{
			"GitLab drops", "glab",
			map[string]shell.Result{glabEdit: {}, glabView: {Stdout: `{"iid":12,"assignees":[]}`}},
			"did not keep ann", false,
		},
		{"GitLab unread", "glab", map[string]shell.Result{glabEdit: {}, glabView: gone}, "502", true},
		{"a driver", "notion", map[string]shell.Result{driverSet: {}}, "", false},
		{"a driver refuses", "notion", map[string]shell.Result{driverSet: refused}, "no such user", false},
		{
			"a driver drops", "notion",
			map[string]shell.Result{driverSet: {Stderr: "--assignee dropped"}},
			"--assignee dropped", true,
		},
		{"a driver without update", "notion", map[string]shell.Result{driverSet: declines}, "declines `update`", false},
		{
			"a driver without update, on the host's issues", "both",
			map[string]shell.Result{
				driverSet: declines, ghEdit: {}, ghView: {Stdout: `{"number":12,"assignees":[{"login":"ann"}]}`},
			},
			"", false,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, tg := assignTarget(t, c.on)
			for key, res := range c.answers {
				f.Answers[key] = []shell.Result{res}
			}

			err := tasksource.Assign(t.Context(), tg, ref.Ref{ID: "FT-12", Number: "12"}, "ann")
			if (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
				t.Errorf("err = %v, want one naming %q", err, c.fails)
			}

			if errors.Is(err, tasksource.ErrUnconfirmed) != c.unconfirmed {
				t.Errorf("err = %v, want unconfirmed %v", err, c.unconfirmed)
			}
		})
	}
}

// Nobody signs in to a directory of files, so git's email names the caller.
func TestMeAndAssignOnLocalFiles(t *testing.T) {
	tg := testkit.DeclaredTracker(t, facts.TrackerFiles)
	tg.Effective.TasksDir = tg.Layout.StorageRoot.Tasks()

	repo := testkit.InitRepo(t, tg.Dir, "main")
	repo.Git("config", "user.email", "ann@example.com")

	who, err := tasksource.Me(t.Context(), tg)
	if err != nil || who != "ann@example.com" {
		t.Fatalf("Me = %q, %v", who, err)
	}

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), nil, tasksource.NewTask{Doc: "# A\n"})
	if err != nil {
		t.Fatal(err)
	}

	if err := tasksource.Assign(t.Context(), tg, r, who); err != nil {
		t.Fatal(err)
	}

	rows, err := tasksource.TrackerFor(tg).List(t.Context(), 0)
	if err != nil || len(rows) != 1 || rows[0].Assignee != who {
		t.Errorf("rows = %+v, %v; want the task given to %s", rows, err, who)
	}

	if err := tasksource.Assign(t.Context(), tg, ref.Ref{ID: "FT-9", Number: "9"}, who); err == nil {
		t.Error("a missing task was assigned")
	}

	repo.Git("config", "user.email", "")

	if who, err := tasksource.Me(t.Context(), tg); err == nil {
		t.Errorf("Me = %q with no email, want an error", who)
	}
}
