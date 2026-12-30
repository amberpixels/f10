package forge

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// Every phrase either CLI uses for a missing item reads as ErrNotFound, and
// the error text stays the CLI's own words behind its name.
func TestRunClassifiesNotFound(t *testing.T) {
	for _, c := range []struct {
		cli, stderr string
		missing     bool
	}{
		{"gh", "GraphQL: Could not resolve to a PullRequest with the number of 85. (repository.pullRequest)", true},
		{"gh", "GraphQL: Could not resolve to an Issue with the number of 7. (repository.issue)", true},
		{"gh", "GraphQL: Could not resolve to an issue or pull request with the number of 999999. (repository.issue)", true},
		{"gh", "no pull requests found for branch \"x\"", true},
		{"gh", "gh: Not Found (HTTP 404)", true},
		{"glab", "no open merge request available for \"x\"", true},
		{"glab", "GET https://gitlab.com/api/v4/projects/1/merge_requests/9: 404 Not Found", true},
		{"gh", "To get started with GitHub CLI, please run:  gh auth login", false},
		{"glab", "connection refused", false},
	} {
		script(t, map[string]string{c.cli + " pr view 9": "FAIL " + c.stderr})

		_, err := Host{Name: c.cli}.run(context.Background(), "pr", "view", "9")

		if got := errors.Is(err, ErrNotFound); got != c.missing {
			t.Errorf("%s %q: ErrNotFound = %v, want %v", c.cli, c.stderr, got, c.missing)
		}

		if want := c.cli + ": " + c.stderr; err == nil || err.Error() != want {
			t.Errorf("error text = %v, want %q", err, want)
		}

		var he *Error
		if !errors.As(err, &he) || he.Code != 1 {
			t.Errorf("%v is not a *Error with the exit code", err)
		}
	}
}

// A 5xx is retried once where the host opts in, and never otherwise; a 404
// is never retried.
func TestRunRetriesTransientOnce(t *testing.T) {
	seam.Swap(t, &RetryPause, 0)

	for _, c := range []struct {
		name    string
		retry   bool
		answers []string
		calls   int
		ok      bool
	}{
		{"504 then success", true, []string{"FAIL gh: HTTP 504", "[]"}, 2, true},
		{"two 504s", true, []string{"FAIL gh: HTTP 504", "FAIL gh: HTTP 504"}, 2, false},
		{"404", true, []string{"FAIL gh: Not Found (HTTP 404)"}, 1, false},
		{"opted out", false, []string{"FAIL gh: HTTP 502", "[]"}, 1, false},
		{"glab 503", true, []string{"FAIL GET https://x: 503 Service Unavailable", "[]"}, 2, true},
	} {
		calls := 0

		seam.Swap(t, &shell.Capture, func(_ context.Context, _, _ string, _ ...string) (shell.Result, error) {
			out := c.answers[min(calls, len(c.answers)-1)]
			calls++

			if rest, failed := strings.CutPrefix(out, "FAIL "); failed {
				return shell.Result{Code: 1, Stderr: rest}, nil
			}

			return shell.Result{Stdout: out}, nil
		})

		_, err := Host{Name: "gh", RetryTransient: c.retry}.run(t.Context(), "api", "x")

		if calls != c.calls || (err == nil) != c.ok {
			t.Errorf("%s: %d calls, err %v; want %d calls, ok %v", c.name, calls, err, c.calls, c.ok)
		}

		if c.name == "two 504s" && !errors.Is(err, ErrTransient) {
			t.Errorf("%s: %v is not ErrTransient", c.name, err)
		}
	}
}

// Only gh's own wording for a missing label reads as ErrMissingLabel, with
// the label's name. glab creates a label it lacks, so none of its output may.
func TestRunClassifiesMissingLabel(t *testing.T) {
	for _, c := range []struct {
		cli, stderr, label string
	}{
		{"gh", "could not add label: 'refactor' not found", "refactor"},
		{"gh", "could not add label: 'Tech Debt' not found", "Tech Debt"},
		{"gh", "gh: Not Found (HTTP 404)", ""},
		{"gh", "HTTP 403: Resource not accessible (label 'refactor')", ""},
		{"glab", "POST https://gitlab.com/api/v4/projects/1/issues: 404 Not Found", ""},
		{"glab", "label 'refactor' not found in project", ""},
	} {
		script(t, map[string]string{c.cli + " issue create": "FAIL " + c.stderr})

		_, err := Host{Name: c.cli}.run(context.Background(), "issue", "create")

		if got := MissingLabel(err); got != c.label || errors.Is(err, ErrMissingLabel) != (c.label != "") {
			t.Errorf("%s %q: MissingLabel = %q, want %q", c.cli, c.stderr, got, c.label)
		}
	}

	if MissingLabel(errors.New("could not add label: 'refactor' not found")) != "" {
		t.Error("an error forge did not classify named a missing label")
	}
}

// Both hosts' wording for a limit reads as ErrRateLimited: the primary one,
// a secondary one and a bare 429.
func TestRunClassifiesRateLimit(t *testing.T) {
	for _, c := range []struct {
		cli, stderr string
		limited     bool
	}{
		{"gh", "GraphQL: API rate limit exceeded for user ID 1. (HTTP 403)", true},
		{"gh", "GraphQL: API rate limit already exceeded for user ID 1.", true},
		{"gh", "gh: You have exceeded a secondary rate limit. Please wait a few minutes. (HTTP 403)", true},
		{"gh", "gh: Too Many Requests (HTTP 429)", true},
		{"glab", "GET https://gitlab.com/api/v4/projects/1: 429 Too Many Requests", true},
		{"gh", "gh: Forbidden (HTTP 403)", false},
		{"glab", "connection refused", false},
	} {
		script(t, map[string]string{c.cli + " pr view 9": "FAIL " + c.stderr})

		_, err := Host{Name: c.cli}.run(context.Background(), "pr", "view", "9")

		if got := errors.Is(err, ErrRateLimited); got != c.limited {
			t.Errorf("%s %q: ErrRateLimited = %v, want %v", c.cli, c.stderr, got, c.limited)
		}
	}
}
