package api

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

const noIssue = "FAIL GraphQL: Could not resolve to an issue or pull request with the number of 99. (repository.issue)"

// findIn is a project and FindTasks over it, with gh answered by the first key
// its command line holds, and the gh calls it made.
type findIn struct {
	dir   string
	calls []string
	find  func(query string, tracker bool) (*f10v1.FindTasksResponse, error)
}

func finding(t *testing.T, frontmatter string, gh map[string]string) *findIn {
	t.Helper()
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "ledger.db"))

	f := &findIn{dir: filepath.Join(t.TempDir(), "widgets")}
	repo := gitxtest.Init(t, f.dir, "main")
	write(t, filepath.Join(f.dir, ".f10", "instructions", "project.md"), "---\n"+frontmatter+"---\n# w\n")
	write(t, filepath.Join(f.dir, ".git", "info", "exclude"), ".f10/\n")
	repo.Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	add := exec.Command("git", "-C", f.dir, "remote", "add", "origin", "git@github.com:acme/widgets.git")
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	var mu sync.Mutex

	capture := shell.Capture

	seam.Swap(t, &shell.LookPath, func(string) (string, error) { return "/bin/gh", nil })
	seam.Swap(t, &shell.Capture, func(ctx context.Context, dir, name string, args ...string) (shell.Result, error) {
		if name != "gh" {
			return capture(ctx, dir, name, args...)
		}

		line := strings.Join(args, " ")
		if line == "--version" {
			return shell.Result{Stdout: "gh version 2.108.0"}, nil
		}

		mu.Lock()
		f.calls = append(f.calls, line)
		mu.Unlock()

		for key, out := range gh {
			if strings.Contains(line, key) {
				if rest, failed := strings.CutPrefix(out, "FAIL "); failed {
					return shell.Result{Code: 1, Stderr: rest}, nil
				}

				return shell.Result{Stdout: out}, nil
			}
		}

		t.Errorf("unscripted call: gh %s", line)

		return shell.Result{Code: 1}, nil
	})

	svc := &taskService{sup: &fakeSup{}}
	f.find = func(query string, tracker bool) (*f10v1.FindTasksResponse, error) {
		f.calls = nil

		res, err := svc.FindTasks(t.Context(), connect.NewRequest(&f10v1.FindTasksRequest{
			Project: f.dir, Query: query, Tracker: tracker,
		}))
		if err != nil {
			return nil, err
		}

		return res.Msg, nil
	}

	return f
}

func (f *findIn) remember(t *testing.T, refs ...ledger.TaskRef) {
	t.Helper()
	ledger.RememberRefs(t.Context(), ledger.Where(t.Context(), f.dir).Project, refs...)
}

func issue(number, title string) string {
	return `{"number":` + number + `,"title":"` + title + `","state":"OPEN","url":"https://github.com/acme/widgets/issues/` + number + `"}`
}

