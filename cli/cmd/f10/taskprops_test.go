package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Create passes the assignee and the milestone to the driver, and writes
// --after into the body's After: line, where the driver's flag comes from.
func TestTaskCreateNamedPropertiesThroughTheDriver(t *testing.T) {
	repo := createRepo(t, "echo 1043\n")

	_, _, err := runAppStdin(t, strings.NewReader("# Add the index\n\nbody\n"), "-C", repo, "task", "create",
		"--assignee", "ann", "--milestone", "v2", "--after", "FT-1041").streams()
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	storage := filepath.Join(repo, ".f10")

	if got, want := readFile(t, filepath.Join(storage, "args")),
		"create --assignee ann --milestone v2 --after 1041\n"; got != want {
		t.Errorf("driver args = %q, want %q", got, want)
	}

	if got, want := readFile(t, filepath.Join(storage, "stdin")),
		"# Add the index\n\nbody\n\nAfter: FT-1041\n"; got != want {
		t.Errorf("driver stdin = %q, want %q", got, want)
	}
}

// --after agreeing with the body changes nothing. One naming another task,
// a transient task or none is refused before the driver runs.
func TestTaskCreateAfterAgainstTheBody(t *testing.T) {
	doc := "# A\n\nAfter: FT-1041\n"
	repo := createRepo(t, "echo 1043\n")

	if _, _, err := runAppStdin(t, strings.NewReader(doc), "-C", repo, "task", "create", "--after",
		"1041").streams(); err != nil {
		t.Fatalf("the same task: %v", err)
	}

	if got := readFile(t, filepath.Join(repo, ".f10", "stdin")); got != doc {
		t.Errorf("driver stdin = %q, want the body as given", got)
	}

	for name, tc := range map[string]struct{ doc, after, want, why string }{
		"another task": {doc, "FT-7", "FT-1041", "nothing was created"},
		"none":         {"# A\n", "none", "no After: line to drop", "nothing was created"},
		"a transient":  {"# A\n", "FT-T1", "FT-T1", "a task kept only on this machine"},
	} {
		repo := createRepo(t, "echo 1043\n")

		_, _, err := runAppStdin(t, strings.NewReader(tc.doc), "-C", repo, "task", "create", "--after",
			tc.after).streams()
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%s: err = %v, want a refusal naming %q", name, err, tc.want)
		}

		if _, statErr := os.Stat(filepath.Join(repo, ".f10", "args")); statErr == nil {
			t.Errorf("%s: the driver ran", name)
		}
	}
}

// The milestone goes to the driver in an update of its own, after the other
// properties, so a driver that predates the flag refuses only the milestone.
func TestTaskUpdateMilestoneThroughTheDriver(t *testing.T) {
	log := "echo \"$@\" >> \"$here/log\"\n"

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"with a status": {
			[]string{"--status", "Done", "--milestone", "v2"},
			"update 12 --status Done\nupdate 12 --milestone v2\n",
		},
		"alone": {[]string{"--milestone", "v2"}, "update 12 --milestone v2\n"},
	} {
		repo := createRepo(t, log)

		_, _, err := runAppStdin(t, strings.NewReader(""),
			append([]string{"-C", repo, "task", "update", "FT-12"}, tc.args...)...).streams()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if got := readFile(t, filepath.Join(repo, ".f10", "log")); got != tc.want {
			t.Errorf("%s: driver calls = %q, want %q", name, got, tc.want)
		}
	}

	strict := "case \"$*\" in *--milestone*) echo 'flag provided but not defined: -milestone' >&2; exit 1 ;; esac\n"

	_, _, err := runAppStdin(t, strings.NewReader(""), "-C", createRepo(t, log+strict), "task", "update", "FT-12",
		"--status", "Done", "--milestone", "v2").streams()
	if err == nil || !strings.Contains(err.Error(), "-milestone") ||
		!strings.Contains(err.Error(), "the other properties were written, the milestone was not") {
		t.Errorf("strict driver: err = %v, want its error and that the status landed", err)
	}
}

// A kind that maps to no label is no write on a driver, which never runs
// with an update that sets nothing. A local task file keeps it as a key.
func TestTaskUpdateKindWithNoLabels(t *testing.T) {
	repo := createRepo(t, "echo ok\n")

	if _, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "update", "FT-12", "--kind",
		"feature").streams(); err != nil {
		t.Fatalf("update: %v", err)
	}

	if _, err := os.Stat(filepath.Join(repo, ".f10", "args")); err == nil {
		t.Error("the driver ran for a kind with no labels")
	}

	testkit.IsolateEnv(t)

	local := filepath.Join(testkit.Canonical(t, t.TempDir()), "winkle")
	if err := os.MkdirAll(local, 0o750); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, local, "init", "-q")

	for _, c := range []struct{ stdin, verb string }{{"# Base\n", "create"}, {"", "update"}} {
		args := []string{"-C", local, "task", c.verb}
		if c.verb == "update" {
			args = append(args, "WIN-1", "--kind", "feature")
		}

		if _, warn, err := runAppStdin(t, strings.NewReader(c.stdin), args...).streams(); err != nil {
			t.Fatalf("task %s: %v\n%s", c.verb, err, warn)
		}
	}

	if file := readFile(t, filepath.Join(local, ".f10", "tasks", "001-base.md")); !strings.Contains(file,
		"kind: feature") {
		t.Errorf("task file = %q, want the kind as a key", file)
	}
}

