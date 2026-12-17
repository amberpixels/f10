package taskwrite_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// driverTarget is a Notion project reached through a driver the fakes answer.
func driverTarget(t *testing.T) (*testkit.Fakes, *target.Target) {
	t.Helper()

	f := testkit.NewFakes(t)
	f.AnswerWrites()

	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	f.Fail("driver url 12", shell.Result{Code: trackerdriver.ExitUnsupported})
	f.Fail("driver api-url 12", shell.Result{Code: trackerdriver.ExitUnsupported})

	return f, tg
}

func createRefactor(t *testing.T, tg *target.Target) (string, error) {
	t.Helper()

	p := hostops.Props{}

	fallback, err := taskwrite.ApplyKind(tg.Effective, &p, "refactor", true)
	if err != nil {
		t.Fatal(err)
	}

	var warn bytes.Buffer

	n := taskwrite.New{Doc: "# Add it\n", Props: p, KindFallback: fallback}
	_, _, err = taskwrite.Create(t.Context(), &warn, tg, n)

	return warn.String(), err
}

// A tracker whose labels are a closed set refuses the built-in kind label
// f10 made up, so the task is created with no kind and one warning.
func TestCreateDropsARefusedBuiltinKindLabel(t *testing.T) {
	f, tg := driverTarget(t)

	f.Fail("driver create --label refactor",
		shell.Result{Code: trackerdriver.ExitNotWritten, Stderr: `--label "refactor" is not an option of "Tags"`})
	f.Script("driver create", "12\n")

	warn, err := createRefactor(t, tg)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	if !f.Called("driver create") || strings.Count(warn, "\n") != 1 || !strings.Contains(warn, "tracker.kinds") {
		t.Errorf("warn = %q, want one line naming tracker.kinds", warn)
	}
}

// An exit 4 that names no kind label (a rate limit, a missing title) is
// returned as it is: retrying it would drop the kind on a tracker that takes it.
func TestCreateKeepsAnUnrelatedRefusal(t *testing.T) {
	f, tg := driverTarget(t)

	f.Fail("driver create --label refactor",
		shell.Result{Code: trackerdriver.ExitNotWritten, Stderr: "429: rate limited; retry the refactoring later"})
	f.Script("driver create", "12\n")

	if _, err := createRefactor(t, tg); err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Errorf("err = %v, want the rate limit", err)
	}

	if countCalls(f, "driver create") != 1 {
		t.Errorf("calls = %q, want one create", f.Calls)
	}
}

// A label the project declared is its own choice: a tracker refusing it is a
// config error the user must see, never a silent drop.
func TestCreateKeepsADeclaredKindLabelRefusal(t *testing.T) {
	f, tg := driverTarget(t)
	tg.Effective.TrackerKinds = map[string][]string{"refactor": {"Tech Debt"}}

	f.Fail("driver create --label Tech Debt",
		shell.Result{Code: trackerdriver.ExitNotWritten, Stderr: `--label "Tech Debt" is not an option of "Tags"`})

	if _, err := createRefactor(t, tg); err == nil || countCalls(f, "driver create") != 1 {
		t.Errorf("err = %v, calls %q; want the refusal and one create", err, f.Calls)
	}
}

// A declared mapping is sent as it is.
func TestCreateSendsADeclaredKindLabel(t *testing.T) {
	f, tg := driverTarget(t)
	tg.Effective.TrackerKinds = map[string][]string{"refactor": {"Technical Debt"}}

	f.Script("driver create --label Technical Debt", "12\n")

	if warn, err := createRefactor(t, tg); err != nil || warn != "" {
		t.Errorf("create = %q, %v; want no warning", warn, err)
	}
}

func countCalls(f *testkit.Fakes, prefix string) int {
	n := 0

	for _, c := range f.Calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}

	return n
}

// A driver that gives the API's address has it recorded with the new task.
func TestCreateRecordsTheAPIURL(t *testing.T) {
	f, tg := driverTarget(t)

	f.Script("driver create", "12\n")
	f.Script("driver api-url 12", "https://api.example.com/pages/abc12\n")

	_, k, err := taskwrite.Create(t.Context(), &bytes.Buffer{}, tg, taskwrite.New{Doc: "# Add it\n"})
	if err != nil || k.APIURL != "https://api.example.com/pages/abc12" {
		t.Errorf("create = %+v, %v; want the api url", k, err)
	}
}

// ghTarget is a GitHub-tracked project with no driver, so a create is
// `gh issue create`.
func ghTarget(t *testing.T) (*testkit.Fakes, *target.Target) {
	t.Helper()

	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	return f, tg
}

// gh checks its labels before it writes, so a missing built-in kind label
// wrote nothing: the issue is created without it, with one warning.
func TestCreateDropsAMissingBuiltinKindLabelOnGitHub(t *testing.T) {
	f, tg := ghTarget(t)

	f.Fail("gh issue create --title Add it --body  --label refactor",
		shell.Result{Code: 1, Stderr: "could not add label: 'refactor' not found"})
	f.Script("gh issue create --title Add it --body ", "https://github.com/o/r/issues/12\n")

	warn, err := createRefactor(t, tg)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	if strings.Count(warn, "\n") != 1 || !strings.Contains(warn, "tracker.kinds") {
		t.Errorf("warn = %q, want one line naming tracker.kinds", warn)
	}
}

// Any other gh failure may have written the issue, so it is returned with
// the may-exist warning and never retried.
func TestCreateKeepsAnUnrelatedGitHubFailure(t *testing.T) {
	f, tg := ghTarget(t)

	f.Fail("gh issue create --title Add it --body  --label refactor",
		shell.Result{Code: 1, Stderr: "HTTP 403: Resource not accessible by integration (label 'refactor')"})

	_, err := createRefactor(t, tg)
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), tasksource.MayExist) {
		t.Errorf("err = %v, want the 403 and the may-exist warning", err)
	}

	if countCalls(f, "gh issue create") != 1 {
		t.Errorf("calls = %q, want one create", f.Calls)
	}
}

// A declared label gh lacks is a settings mistake: the create fails, with no
// retry and no may-exist warning, since gh wrote nothing.
func TestCreateKeepsADeclaredMissingLabelOnGitHub(t *testing.T) {
	f, tg := ghTarget(t)
	tg.Effective.TrackerKinds = map[string][]string{"refactor": {"tech-debt"}}

	f.Fail("gh issue create --title Add it --body  --label tech-debt",
		shell.Result{Code: 1, Stderr: "could not add label: 'tech-debt' not found"})

	_, err := createRefactor(t, tg)
	if err == nil || strings.Contains(err.Error(), tasksource.MayExist) || countCalls(f, "gh issue create") != 1 {
		t.Errorf("err = %v, calls %q; want the refusal alone and one create", err, f.Calls)
	}
}