func TestFindTasks(t *testing.T) {
	const fm = "tracker:\n  kind: github\n  id: AB-###\n"

	found := "[" + issue("40", "Found by words") + "]"

	for _, c := range []struct {
		name, query string
		tracker     bool
		gh          map[string]string
		// want is the ids, then the unread id after a bar
		want, call string
		fails      bool
	}{
		{name: "a local match asks nobody", query: "panel side", want: "AB-12|"},
		{name: "an id read before", query: "ab-12", want: "AB-12 AB-120|"},
		{name: "with a hash", query: "#12", want: "AB-12 AB-120|"},
		{name: "its address", query: "https://github.com/acme/widgets/issues/12#note", want: "AB-12|"},
		{name: "never read, with longer ones", query: "AB-1", want: "AB-120 AB-12|AB-1"},
		{name: "never read", query: "AB-99", want: "|AB-99"},
		{name: "another prefix is words", query: "utf-8", want: "|"},
		{
			name: "an id is read and not searched for", query: "AB-1", tracker: true,
			gh: map[string]string{"issue view 1 ": issue("1", "The first")}, want: "AB-1 AB-120 AB-12|", call: "issue view",
		},
		{
			name: "a missing one is no failure", query: "AB-99", tracker: true,
			gh: map[string]string{"issue view 99 ": noIssue}, want: "|", call: "issue view",
		},
		{
			name: "a bare number goes on to the search", query: "99", tracker: true,
			gh:   map[string]string{"issue view 99 ": noIssue, "issue list --search 99": found},
			want: "AB-40|", call: "issue view, issue list",
		},
		{
			name: "another repository's address", query: "https://github.com/other/repo/issues/7", tracker: true,
			gh: map[string]string{"issue view 7 ": issue("7", "Ours")}, want: "|", call: "issue view",
		},
		{
			name: "another prefix is searched for", query: "utf-8", tracker: true,
			gh: map[string]string{"issue list --search utf-8": found}, want: "AB-40|", call: "issue list",
		},
		{
			name: "the search adds to what is known", query: "side panel", tracker: true,
			gh: map[string]string{"issue list --search side panel": found}, want: "AB-12 AB-40|", call: "issue list",
		},
		{
			name: "a failure is said", query: "AB-99", tracker: true,
			gh: map[string]string{"issue view 99 ": "FAIL connection refused"}, call: "issue view", fails: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := finding(t, fm, c.gh)
			f.remember(
				t,
				ledger.TaskRef{
					ID:    "AB-12",
					Title: "Open the side panel",
					URL:   "https://github.com/acme/widgets/issues/12",
				},
			)
			f.remember(t, ledger.TaskRef{ID: "AB-120", Title: "Another"})

			res, err := f.find(c.query, c.tracker)

			var verbs []string
			for _, call := range f.calls {
				verbs = append(verbs, strings.Join(strings.Fields(call)[:2], " "))
			}

			if got := strings.Join(verbs, ", "); got != c.call {
				t.Errorf("gh calls = %q, want %q", got, c.call)
			}

			if c.fails {
				if err == nil {
					t.Error("no error")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got := idsOf(res); got != c.want {
				t.Errorf("found %q, want %q", got, c.want)
			}

			if res.GetTracker() != "GitHub" {
				t.Errorf("tracker = %q", res.GetTracker())
			}
		})
	}
}

func idsOf(res *f10v1.FindTasksResponse) string {
	var ids []string
	for _, r := range res.GetTasks() {
		ids = append(ids, r.GetId())
	}

	return strings.Join(ids, " ") + "|" + res.GetUnread()
}

// What the tracker answered is known after, except a task of another repository.
func TestFindTasksRemembersWhatItRead(t *testing.T) {
	f := finding(t, "tracker:\n  kind: github\n  id: AB-###\n", map[string]string{"issue view 7 ": issue("7", "Seven")})

	if _, err := f.find("https://github.com/other/repo/issues/7", true); err != nil {
		t.Fatal(err)
	}

	if res, _ := f.find("AB-7", false); idsOf(res) != "|AB-7" {
		t.Errorf("another repository's issue was remembered: %q", idsOf(res))
	}

	if _, err := f.find("AB-7", true); err != nil {
		t.Fatal(err)
	}

	if res, _ := f.find("seven", false); idsOf(res) != "AB-7|" {
		t.Errorf("not remembered: %q", idsOf(res))
	}
}

// A prefix nobody declared is the project's own name, and holds the same way.
func TestFindTasksWithADerivedPrefix(t *testing.T) {
	f := finding(t, "tracker:\n  kind: github\n", nil)

	for _, query := range []string{"utf-8", "ABC-12"} {
		if res, err := f.find(query, false); err != nil || idsOf(res) != "|" {
			t.Errorf("%s = %q, %v, want words", query, idsOf(res), err)
		}
	}

	if res, err := f.find("#8", false); err != nil || !strings.HasSuffix(res.GetUnread(), "8") {
		t.Errorf("#8 = %q, %v", idsOf(res), err)
	}
}

func TestFindTasksInFiles(t *testing.T) {
	f := finding(t, "tracker:\n  kind: files\n  id: AB-###\n", nil)
	write(t, filepath.Join(f.dir, ".f10", "tasks", "3-three.md"), "# Three\n\nbody\n")

	if res, err := f.find("AB-3", true); err != nil || idsOf(res) != "AB-3|" || res.GetTracker() != "the task files" {
		t.Errorf("AB-3 = %v, %v", res, err)
	}

	if res, err := f.find("AB-4", true); err != nil || idsOf(res) != "|" {
		t.Errorf("a missing file = %v, %v", res, err)
	}
}

func TestSameAddress(t *testing.T) {
	const at = "https://gitlab.com/o/r/-/issues/8"

	for b, want := range map[string]bool{
		"https://GitLab.com/o/r/-/issues/8/?x=1#note": true,
		"https://gitlab.com/o/r/-/work_items/8":       true,
		"https://gitlab.com/o/r/-/issues/80":          false,
		"https://gitlab.com/o/other/-/work_items/8":   false,
		"": false,
	} {
		if got := sameAddress(at, b); got != want {
			t.Errorf("sameAddress(%q) = %v", b, got)
		}
	}
}

func TestNewTaskDefaults(t *testing.T) {
	const fm = "tracker:\n  kind: github\n  id: AB-###\n"

	for _, c := range []struct{ name, create, user, who, problem string }{
		{name: "no setting"},
		{name: "a name asks nobody", create: "  create: {assignee: bo}\n", who: "bo"},
		{name: "me", create: "  create: {assignee: me}\n", user: `{"login":"ann"}`, who: "ann"},
		{name: "signed out", create: "  create: {assignee: me}\n", user: "FAIL not logged in", problem: "not logged in"},
	} {
		gh := map[string]string{}
		if c.user != "" {
			gh["api user"] = c.user
		}

		f := finding(t, fm+c.create, gh)
		svc := &taskService{sup: &fakeSup{}}

		res, err := svc.GetNewTaskDefaults(t.Context(),
			connect.NewRequest(&f10v1.GetNewTaskDefaultsRequest{Project: f.dir}))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if m := res.Msg; m.GetAssignee() != c.who || (m.GetProblem() == "") != (c.problem == "") ||
			!strings.Contains(m.GetProblem(), c.problem) {
			t.Errorf("%s: %v", c.name, m)
		}
	}
}

func TestCreateTaskIsAssignedOrUnassigned(t *testing.T) {
	f := finding(t, "tracker:\n  kind: github\n  id: AB-###\n", nil)
	svc := &taskService{sup: &fakeSup{}}

	_, err := svc.CreateTask(t.Context(), connect.NewRequest(&f10v1.CreateTaskRequest{
		Project: f.dir, Title: "A", Assignee: "bo", Unassigned: true,
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || len(f.calls) > 0 {
		t.Errorf("err = %v, calls %q; want it refused before anything runs", err, f.calls)
	}
}

// A new task's warnings are its notes, and the id it prints is none.
func TestACreatedTasksWarningsAreItsNotes(t *testing.T) {
	f := finding(t, "tracker:\n  kind: github\n  id: AB-###\n", map[string]string{
		"issue create": "https://github.com/acme/widgets/issues/9\n", "issue view": "FAIL no answer",
	})

	res, err := (&taskService{sup: &fakeSup{}}).CreateTask(t.Context(), connect.NewRequest(&f10v1.CreateTaskRequest{
		Project: f.dir, Title: "A", Unassigned: true, Size: "small", SizeBy: "capture",
	}))
	if err != nil {
		t.Fatal(err)
	}

	m := res.Msg
	if len(m.GetNotes()) == 0 || strings.Join(m.GetNotes(), "\n")+"\n" != m.GetPrinted().GetStderr() {
		t.Errorf("notes = %q, printed %v", m.GetNotes(), m.GetPrinted())
	}
}