// A GitHub issue takes the milestone and the assignee at create. A --set
// key the repository does not name is dropped with a warning, and the issue
// is still created.
func TestTaskCreatePropertiesOnHostIssues(t *testing.T) {
	for name, script := range map[string]string{"no driver": "", "declined": "exit 3\n"} {
		repo, calls := hostRepo(t, script)

		out, warn, err := runAppStdin(t, strings.NewReader("# Add it\n\nbody\n"), "-C", repo, "task", "create",
			"--set", "Sprint=7", "--milestone", "v2", "--assignee", "ann").streams()
		if err != nil || out != "FT-12\n" {
			t.Fatalf("%s: create = %q, %v; want the id", name, out, err)
		}

		if !strings.Contains(warn,
			"a GitHub issue has no field for --set Sprint=7, so it was dropped; FT-12 was still created") ||
			strings.Contains(warn, "--milestone") || strings.Contains(warn, "--assignee") {
			t.Errorf("%s: stderr = %q, want the drop of --set alone", name, warn)
		}

		if got := readFile(t, calls); !strings.Contains(got,
			"issue create --title Add it --body body --assignee ann --milestone v2\n") {
			t.Errorf("%s: gh calls = %q, want the issue created with its assignee and milestone", name, got)
		}
	}
}

// typedGh makes hostRepo's gh one that knows issue types and blocked-by
// links, in a repository with GitHub's default types.
func typedGh(t *testing.T, calls string) {
	t.Helper()

	// the gh version is read once a process, and these tests share one
	hostops.ForgetStatuses()
	t.Cleanup(hostops.ForgetStatuses)

	gh := "#!/bin/sh\necho \"$@\" >> " + calls + "\n" +
		"case \"$*\" in\n" +
		"  --version) echo 'gh version 2.94.0 (2026-06-10)' ;;\n" +
		"  *issueTypes*) echo '{\"data\":{\"repository\":{\"issueTypes\":{\"nodes\":[" +
		"{\"name\":\"Bug\",\"isEnabled\":true},{\"name\":\"Feature\",\"isEnabled\":true}]}}}}' ;;\n" +
		"  *planningStatuses*) echo '{\"data\":{\"repository\":{\"planningStatuses\":{\"nodes\":[]}}}}' ;;\n" +
		"  *blockedBy) echo '{\"blockedBy\":{\"nodes\":[]}}' ;;\n" +
		"  'issue create'*) echo https://github.com/o/r/issues/12 ;;\n" +
		"  'issue view'*) echo '{\"url\":\"https://github.com/o/r/issues/12\",\"title\":\"FT-12: Add it\"}' ;;\n" +
		"esac\n"

	if err := os.WriteFile(
		filepath.Join(filepath.Dir(calls), "gh"),
		[]byte(gh),
		0o700,
	); err != nil {
		t.Fatal(err)
	}
}

// Where the repository has an issue type named as the kind, create files
// the kind as that type and leaves its label out. A kind with no such type
// keeps its label. The After: line also becomes a blocked-by link, written
// once the issue exists.
func TestTaskCreateFilesTheKindAsTheIssueType(t *testing.T) {
	repo, calls := hostRepo(t, "")
	typedGh(t, calls)

	out, warn, err := runAppStdin(t, strings.NewReader("# Add it\n\nbody\n\nAfter: FT-4\n"), "-C", repo,
		"task", "create", "--kind", "bug").streams()
	if err != nil || out != "FT-12\n" {
		t.Fatalf("create = %q, %v, stderr %q; want the id", out, err, warn)
	}

	got := readFile(t, calls)
	if !strings.Contains(got, " --type Bug\n") || strings.Contains(got, "--label bug") {
		t.Errorf("gh calls = %q, want the type and no bug label", got)
	}

	if !strings.Contains(got, "issue edit 12 --add-blocked-by 4\n") {
		t.Errorf("gh calls = %q, want the blocked-by link to the After: line's task", got)
	}

	if _, _, err := runAppStdin(t, strings.NewReader("# Tidy it\n\nbody\n"), "-C", repo,
		"task", "create", "--kind", "refactor").streams(); err != nil {
		t.Fatalf("refactor: %v", err)
	}

	if got := readFile(
		t,
		calls,
	); !strings.Contains(
		got,
		"issue create --title Tidy it --body body --label refactor\n",
	) {
		t.Errorf("gh calls = %q, want the refactor label where no such type exists", got)
	}
}

