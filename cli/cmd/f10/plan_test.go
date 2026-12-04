package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A rider is read through its bundle's lead: the plan and the demo report
// are keyed by the lead, so naming the rider finds them.
func TestPlanAndDemoFollowARiderToItsLead(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-1/thing", "")
	testkit.Git(t, repo, "config", "branch.DM-1/thing.f10-tasks", "DM-2")
	t.Chdir(repo)

	for path, body := range map[string]string{
		filepath.Join(repo, ".f10", "plans", "DM-1.md"):            "# DM-1 plan\n",
		filepath.Join(repo, ".f10", "demo", "DM-1", "report.html"): "<html></html>",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if out, err := runApp(t, "plan", "read", "DM-2").outErr(); err != nil || !strings.Contains(out, "DM-1 plan") {
		t.Errorf("plan read DM-2 = %q, %v; want the lead's plan", out, err)
	}

	if out, err := runApp(t, "demo", "open", "--link", "DM-2").outErr(); err != nil ||
		!strings.Contains(out, filepath.Join("DM-1", "report.html")) {
		t.Errorf("demo open DM-2 = %q, %v; want the lead's report", out, err)
	}
}

// A demo published without a local page leaves its url in report.url, and
// demo open reads it; the local page wins when both exist, since it needs
// no sign-in.
func TestDemoOpenFindsThePublishedURL(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-3/thing", "")
	t.Chdir(repo)

	dir := filepath.Join(repo, ".f10", "demo", "DM-3")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	html, url := filepath.Join(dir, "report.html"), filepath.Join(dir, "report.url")

	if _, err := runApp(t, "demo", "open", "--link", "DM-3").outErr(); err == nil ||
		!strings.Contains(err.Error(), html) || !strings.Contains(err.Error(), url) {
		t.Errorf("demo open with no report = %v; want an error naming both files", err)
	}

	if err := os.WriteFile(url, []byte("https://example.test/page\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if out, err := runApp(t, "demo", "open", "--link", "DM-3").outErr(); err != nil ||
		strings.TrimSpace(out) != "https://example.test/page" {
		t.Errorf("demo open with report.url = %q, %v; want the url", out, err)
	}

	if err := os.WriteFile(html, []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}

	if out, err := runApp(t, "demo", "open", "--link", "DM-3").outErr(); err != nil ||
		!strings.Contains(out, html) {
		t.Errorf("demo open with both = %q, %v; want the local page", out, err)
	}
}
