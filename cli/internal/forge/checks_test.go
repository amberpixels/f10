package forge

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const ghChecks = "gh api graphql --paginate -f query=" + HeadChecksQuery + " -F owner={owner} -F name={repo} -F number=9"

func rollup(contexts string) string {
	return `{"data":{"repository":{"pullRequest":{"prev":{"nodes":[]},"head":{"nodes":[{"commit":{"oid":"h3ad",` +
		`"statusCheckRollup":{"contexts":{"nodes":[` + contexts + `]}}}}]}}}}}`
}

const (
	lintFailed = `{"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE",` +
		`"detailsUrl":"https://ci/lint","isRequired":false}`
	testRunning = `{"__typename":"CheckRun","name":"test","status":"IN_PROGRESS","conclusion":"",` +
		`"detailsUrl":"https://ci/test","isRequired":true}`
	buildPassed = `{"__typename":"CheckRun","name":"build","status":"COMPLETED","conclusion":"SUCCESS",` +
		`"isRequired":true}`
	docsSkipped = `{"__typename":"CheckRun","name":"docs","status":"COMPLETED","conclusion":"SKIPPED","isRequired":false}`
	deployError = `{"__typename":"StatusContext","context":"deploy","state":"ERROR","targetUrl":"https://ci/deploy",` +
		`"isRequired":false}`
	statusPending = `{"__typename":"StatusContext","context":"ext","state":"EXPECTED","isRequired":false}`
)

// The required checks count when the target branch declares any, else all
// of them: a red check outside a declared required set merges.
func TestHeadChecksOnGitHub(t *testing.T) {
	for _, c := range []struct {
		name, contexts, state string
		required              bool
		failed, running       string
	}{
		{"none", ``, "", false, "", ""},
		{"green", buildPassed + "," + docsSkipped, Green, true, "", ""},
		{"required only", buildPassed + "," + lintFailed, Green, true, "", ""},
		{"all when none required", lintFailed + "," + docsSkipped, Red, false, "lint", ""},
		{"red beats pending", lintFailed + "," + statusPending, Red, false, "lint", "ext"},
		{"required pending", buildPassed + "," + testRunning + "," + lintFailed, Pending, true, "", "test"},
		{"status context", deployError, Red, false, "deploy", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			script(t, map[string]string{ghChecks: rollup(c.contexts)})

			got, err := Host{Name: "gh"}.HeadChecks(t.Context(), PR{Number: 9, HeadSHA: "old"})
			if err != nil {
				t.Fatal(err)
			}

			if got.State != c.state || got.Required != c.required || got.SHA != "h3ad" ||
				Names(got.Failed) != c.failed || Names(got.Running) != c.running {
				t.Errorf("HeadChecks = %+v, want %s required=%v failed %q running %q",
					got, c.state, c.required, c.failed, c.running)
			}
		})
	}
}

// The checks began when the first of the counted ones did.
func TestHeadChecksStart(t *testing.T) {
	const run = `{"__typename":"CheckRun","name":"%s","status":"IN_PROGRESS","isRequired":%t,"startedAt":%s}`

	contexts := strings.Join([]string{
		fmt.Sprintf(run, "late", true, `"2026-12-31T08:05:00Z"`),
		fmt.Sprintf(run, "first", true, `"2026-12-31T08:02:00Z"`),
		fmt.Sprintf(run, "not started", true, `null`),
		fmt.Sprintf(run, "not counted", false, `"2026-12-31T07:00:00Z"`),
	}, ",")
	script(t, map[string]string{ghChecks: rollup(contexts)})

	got, err := Host{Name: "gh"}.HeadChecks(t.Context(), PR{Number: 9})
	if want := time.Date(2026, 12, 31, 8, 2, 0, 0, time.UTC); err != nil || !got.Started.Equal(want) {
		t.Errorf("started = %v, %v; want %v", got.Started, err, want)
	}
}

func TestHeadChecksKeepsTheLogURL(t *testing.T) {
	script(t, map[string]string{ghChecks: rollup(lintFailed + "," + deployError)})

	got, err := Host{Name: "gh"}.HeadChecks(t.Context(), PR{Number: 9})
	if err != nil || len(got.Failed) != 2 || got.Failed[0].URL != "https://ci/lint" ||
		got.Failed[1].URL != "https://ci/deploy" {
		t.Errorf("HeadChecks = %+v, %v; want each failed check with its url", got, err)
	}
}

// A commit with no rollup has no checks: the PR's own head stands.
func TestHeadChecksWithNoRollup(t *testing.T) {
	script(t, map[string]string{
		ghChecks: `{"data":{"repository":{"pullRequest":{"prev":{"nodes":[{"commit":{"statusCheckRollup":null}},` +
			`{"commit":{"statusCheckRollup":null}}]},"head":{"nodes":[{"commit":{"oid":"h3ad","statusCheckRollup":null}}]}}}}}`,
	})

	got, err := Host{Name: "gh"}.HeadChecks(t.Context(), PR{Number: 9})
	if err != nil || got.State != "" || got.SHA != "h3ad" {
		t.Errorf("HeadChecks = %+v, %v; want no checks on h3ad", got, err)
	}
}