// A kind that adds no label still reaches a host that files it as a type,
// past a driver that declines update too.
func TestTaskUpdateKindReachesTheIssueType(t *testing.T) {
	for name, script := range map[string]string{"no driver": "", "declined": "exit 3\n"} {
		repo, calls := hostRepo(t, script)
		typedGh(t, calls)

		if _, warn, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "update", "FT-12", "--kind",
			"feature").streams(); err != nil {
			t.Fatalf("%s: update: %v, stderr %q", name, err, warn)
		}

		if got := readFile(t, calls); !strings.Contains(got, "issue edit 12 --type Feature\n") {
			t.Errorf("%s: gh calls = %q, want the type set", name, got)
		}
	}

	repo, calls := hostRepo(t, "")
	typedGh(t, calls)

	if _, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "update", "FT-12", "--milestone",
		"v2").streams(); err != nil {
		t.Fatalf("milestone: %v", err)
	}

	if got := readFile(t, calls); !strings.Contains(got, "issue edit 12 --milestone v2\n") {
		t.Errorf("gh calls = %q, want the milestone set", got)
	}
}

// An update of the host's issues drops --set with the same warning. One
// that sets nothing else writes nothing and still exits 0.
func TestTaskUpdateDropsPropertiesOnHostIssues(t *testing.T) {
	repo, calls := hostRepo(t, "")

	_, warn, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "update", "FT-12", "--set",
		"Sprint=7").streams()
	if err != nil {
		t.Fatalf("only dropped: %v", err)
	}

	if !strings.Contains(warn, "no field for --set Sprint=7, so it was dropped; the update set nothing else") {
		t.Errorf("stderr = %q, want the drop of --set", warn)
	}

	if got, _ := os.ReadFile(calls); strings.Contains(string(got), "issue view") ||
		strings.Contains(string(got), "issue edit") || strings.Contains(string(got), "--input") {
		t.Errorf("gh calls = %q, want no issue read or written", got)
	}

	_, warn, err = runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "update", "FT-12", "--status",
		"closed", "--set", "Sprint=7").streams()
	if err != nil || !strings.Contains(warn, "--set Sprint=7, so it was dropped; the task was still updated") {
		t.Errorf("with a status: %v, stderr %q", err, warn)
	}

	// a status alone neither reads nor renames the issue, the drop aside
	if got := readFile(t, calls); !strings.Contains(got, "issue close 12") || strings.Contains(got, "issue view") {
		t.Errorf("gh calls = %q, want the close and no read", got)
	}
}

// Local files write the assignee, the milestone, the kind and a --set key.
// Create and update both do, and neither warns.
func TestTaskPropertiesOnLocalFiles(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := filepath.Join(testkit.Canonical(t, t.TempDir()), "winkle")
	if err := os.MkdirAll(repo, 0o750); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "init", "-q")

	run := func(stdin string, args ...string) string {
		t.Helper()

		_, warn, err := runAppStdin(t, strings.NewReader(stdin),
			append([]string{"-C", repo, "task"}, args...)...).streams()
		if err != nil {
			t.Fatalf("task %s: %v\n%s", strings.Join(args, " "), err, warn)
		}

		return warn
	}

	run("# Base\n", "create")

	warn := run("# Read files\n", "create", "--assignee", "ann", "--milestone", "v2", "--kind", "bug", "--set",
		"Sprint=7", "--after", "WIN-1")
	if strings.Contains(warn, "dropped") {
		t.Errorf("create stderr = %q, want nothing dropped", warn)
	}

	path := filepath.Join(repo, ".f10", "tasks", "002-read-files.md")

	file := readFile(t, path)
	for _, want := range []string{
		"assignee: ann", "milestone: v2", "kind: bug", "labels: [bug]", "Sprint: 7", "After: WIN-1",
	} {
		if !strings.Contains(file, want) {
			t.Errorf("task file = %q, want %q", file, want)
		}
	}

	if warn := run("", "update", "WIN-2", "--milestone", "v3"); strings.Contains(warn, "dropped") ||
		!strings.Contains(readFile(t, path), "milestone: v3") {
		t.Errorf("update stderr = %q, want the milestone written alone", warn)
	}

	warn = run("", "update", "WIN-2", "--milestone", "v4", "--assignee", "bob", "--kind", "refactor")

	file = readFile(t, path)
	for _, want := range []string{"milestone: v4", "assignee: bob", "kind: refactor"} {
		if strings.Contains(warn, "dropped") || !strings.Contains(file, want) {
			t.Errorf("update stderr = %q, task file = %q, want %q", warn, file, want)
		}
	}

	out, _, err := runApp(t, "-C", repo, "task", "read", "WIN-2").streams()
	if err != nil || !strings.Contains(out, " · kind: refactor · milestone: v4 · ") {
		t.Errorf("read = %q, %v, want the kind and the milestone on the header", out, err)
	}
}

