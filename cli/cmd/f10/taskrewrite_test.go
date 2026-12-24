package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/callout"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

var tokenRE = regexp.MustCompile(`--approved (\S+)` + "`")

// A rewriter runs the task verbs of one checkout.
type rewriter struct {
	t    *testing.T
	repo string
}

func (r rewriter) run(stdin string, args ...string) (string, string, error) {
	r.t.Helper()

	return runAppStdin(r.t, strings.NewReader(stdin), append([]string{"-C", r.repo, "task"}, args...)...).streams()
}

func (r rewriter) must(stdin string, args ...string) (string, string) {
	r.t.Helper()

	out, warn, err := r.run(stdin, args...)
	if err != nil {
		r.t.Fatalf("task %s: %v\n%s", strings.Join(args, " "), err, warn)
	}

	return out, warn
}

// preview is the text shown and its token.
func (r rewriter) preview(id, text string) (string, string, string) {
	r.t.Helper()

	out, warn := r.must(text, "rewrite", id, "--preview")

	m := tokenRE.FindStringSubmatch(warn)
	if m == nil {
		r.t.Fatalf("no token in %q", warn)
	}

	return out, m[1], warn
}

// issueRepo is a GitHub checkout whose issue 12 lives in a file, so an edit
// changes what the next read gives.
func issueRepo(t *testing.T, driver, state string) (rewriter, func() string, func(string)) {
	t.Helper()

	repo, calls := hostRepo(t, driver)
	dir := filepath.Dir(calls)
	store := filepath.Join(dir, "issue.json")

	set := func(body string) {
		t.Helper()

		data, err := json.Marshal(map[string]any{
			"number": 12, "title": "FT-12: Ship it", "state": state, "body": body,
			"url": "https://github.com/o/r/issues/12",
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(store, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set(original)

	edited := filepath.Join(dir, "edited")
	gh := "#!/bin/sh\necho \"$@\" >> " + calls + "\n" +
		"case \"$1 $2\" in \"issue view\") cat " + store + " ;; \"issue edit\") printf '%s' \"$5\" > " + edited +
		" ;; api*) echo '[]' ;; esac\n"

	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o700); err != nil {
		t.Fatal(err)
	}

	written := func() string {
		data, err := os.ReadFile(edited)
		if err != nil {
			return ""
		}

		return string(data)
	}

	return rewriter{t, repo}, written, set
}

const original = "Users ask for this.\n\n![shot](https://x.example/a.png)\n\n- [ ] first\n\nAfter: FT-4"

// The text written is the text previewed, with the original word for word in
// the callout and the After: line last; a second rewrite keeps that original.
func TestTaskRewriteOnHostIssues(t *testing.T) {
	for name, driver := range map[string]string{"no driver": "", "declined": "exit 3\n"} {
		r, written, set := issueRepo(t, driver, "OPEN")

		shown, token, _ := r.preview("FT-12", "Build a cache.\n\nSee [notes](https://x.example/n).\n\n- [ ] warm it\n")
		if written() != "" {
			t.Fatalf("%s: a preview wrote %q", name, written())
		}

		r.must("Build a cache.\n\nSee [notes](https://x.example/n).\n\n- [ ] warm it\n",
			"rewrite", "FT-12", "--approved", token)

		first := written()
		if first == "" || first != shown {
			t.Fatalf("%s: wrote %q, want the preview %q", name, first, shown)
		}

		got, ok, err := callout.Split(first)
		if err != nil || !ok || got.Original != original || !strings.HasSuffix(first, "warm it\n\nAfter: FT-4\n") {
			t.Errorf("%s: wrote\n%s", name, first)
		}

		set(first)

		if doc, _ := r.must("", "read", "FT-12"); !strings.Contains(doc, original) ||
			!strings.Contains(doc, "Build a cache.") {
			t.Errorf("%s: read = %q, want both parts", name, doc)
		}

		// what only the replaced text held is named before it goes
		_, token, warn := r.preview("FT-12", "Build nothing.")
		if !strings.Contains(warn, "https://x.example/n") || !strings.Contains(warn, "warm it") ||
			strings.Contains(warn, "a.png") {
			t.Errorf("%s: warnings = %q", name, warn)
		}

		r.must("Build nothing.", "rewrite", "FT-12", "--approved", token)

		second := written()
		if got, _, _ := callout.Split(
			second,
		); got.Original != original ||
			strings.Count(second, callout.Heading) != 1 ||
			strings.Contains(second, "Build a cache.") {
			t.Errorf("%s: second rewrite wrote\n%s", name, second)
		}
	}
}

func TestTaskRewriteRefusals(t *testing.T) {
	r, written, set := issueRepo(t, "", "OPEN")
	_, token, _ := r.preview("FT-12", "New.")

	refuse := func(name, want, stdin string, args ...string) {
		t.Helper()

		_, _, err := r.run(stdin, append([]string{"rewrite", "FT-12"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}

		if written() != "" {
			t.Errorf("%s: wrote %q", name, written())
		}
	}

	refuse("no flag", "--preview first", "New.")
	refuse("both flags", "--preview first", "New.", "--preview", "--approved", token)
	refuse("empty", "empty", " \n", "--preview")
	refuse("another text", "not the text the preview showed", "Newer.", "--approved", token)
	refuse("another base", "task update --after FT-5", "New.\n\nAfter: FT-5", "--preview")
	refuse("a transient id", "FT-T3", "As FT-T3 says.", "--preview")

	set(original + "\n\nAn edit.")
	refuse("edited meanwhile", "text changed since", "New.", "--approved", token)

	refuse("another base with a note", "task update --after FT-5", "New.\n\nAfter: FT-5 (first)", "--preview")

	set("New base-less text.")
	refuse("a base it does not have", "task update --after FT-4", "New.\n\nAfter: FT-4", "--preview")

	broken, _ := callout.Compose("old", "new", false)
	set(strings.Replace(broken, "</details>", "", 1))
	refuse("a broken callout", "can no longer be read", "New.", "--preview")

	r, written, _ = issueRepo(t, "", "CLOSED")
	refuse("closed", "is closed", "New.", "--preview")
}

// The same base may be repeated in the new text, and is written once.
func TestTaskRewriteRepeatedAfter(t *testing.T) {
	r, _, _ := issueRepo(t, "", "OPEN")

	shown, _, _ := r.preview("FT-12", "New.\n\nAfter: FT-4")
	if !strings.HasSuffix(shown, "</details>\n\nNew.\n\nAfter: FT-4\n") {
		t.Errorf("preview =\n%s", shown)
	}
}

// Plan and ship read a base off a line with a note after the id, so the
// line stays whole.
func TestTaskRewriteKeepsANotedAfter(t *testing.T) {
	r, _, set := issueRepo(t, "", "OPEN")
	set("Old.\n\nAfter: FT-4 (merged first)")

	for _, text := range []string{"New.", "New.\n\nAfter: FT-4"} {
		if shown, _, _ := r.preview("FT-12", text); !strings.HasSuffix(shown, "New.\n\nAfter: FT-4 (merged first)\n") {
			t.Errorf("preview =\n%s", shown)
		}
	}
}

// Whole addresses and items are compared, so one that only looks kept is
// still named.
func TestTaskRewriteNamesNearMisses(t *testing.T) {
	r, _, set := issueRepo(t, "", "OPEN")

	first, err := callout.Compose("Old.\n\n- [ ] ship it",
		"See https://x.example/i/85.\n\n- [ ] add tests\n- [ ] ship it\n- [ ] keep", false)
	if err != nil {
		t.Fatal(err)
	}

	set(first)

	_, _, warn := r.preview("FT-12", "See https://x.example/i/859. We add tests later.\n\n- [x] keep")
	if strings.Count(warn, "drops: ") != 2 || !strings.Contains(warn, "drops: https://x.example/i/85\n") ||
		!strings.Contains(warn, "drops: add tests\n") {
		t.Errorf("warnings = %q", warn)
	}
}

// A driver has no verb for it, so the caller posts a comment instead.
func TestTaskRewriteOnADriverTracker(t *testing.T) {
	for name, script := range map[string]string{"no driver": "", "driver": "echo ok\n"} {
		r := rewriter{t, createRepo(t, script)}

		_, _, err := r.run("New.", "rewrite", "FT-12", "--preview")
		if testkit.ExitCode(err) != ui.ExitDeclined || !strings.Contains(err.Error(), "nothing was written") ||
			!strings.Contains(err.Error(), "task comment") || strings.Contains(err.Error(), "adapter") {
			t.Errorf("%s: err = %v, want exit %d", name, err, ui.ExitDeclined)
		}

		if _, statErr := os.Stat(filepath.Join(r.repo, ".f10", "args")); statErr == nil {
			t.Errorf("%s: the driver was asked to write", name)
		}
	}
}

// A task file keeps its title, properties, parent and comments, and holds
// the original as a quote.
func TestTaskRewriteOnFiles(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := filepath.Join(testkit.Canonical(t, t.TempDir()), "winkle")
	if err := os.MkdirAll(repo, 0o750); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "init", "-q")

	r := rewriter{t, repo}
	r.must("# Ship the tracker\n", "create")
	r.must("# Read files\n\nBody.\n", "create", "--parent", "WIN-1", "--priority", "high")
	r.must("looks right\n", "comment", "WIN-2")

	_, token, _ := r.preview("WIN-2", "Read them twice.")
	r.must("Read them twice.", "rewrite", "WIN-2", "--approved", token)

	text := readFile(t, filepath.Join(repo, ".f10", "tasks", "002-read-files.md"))
	want := "# Read files\n\n> **" + callout.Heading + "**\n>\n> Body.\n>\n> Parent: WIN-1\n\n" +
		"Read them twice.\n\nParent: WIN-1\n\n## Comments\n"

	if !strings.Contains(text, want) || !strings.Contains(text, "priority: high") ||
		!strings.Contains(text, "looks right") {
		t.Errorf("file =\n%s\nwant it to hold\n%s", text, want)
	}

	if kids, _ := r.must("", "children", "WIN-1", "--plain"); !strings.Contains(kids, "WIN-2") {
		t.Errorf("children = %q", kids)
	}

	if _, _, err := r.run("a\n\n## Comments\n\nb", "rewrite", "WIN-2", "--preview"); err == nil {
		t.Error("a text that splits the file was accepted")
	}
}
