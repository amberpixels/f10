package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trace"
)

func runTrace(t *testing.T, repo string, args ...string) (string, error) {
	t.Helper()

	out, _, err := runApp(t, append([]string{"-C", repo, "trace", "trailers"}, args...)...).streams()

	return out, err
}

func TestTraceTrailers(t *testing.T) {
	cases := []struct {
		name   string
		branch string
		traces string
		args   []string
		want   string
	}{
		{"off prints nothing", "DM-7/thing", "off", []string{"--step", "implement"}, ""},
		{"undeclared is off", "DM-7/thing", "", []string{"--step", "implement"}, ""},
		{"task from the branch", "DM-7/thing", "on", []string{"--step", "implement"}, "Task: DM-7\nStep: implement\n"},
		{
			"a bundle, one line each",
			"DM-7+DM-8/thing",
			"on",
			[]string{"--step", "implement"},
			"Task: DM-7\nTask: DM-8\nStep: implement\n",
		},
		{
			"explicit task wins",
			"DM-7/thing",
			"on",
			[]string{"--step", "judge", "--task", "DM-9"},
			"Task: DM-9\nStep: judge\n",
		},
		{
			"review counts", "DM-7/thing", "on",
			[]string{"--step", "resolve", "--round", "2", "--fixed", "1", "--skipped", "3"},
			"Task: DM-7\nStep: resolve\nReview: round=2 fixed=1 skipped=3\n",
		},
		{"no task on the branch", "main", "on", []string{"--step", "implement"}, "Step: implement\n"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := testkit.TracedRepo(t, c.branch, c.traces)

			got, err := runTrace(t, repo, c.args...)
			if err != nil {
				t.Fatal(err)
			}

			if got != c.want {
				t.Errorf("printed %q, want %q", got, c.want)
			}
		})
	}
}

// A task's second PR names its own lore change, so lore why on its lines
// finds the follow-up's entries; the first PR's commits carry no Change: line.
func TestTraceTrailersNameTheSeriesChange(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")

	got, err := runTrace(t, repo, "--step", "implement")
	if err != nil || got != "Task: DM-7\nStep: implement\n" {
		t.Fatalf("first series printed %q, %v", got, err)
	}

	if err := os.MkdirAll(filepath.Join(repo, ".f10", "reviews", "archive", "DM-7.1"), 0o750); err != nil {
		t.Fatal(err)
	}

	got, err = runTrace(t, repo, "--step", "implement")
	if err != nil || got != "Task: DM-7\nStep: implement\nChange: DM-7.2\n" {
		t.Errorf("a follow-up printed %q, %v", got, err)
	}
}

// A session that recorded a task does not lend it to a branch naming none:
// the trailer is the branch's task or nothing.
func TestTraceTrailersIgnoreTheSessionTask(t *testing.T) {
	repo := testkit.TracedRepo(t, "main", "on")
	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "sess-1")

	run := &state.Run{Session: "sess-1", Task: "DM-5"}
	if err := run.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	got, err := runTrace(t, repo, "--step", "implement")
	if err != nil || got != "Step: implement\n" {
		t.Errorf("printed %q, %v; want Step: alone", got, err)
	}
}

func TestTraceTrailersRefuses(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")

	if _, err := runTrace(t, repo, "--step", "resolve", "--fixed", "1"); err == nil ||
		!strings.Contains(err.Error(), "go together") {
		t.Errorf("a lone count = %v", err)
	}

	if _, err := runTrace(t, repo, "--step", "Two Words"); err == nil || !strings.Contains(err.Error(), "lowercase") {
		t.Errorf("a bad step = %v", err)
	}

	if _, err := runTrace(t, repo); err == nil {
		t.Error("no --step accepted")
	}
}

// A ghFake answers the host CLI while git stays real: the state verb reads
// the branch and its config from the checkout and the PR from gh or glab.
type ghFake struct {
	calls  []string
	edited string // the body the last edit carried: gh's --body-file, glab's --description
}

const stateView = "gh pr view %s --json number,title,state,url,body,author,baseRefName,headRefName,headRefOid,isCrossRepository,mergeStateStatus,mergeCommit,createdAt,mergedAt,mergedBy,closedAt"

// fakeGH scripts gh: the branch's request listed by head as number 1, its
// view by that number, the signed-in login, and an edit that records the
// body it was given. A view starting ERR: is the listing failing with those
// words, except a not-found, which lists nothing.
func fakeGH(t *testing.T, branch, view string) *ghFake {
	t.Helper()

	return fakeHost(t, "gh", strings.ReplaceAll(stateView, "%s", "1"), "gh pr edit "+branch+" --body-file ", view)
}

// fakeGlab is fakeGH for glab, whose edit carries the body inline.
func fakeGlab(t *testing.T, branch, view string) *ghFake {
	t.Helper()

	return fakeHost(t, "glab", "glab mr view 1 -F json", "glab mr update "+branch+" --description ", view)
}