// On GitHub a --set key that names an issue field writes it: on create once
// the issue exists, on update with no read of the issue. A value that is no
// option is refused before anything is created or written.
func TestTaskSetWritesIssueFields(t *testing.T) {
	repo, calls := hostRepo(t, "")

	out, warn, err := runAppStdin(t, strings.NewReader("# Add it\n\nbody\n"), "-C", repo, "task", "create",
		"--set", "area=Docks", "--set", "Estimate=3.5", "--set", "Sprint=7").streams()
	if err != nil || out != "FT-12\n" {
		t.Fatalf("create = %q, %v; want the id", out, err)
	}

	if !strings.Contains(warn, "no field for --set Sprint=7, so it was dropped; FT-12 was still created") ||
		strings.Contains(warn, "Area") || strings.Contains(warn, "Estimate") {
		t.Errorf("create stderr = %q, want the drop of Sprint alone", warn)
	}

	created := readFile(t, calls)
	for _, wrote := range []string{
		`{"fieldId":"F_area","singleSelectOptionId":"O_docks"}`, `{"fieldId":"F_estimate","numberValue":3.5}`,
		`"issue":"I_12"`,
	} {
		if !strings.Contains(created, wrote) {
			t.Errorf("gh calls = %q, want the write to hold %s", created, wrote)
		}
	}

	if err := os.Remove(calls); err != nil {
		t.Fatal(err)
	}

	if _, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "update", "FT-12", "--set",
		"Crew=Day,Night").streams(); err != nil {
		t.Fatalf("update: %v", err)
	}

	got := readFile(t, calls)
	if !strings.Contains(got, `{"fieldId":"F_crew","multiSelectOptionIds":["O_day","O_night"]}`) ||
		strings.Contains(got, "issue view") || strings.Contains(got, "issue edit") {
		t.Errorf("gh calls = %q, want the field written with no read of the issue", got)
	}

	if err := os.Remove(calls); err != nil {
		t.Fatal(err)
	}

	for name, args := range map[string][]string{
		"create": {"task", "create", "--set", "Area=Pier"},
		"update": {"task", "update", "FT-12", "--set", "Area=Pier", "--label", "draft"},
	} {
		_, _, err := runAppStdin(t, strings.NewReader("# Add it\n\nbody\n"),
			append([]string{"-C", repo}, args...)...).streams()
		if err == nil ||
			!strings.Contains(
				err.Error(),
				`--set "Area=Pier" is not an option of "Area": its options are Docks, Yard`,
			) {
			t.Errorf("%s: err = %v, want the refused option", name, err)
		}
	}

	if got := readFile(t, calls); strings.Contains(got, "issue create") || strings.Contains(got, "issue edit") ||
		strings.Contains(got, "--input") {
		t.Errorf("gh calls = %q, want nothing created or written after a refused option", got)
	}
}

// The default assignee goes to the driver in an update of its own, for a
// subtask too. A named one goes in the create and an empty one nowhere.
func TestTaskCreateDefaultAssignee(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"by default":  {nil, "create\nme\nupdate 12 --assignee Ann Lee\n"},
		"a subtask":   {[]string{"--parent", "FT-7"}, "create --parent 7\nme\nupdate 12 --assignee Ann Lee\n"},
		"a flag wins": {[]string{"--assignee", "bo"}, "create --assignee bo\n"},
		"no one":      {[]string{"--assignee", ""}, "create\n"},
	} {
		repo := createRepo(t, "case \"$1\" in read|url|api-url) exit 3 ;; esac\necho \"$@\" >> \"$here/log\"\n"+
			"case \"$1\" in create) echo 12 ;; me) echo 'Ann Lee' ;; esac\n")

		md := "---\ntracker:\n  kind: notion\n  id: FT-###\n  create: {assignee: me}\n---\n# demo\n"
		if err := os.WriteFile(
			filepath.Join(repo, ".f10", "instructions", "project.md"),
			[]byte(md),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		out, _, err := runAppStdin(t, strings.NewReader("# Add it\n"),
			append([]string{"-C", repo, "task", "create"}, tc.args...)...).streams()
		if err != nil || out != "FT-12\n" {
			t.Fatalf("%s: create = %q, %v", name, out, err)
		}

		if got := readFile(t, filepath.Join(repo, ".f10", "log")); got != tc.want {
			t.Errorf("%s: driver calls = %q, want %q", name, got, tc.want)
		}
	}
}