// gh prints a page per document: a red check on the second page counts.
func TestHeadChecksReadsEveryPage(t *testing.T) {
	script(t, map[string]string{ghChecks: rollup(docsSkipped) + "\n" + rollup(lintFailed)})

	got, err := Host{Name: "gh"}.HeadChecks(t.Context(), PR{Number: 9})
	if err != nil || got.State != Red || Names(got.Failed) != "lint" {
		t.Errorf("HeadChecks = %+v, %v; want red from the second page", got, err)
	}
}

// A head with no checks whose previous commit had some has CI still to
// start: it is pending, never merged as a repository with none.
func TestHeadChecksBeforeCIStarts(t *testing.T) {
	script(t, map[string]string{
		ghChecks: `{"data":{"repository":{"pullRequest":{"prev":{"nodes":[{"commit":{"statusCheckRollup":{"state":"SUCCESS"}}},` +
			`{"commit":{"statusCheckRollup":null}}]},"head":{"nodes":[{"commit":{"oid":"h3ad","statusCheckRollup":null}}]}}}}}`,
	})

	got, err := Host{Name: "gh"}.HeadChecks(t.Context(), PR{Number: 9})
	if err != nil || got.State != Pending || got.SHA != "h3ad" {
		t.Errorf("HeadChecks = %+v, %v; want pending on h3ad", got, err)
	}

	for name, mr := range map[string]string{
		"older head pipeline": `{"sha":"h3ad","head_pipeline":{"id":5,"sha":"old","status":"success"}}`,
		"no head pipeline":    `{"sha":"h3ad","head_pipeline":null,"pipeline":{"id":5}}`,
	} {
		script(t, map[string]string{"glab mr view GH-1 -F json": mr})

		got, err := Host{Name: "glab"}.HeadChecks(t.Context(), PR{Number: 4, Head: "GH-1"})
		if err != nil || got.State != Pending || got.SHA != "h3ad" {
			t.Errorf("%s: HeadChecks = %+v, %v; want pending on h3ad", name, got, err)
		}
	}
}

// GitLab's head pipeline decides; a job allowed to fail is never named.
func TestHeadChecksOnGitLab(t *testing.T) {
	for _, c := range []struct {
		name, status, state, failed, running string
	}{
		{"green", "success", Green, "", ""},
		{"failed", "failed", Red, "lint", ""},
		{"running", "running", Pending, "", "test"},
		{"skipped", "skipped", Green, "", ""},
		{"manual", "manual", Green, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			script(t, map[string]string{
				"glab mr view GH-1 -F json": `{"sha":"h3ad","head_pipeline":{"id":5,"sha":"h3ad","status":"` + c.status + `"}}`,
				"glab api --paginate projects/:fullpath/pipelines/5/jobs?per_page=100": `[
				  {"name":"lint","status":"failed","web_url":"https://gl/lint"},
				  {"name":"flaky","status":"failed","allow_failure":true},
				  {"name":"test","status":"` + map[bool]string{true: "running", false: "success"}[c.status == "running"] + `"},
				  {"name":"deploy","status":"manual"}]`,
			})

			got, err := Host{Name: "glab"}.HeadChecks(t.Context(), PR{Number: 4, Head: "GH-1"})
			if err != nil {
				t.Fatal(err)
			}

			if got.State != c.state || got.SHA != "h3ad" || Names(got.Running) != c.running ||
				(c.state == Red && Names(got.Failed) != c.failed) {
				t.Errorf("HeadChecks = %+v, want %s failed %q running %q", got, c.state, c.failed, c.running)
			}
		})
	}
}

func TestHeadChecksWithNoPipeline(t *testing.T) {
	script(t, map[string]string{"glab mr view GH-1 -F json": `{"sha":"h3ad","head_pipeline":null}`})

	got, err := Host{Name: "glab"}.HeadChecks(t.Context(), PR{Number: 4, Head: "GH-1"})
	if err != nil || got.State != "" || got.SHA != "h3ad" {
		t.Errorf("HeadChecks = %+v, %v; want no checks", got, err)
	}
}

// --brief is one line ship reads beside its badge.
func TestChecksLine(t *testing.T) {
	for want, hc := range map[string]HeadChecks{
		"checks: red (lint, test)": {State: Red, Failed: []Check{{Name: "lint"}, {Name: "test"}}},
		"checks: pending (build)":  {State: Pending, Running: []Check{{Name: "build"}}},
		"checks: green":            {State: Green},
		"checks: none":             {},
	} {
		if got := ChecksLine(hc); got != want {
			t.Errorf("ChecksLine = %q, want %q", got, want)
		}
	}
}