// notFoundView is a scripted view failing as a missing request by branch.
func notFoundView(view string) bool {
	return strings.Contains(view, "no pull requests found") || strings.Contains(view, "no open merge request")
}

// headListing is either CLI's list of a branch's requests, the pick before a view.
func headListing(key string) bool {
	return strings.HasPrefix(key, "gh pr list --head ") ||
		strings.HasPrefix(key, "glab api --paginate projects/:fullpath/merge_requests?")
}

func fakeHost(t *testing.T, cli, viewKey, editPrefix, view string) *ghFake {
	t.Helper()

	f := &ghFake{}

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		key := filepath.Base(name) + " " + strings.Join(args, " ")
		f.calls = append(f.calls, key)

		switch {
		case headListing(key) && strings.HasPrefix(view, "ERR:") && notFoundView(view):
			return shell.Result{Stdout: "[]"}, nil
		case headListing(key) && strings.HasPrefix(view, "ERR:"):
			return shell.Result{Code: 1, Stderr: strings.TrimPrefix(view, "ERR:")}, nil
		case headListing(key):
			return shell.Result{Stdout: `[{"number":1,"iid":1,"state":"OPEN"}]`}, nil
		case key == viewKey && strings.HasPrefix(view, "ERR:"):
			return shell.Result{Code: 1, Stderr: strings.TrimPrefix(view, "ERR:")}, nil
		case key == viewKey:
			return shell.Result{Stdout: view}, nil
		case key == cli+" api user":
			return shell.Result{Stdout: `{"login":"Me","username":"Me"}`}, nil
		case strings.HasPrefix(key, editPrefix):
			f.edited = args[len(args)-1]
			if cli == "gh" {
				data, err := os.ReadFile(f.edited)
				if err != nil {
					t.Fatal(err)
				}

				f.edited = string(data)
			}

			return shell.Result{}, nil
		}

		t.Fatalf("unscripted call: %q", key)

		return shell.Result{}, nil
	})

	return f
}

// glabRepo is tracedRepo on a GitLab remote, so the probe routes to glab.
func glabRepo(t *testing.T, branch, traces string) string {
	t.Helper()

	repo := testkit.TracedRepo(t, branch, traces)
	testkit.Git(t, repo, "remote", "set-url", "origin", "git@gitlab.com:amberpixels/demo.git")

	return repo
}

func openPR(body string) string {
	b, _ := json.Marshal(body)

	return `{"state":"OPEN","url":"https://gh/pr/9","number":9,"body":` + string(b) + `,"author":{"login":"me"}}`
}

func TestTraceState(t *testing.T) {
	const branch = "DM-7/thing"

	withBlock := "Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"review\",\"round\":1,\"open\":2} -->\n"

	cases := []struct {
		name   string
		branch string
		after  string
		view   string
		args   []string
		want   string // the edited body; "" means no edit
	}{
		{
			"appended with the task and its base",
			branch,
			"DM-6",
			openPR("Adds the thing.\n"),
			[]string{"--step", "pr"},
			"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"pr\",\"after\":\"DM-6\",\"head\":\"<HEAD>\"} -->\n",
		},
		{
			"counts carry when only the step is passed", branch, "", openPR(withBlock),
			[]string{"--step", "judge"},
			"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"judge\",\"round\":1,\"open\":2} -->\n",
		},
		{
			"an explicit zero clears", branch, "", openPR(withBlock),
			[]string{"--step", "resolve", "--open", "0", "--asks", "0"},
			"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"resolve\",\"round\":1} -->\n",
		},
		{
			"a bundle writes its riders",
			"DM-7+DM-8/thing",
			"",
			openPR("Adds both.\n"),
			[]string{"--step", "pr"},
			"Adds both.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"riders\":[\"DM-8\"],\"step\":\"pr\",\"head\":\"<HEAD>\"} -->\n",
		},
		{
			"a branch naming no task writes none", "main", "", openPR("A planless change.\n"),
			[]string{"--step", "pr"},
			"A planless change.\n\n<!-- state {\"v\":1,\"step\":\"pr\",\"head\":\"<HEAD>\"} -->\n",
		},
		{
			// only the pr step writes the description, so only it names the head it covers
			"another step carries the head and the text",
			branch,
			"",
			openPR(
				"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"pr\",\"head\":\"0123456789abcdef\",\"text\":\"0a1b2c3d4e5f\"} -->\n",
			),
			[]string{"--step", "review", "--round", "1", "--open", "2"},
			"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"review\",\"round\":1,\"open\":2,\"head\":\"0123456789abcdef\",\"text\":\"0a1b2c3d4e5f\"} -->\n",
		},
		{
			"an unchanged body is not edited", branch, "", openPR(withBlock),
			[]string{"--step", "review", "--round", "1", "--open", "2"},
			"",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := testkit.TracedRepo(t, c.branch, "on")
			if c.after != "" {
				testkit.Git(t, repo, "config", "branch."+c.branch+".f10-after", c.after)
			}

			gh := fakeGH(t, c.branch, c.view)

			_, _, err := runApp(t, append([]string{"-C", repo, "trace", "state"}, c.args...)...).streams()
			if err != nil {
				t.Fatal(err)
			}

			if want := strings.ReplaceAll(c.want, "<HEAD>", headOf(t, repo)); gh.edited != want {
				t.Errorf("edited body %q, want %q", gh.edited, want)
			}
		})
	}
}

// headOf is the checkout's tip, which the pr step's block names.
func headOf(t *testing.T, repo string) string {
	t.Helper()

	return strings.TrimSpace(testkit.Git(t, repo, "rev-parse", "HEAD"))
}

// --text records the title and body the open PR holds as the text last
// written, so a later edit by hand shows; only the pr step may pass it.
func TestTraceStateText(t *testing.T) {
	const branch = "DM-7/thing"

	repo := testkit.TracedRepo(t, branch, "on")
	gh := fakeGH(
		t,
		branch,
		`{"state":"OPEN","url":"https://gh/pr/9","number":9,"title":"DM-7: Add the thing","body":"Adds the thing.\n","author":{"login":"me"}}`,
	)

	if _, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr", "--text").streams(); err != nil {
		t.Fatal(err)
	}

	s, ok := trace.ParseState(gh.edited)
	if !ok || s.Head != headOf(t, repo) || s.Text == "" || s.Edited("DM-7: Add the thing", gh.edited) {
		t.Errorf("the block %+v in %q; want the head and the checksum of the text as held", s, gh.edited)
	}

	if !s.Edited("DM-7: Add the thing", strings.Replace(gh.edited, "Adds the thing.", "Adds it, by hand.", 1)) {
		t.Error("an edit by hand does not show against the recorded text")
	}

	if _, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "review", "--text").streams(); err == nil {
		t.Error("--text passed with another step, want a usage refusal")
	}
}

// A title or body a person changed is never recorded as the text last
// written: the next refresh would then write over it unasked. --over-edits
// is for a skill that just wrote the text itself.
func TestTraceStateTextRefusesAnEditedText(t *testing.T) {
	const branch = "DM-7/thing"

	title := "DM-7: Add the thing"

	body, err := trace.StampText(
		title,
		"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"pr\"} -->\n",
	)
	if err != nil {
		t.Fatal(err)
	}

	edited, _ := json.Marshal(strings.Replace(body, "Adds the thing.", "Adds the thing, as I put it.", 1))
	view := `{"state":"OPEN","url":"https://gh/pr/9","number":9,"title":"` + title + `","body":` + string(edited) +
		`,"author":{"login":"me"}}`

	repo := testkit.TracedRepo(t, branch, "on")
	gh := fakeGH(t, branch, view)

	if _, _, err := runApp(
		t,
		"-C",
		repo,
		"trace",
		"state",
		"--step",
		"pr",
		"--text",
	).streams(); err == nil ||
		gh.edited != "" {
		t.Fatalf("--text on an edited text: err %v, edited %q; want a refusal and no edit", err, gh.edited)
	}

	// with no --text the head moves and the text still reads as edited
	if _, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams(); err != nil {
		t.Fatal(err)
	}

	if s, ok := trace.ParseState(gh.edited); !ok || s.Head != headOf(t, repo) || !s.Edited(title, gh.edited) {
		t.Errorf("the keep path left %+v; want the head recorded and the text still edited", s)
	}

	if _, _, err := runApp(
		t,
		"-C",
		repo,
		"trace",
		"state",
		"--step",
		"pr",
		"--text",
		"--over-edits",
	).streams(); err != nil {
		t.Fatal(err)
	}

	if s, ok := trace.ParseState(gh.edited); !ok || s.Edited(title, gh.edited) {
		t.Errorf("--over-edits left %+v, want the text recorded as written", s)
	}
}

func TestTraceStateOffMakesNoHostCall(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "off")
	gh := fakeGH(t, "DM-7/thing", openPR("Adds the thing.\n"))

	if _, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams(); err != nil {
		t.Fatal(err)
	}

	if len(gh.calls) != 0 {
		t.Errorf("called the host: %v", gh.calls)
	}
}

// With traces off a draft still takes over the block the PR holds, as it
// is, and the PR itself is not edited: the switch writes nothing new and
// drops nothing old.
func TestTraceStateOffBodyFileCarriesTheBlock(t *testing.T) {
	const branch = "DM-7/thing"

	repo := testkit.TracedRepo(t, branch, "off")
	held := "Old description.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"judge\",\"round\":1} -->\n"
	gh := fakeGH(t, branch, openPR(held))

	draft := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(draft, []byte("New description.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr", "--body-file", draft).streams()
	if err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(draft)
	want := "New description.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"judge\",\"round\":1} -->\n"

	if string(got) != want || gh.edited != "" {
		t.Errorf("draft %q, edited %q; want %q and no edit", got, gh.edited, want)
	}
}

// The glab spelling: the view, the login and an update carrying the body inline.
func TestTraceStateGlab(t *testing.T) {
	const branch = "DM-7/thing"

	t.Run("the body is rewritten through mr update", func(t *testing.T) {
		repo := glabRepo(t, branch, "on")
		view := `{"state":"opened","web_url":"https://gl/mr/9","description":"Adds the thing.\n","author":{"username":"me"}}`
		gl := fakeGlab(t, branch, view)

		if _, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams(); err != nil {
			t.Fatal(err)
		}

		want := "Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"pr\",\"head\":\"" + headOf(
			t,
			repo,
		) + "\"} -->\n"
		if gl.edited != want {
			t.Errorf("edited body %q, want %q", gl.edited, want)
		}
	})

	t.Run("no MR yet is a note", func(t *testing.T) {
		repo := glabRepo(t, branch, "on")
		gl := fakeGlab(t, branch, "ERR:no open merge request available for \"DM-7/thing\"")

		_, errOut, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams()
		if err != nil || gl.edited != "" || !strings.Contains(errOut, "no PR for DM-7/thing yet") {
			t.Errorf("err %v, edited %q, stderr %q", err, gl.edited, errOut)
		}
	})
}

func TestTraceStateDeclines(t *testing.T) {
	const branch = "DM-7/thing"

	t.Run("a merged PR is left alone", func(t *testing.T) {
		repo := testkit.TracedRepo(t, branch, "on")
		gh := fakeGH(t, branch, `{"state":"MERGED","url":"https://gh/pr/9","body":"x","author":{"login":"me"}}`)

		_, errOut, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams()
		if err != nil || gh.edited != "" || !strings.Contains(errOut, "is merged") {
			t.Errorf("err %v, edited %q, stderr %q", err, gh.edited, errOut)
		}
	})

	t.Run("no PR yet is a note", func(t *testing.T) {
		repo := testkit.TracedRepo(t, branch, "on")
		gh := fakeGH(t, branch, `ERR:no pull requests found for branch "DM-7/thing"`)

		_, errOut, err := runApp(t, "-C", repo, "trace", "state", "--step", "review", "--round", "1",
			"--open", "2").streams()
		if err != nil || gh.edited != "" || !strings.Contains(errOut, "no PR for DM-7/thing yet") {
			t.Errorf("err %v, edited %q, stderr %q", err, gh.edited, errOut)
		}
	})

	t.Run("any other host error is returned", func(t *testing.T) {
		repo := testkit.TracedRepo(t, branch, "on")
		fakeGH(t, branch, "ERR:rate limited")

		if _, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams(); err == nil ||
			!strings.Contains(err.Error(), "rate limited") {
			t.Errorf("err = %v, want the host's words", err)
		}
	})

	t.Run("another author's PR is left alone", func(t *testing.T) {
		repo := testkit.TracedRepo(t, branch, "on")
		gh := fakeGH(t, branch, `{"state":"OPEN","url":"https://gh/pr/9","body":"x","author":{"login":"someone"}}`)

		_, errOut, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr").streams()
		if err != nil || gh.edited != "" || !strings.Contains(errOut, "opened by someone") {
			t.Errorf("err %v, edited %q, stderr %q", err, gh.edited, errOut)
		}
	})
}

// --body-file puts the block into the draft, its counts carried from the
// PR's current block, and leaves the PR itself unedited.
func TestTraceStateBodyFile(t *testing.T) {
	const branch = "DM-7/thing"

	repo := testkit.TracedRepo(t, branch, "on")
	host := "Old description.\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"judge\",\"round\":1,\"asks\":1} -->\n"
	gh := fakeGH(t, branch, openPR(host))

	draft := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(draft, []byte("New description.\n\nCloses #7\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := runApp(t, "-C", repo, "trace", "state", "--step", "pr", "--body-file", draft).streams()
	if err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(draft)
	want := "New description.\n\nCloses #7\n\n<!-- state {\"v\":1,\"task\":\"DM-7\",\"step\":\"pr\",\"round\":1,\"asks\":1,\"head\":\"" +
		headOf(
			t,
			repo,
		) + "\"} -->\n"

	if string(got) != want {
		t.Errorf("draft %q, want %q", got, want)
	}

	if gh.edited != "" {
		t.Errorf("the PR was edited: %q", gh.edited)
	}
}
