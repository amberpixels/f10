package pr_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	prcmd "github.com/amberpixels/f10/cli/internal/command/pr"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trace"
	"github.com/amberpixels/f10/cli/internal/ui"
)

const (
	issueComments = "gh api --paginate repos/{owner}/{repo}/issues/4/comments?per_page=100"
	postTopLevel  = "gh api -X POST repos/{owner}/{repo}/issues/4/comments -f body=done"
)

func headPR() forge.PR {
	return forge.PR{Number: 4, Status: forge.Open, URL: "https://gh/o/r/pull/4", HeadSHA: "abcdef123"}
}

func TestCommentOncePosts(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("gh api user", `{"login":"me"}`)
	f.Script(issueComments, `[{"body":"done","html_url":"u1","user":{"login":"someone"}}]`)
	f.Script(postTopLevel, `{"id":9,"html_url":"https://gh/c9"}`)

	got, err := prcmd.CommentOnce(
		t.Context(),
		&bytes.Buffer{},
		hostops.NewHost("gh", t.TempDir()),
		headPR(),
		"",
		"",
		"done",
	)
	if err != nil || got != "https://gh/c9" {
		t.Errorf("commentOnce = %q, %v; want the new comment, another's same text not counting", got, err)
	}
}

// A retry finds its own earlier post and does not post again.
func TestCommentOnceFindsItsOwnPost(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("gh api user", `{"login":"Me"}`)
	f.Script(issueComments, `[{"body":"done\n","html_url":"u1","user":{"login":"me"}}]`)

	var warn bytes.Buffer

	got, err := prcmd.CommentOnce(t.Context(), &warn, hostops.NewHost("gh", t.TempDir()), headPR(), "", "", "done")
	if err != nil || got != "u1" || !strings.Contains(warn.String(), "already posted") {
		t.Errorf("commentOnce = %q, %v, %q; want the earlier post", got, err, warn.String())
	}

	if f.Called(postTopLevel) {
		t.Error("posted a second time")
	}
}

// A retried comment is linked before the check, so the linked text posted
// the first time is found and nothing posts twice.
func TestLinkedCommentOnceFindsTheLinkedPost(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("gh api user", `{"login":"me"}`)
	f.Script(issueComments, `[{"body":"done [FT-1: One](https://t/1)","html_url":"u1","user":{"login":"me"}}]`)

	link := func(s string) string { return strings.Replace(s, "FT-1", "[FT-1: One](https://t/1)", 1) }

	var warn bytes.Buffer

	got, err := prcmd.LinkedCommentOnce(t.Context(), &warn, hostops.NewHost("gh", t.TempDir()), headPR(), link, "",
		"", "done FT-1")
	if err != nil || got != "u1" || !strings.Contains(warn.String(), "already posted") {
		t.Errorf("linkedCommentOnce = %q, %v, %q; want the earlier linked post", got, err, warn.String())
	}
}

// A url naming no thread falls back to a top-level comment, and says so.
func TestCommentOnceFallsBack(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("gh api user", `{"login":"me"}`)
	f.Script(issueComments, `[]`)
	f.Script(postTopLevel, `{"id":9,"html_url":"https://gh/c9"}`)

	var warn bytes.Buffer

	got, err := prcmd.CommentOnce(t.Context(), &warn, hostops.NewHost("gh", t.TempDir()), headPR(),
		"https://gh/o/r/pull/4#issuecomment-5", "", "done")
	if err != nil || got != "https://gh/c9" || !strings.Contains(warn.String(), "names no thread") {
		t.Errorf("commentOnce = %q, %v, %q", got, err, warn.String())
	}
}

// A fallen-back reply carries its quote, since no thread says what it answers.
func TestCommentOnceQuotesAFallback(t *testing.T) {
	quoted := "gh api -X POST repos/{owner}/{repo}/issues/4/comments -f body=> The title\n\ndone"

	f := testkit.NewFakes(t)
	f.Script("gh api user", `{"login":"me"}`)
	f.Script(issueComments, `[]`)
	f.Script(quoted, `{"id":9,"html_url":"https://gh/c9"}`)

	if _, err := prcmd.CommentOnce(t.Context(), &bytes.Buffer{}, hostops.NewHost("gh", t.TempDir()), headPR(),
		"https://gh/o/r/pull/4#issuecomment-5", "The title", "done"); err != nil || !f.Called(quoted) {
		t.Errorf("commentOnce = %v; want the quote above the reply", err)
	}
}

const ghStatuses = "gh api --paginate repos/{owner}/{repo}/commits/abcdef123/statuses?per_page=100"

func TestStatusOnce(t *testing.T) {
	s := forge.CommitStatus{Name: "judge", State: "success", Description: "proceed"}
	set := "gh api -X POST repos/{owner}/{repo}/statuses/abcdef123 -f state=success -f context=judge -f description=proceed"

	f := testkit.NewFakes(t)
	f.Script(ghStatuses, `[{"context":"judge","state":"failure","description":"rethink"}]`)
	f.Script(set, `{}`)
	f.Fail("git rev-parse --verify 0123456^{commit}", shell.Result{Code: 128})

	h := hostops.NewHost("gh", t.TempDir())

	if line, err := prcmd.StatusOnce(t.Context(), &bytes.Buffer{}, h, headPR(), "abcdef1", s); err != nil ||
		line != "abcdef1 judge success" || !f.Called(set) {
		t.Errorf("statusOnce = %q, %v; want it set on the head", line, err)
	}

	if _, err := prcmd.StatusOnce(t.Context(), &bytes.Buffer{}, h, headPR(), "0123456", s); err == nil ||
		!strings.Contains(err.Error(), "head is abcdef1, not 0123456") {
		t.Errorf("a moved head: err = %v, want a refusal naming both", err)
	}
}

func TestStatusOnceLeavesTheSameAlone(t *testing.T) {
	s := forge.CommitStatus{Name: "judge", State: "success", Description: "proceed"}

	f := testkit.NewFakes(t)
	f.Script(ghStatuses, `[{"context":"judge","state":"success","description":"proceed"}]`)

	var warn bytes.Buffer

	if _, err := prcmd.StatusOnce(
		t.Context(),
		&warn,
		hostops.NewHost("gh", t.TempDir()),
		headPR(),
		"",
		s,
	); err != nil ||
		!strings.Contains(warn.String(), "already set") ||
		f.Called("gh api -X POST") {
		t.Errorf("statusOnce = %v, %q; want no second post", err, warn.String())
	}
}

// A push the host has not reflected yet is built on the head it reports, and
// takes the status; a commit off another line does not.
func TestStatusOnceTakesAPushAheadOfTheHead(t *testing.T) {
	dir := testkit.PrRepo(t)
	head := strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))
	testkit.CommitFile(t, dir, "fix.txt")
	pushed := strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))

	var posted string

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		key := name + " " + strings.Join(args, " ")
		if strings.Contains(key, "-X POST") {
			posted = key
		}

		return shell.Result{Stdout: "[]"}, nil
	})

	p := forge.PR{Number: 4, Status: forge.Open, URL: "u", HeadSHA: head}
	s := forge.CommitStatus{Name: "judge", State: "success", Description: "ok"}

	line, err := prcmd.StatusOnce(t.Context(), &bytes.Buffer{}, hostops.NewHost("gh", dir), p, pushed[:7], s)
	if err != nil || !strings.HasPrefix(line, pushed[:7]) || !strings.Contains(posted, "statuses/"+pushed) {
		t.Errorf("statusOnce = %q, %v, posted %q; want the pushed commit", line, err, posted)
	}

	if _, err := prcmd.StatusOnce(
		t.Context(),
		&bytes.Buffer{},
		hostops.NewHost("gh", dir),
		forge.PR{HeadSHA: pushed},
		head[:7],
		s,
	); err == nil {
		t.Error("an older commit than the head took the status")
	}
}

func TestMineLine(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("gh api user", `{"login":"Me"}`, `{"login":"other"}`)

	h, p := hostops.NewHost("gh", t.TempDir()), forge.PR{Author: "me"}

	for _, want := range []string{"mine: yes\n", "mine: no\n"} {
		if got := prcmd.MineLine(t.Context(), &bytes.Buffer{}, h, p); got != want {
			t.Errorf("mineLine = %q, want %q", got, want)
		}
	}
}

func TestMineLineUnknown(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Fail("gh api user", shell.Result{Code: 1, Stderr: "auth"})

	if got := prcmd.MineLine(
		t.Context(),
		&bytes.Buffer{},
		hostops.NewHost("gh", t.TempDir()),
		forge.PR{},
	); got != "mine: unknown\n" {
		t.Errorf("mineLine = %q; a failed login read is unknown, never no", got)
	}
}

func TestRequireOpen(t *testing.T) {
	if err := prcmd.RequireOpen(
		forge.PR{Status: forge.Merged, URL: "u"},
	); err == nil ||
		err.Error() != "u is merged: nothing written" {
		t.Errorf("merged: err = %v", err)
	}

	if err := prcmd.RequireOpen(forge.PR{Status: forge.Open}); err != nil {
		t.Errorf("glab's opened: err = %v", err)
	}
}

// pr create and pr edit open every title with the lead's id, through
// tracker.title, and name a bundle's riders after it, whatever the draft said.
func TestPullTitle(t *testing.T) {
	lone := &ref.Ref{ID: "GH-1", Number: "1"}
	bundle := &ref.Ref{ID: "GH-1", Number: "1", Bundle: []string{"GH-1", "GH-2", "GH-3"}}
	rider := &ref.Ref{ID: "GH-2", Number: "2", Bundle: []string{"GH-1", "GH-2"}}

	for _, tc := range []struct {
		name  string
		title string
		task  *ref.Ref
		tmpl  tasktitle.Template
		want  string
	}{
		{"a title with the id stays", "GH-1: Lead", lone, "{id}: {title}", "GH-1: Lead"},
		{"a title without the id gets it", "Lead", lone, "{id}: {title}", "GH-1: Lead"},
		{"a lowercase id counts", "gh-1 Lead", lone, "{id}: {title}", "gh-1 Lead"},
		{"GH-1 is not the start of GH-12", "GH-12 Lead", lone, "{id}: {title}", "GH-1: GH-12 Lead"},
		{"an id further in gets the prefix", "Lead for GH-1", lone, "{id}: {title}", "GH-1: Lead for GH-1"},
		{"no template prefixes the id and a colon", "Lead", lone, "", "GH-1: Lead"},
		{"the template's shape is kept", "Lead", lone, "[{id}] {title}", "[GH-1] Lead"},
		{"a template with the id at the end", "Lead", lone, "{title} ({id})", "Lead (GH-1)"},
		{"a title already through the template stays", "Lead (GH-1)", lone, "{title} ({id})", "Lead (GH-1)"},
		{"a bundle with the id names its riders", "GH-1: Lead", bundle, "{id}: {title}", "GH-1 (+GH-2, GH-3): Lead"},
		{"a bundle without the id gets both", "Lead", bundle, "{id}: {title}", "GH-1 (+GH-2, GH-3): Lead"},
		{"a rider's ref prefixes the lead", "Lead", rider, "{id}: {title}", "GH-1 (+GH-2): Lead"},
		{"a bundle under a bracket template", "Lead", bundle, "[{id}] {title}", "[GH-1 (+GH-2, GH-3)] Lead"},
		{"a bundle's bracket title retitles the same", "[GH-1 (+GH-2, GH-3)] Lead", bundle, "[{id}] {title}", "[GH-1 (+GH-2, GH-3)] Lead"},
		{"a bundle under an id-last template", "Lead", bundle, "{title} ({id})", "Lead (GH-1 (+GH-2, GH-3))"},
		{"a bundle's id-last title retitles the same", "Lead (GH-1 (+GH-2, GH-3))", bundle, "{title} ({id})", "Lead (GH-1 (+GH-2, GH-3))"},
		{"a bundle under a #{n} template takes the id form", "Lead", bundle, "#{n} {title}", "GH-1 (+GH-2, GH-3): Lead"},
		{"no task keeps the title", "Lead", nil, "{id}: {title}", "Lead"},
		{"a body-only edit keeps no title", "", bundle, "{id}: {title}", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := prcmd.PullTitle(tc.title, tc.task, tc.tmpl); got != tc.want {
				t.Errorf("PullTitle(%q) = %q, want %q", tc.title, got, tc.want)
			}
		})
	}
}

// writtenPR is an open request whose text is as last written: its block
// carries the checksum of its title and body.
func writtenPR(t *testing.T) forge.PR {
	t.Helper()

	title := "GH-1: Add the thing"

	body, err := trace.StampText(
		title,
		"Adds the thing.\n\n<!-- state {\"v\":1,\"task\":\"GH-1\",\"step\":\"pr\"} -->\n",
	)
	if err != nil {
		t.Fatal(err)
	}

	return forge.PR{Number: 7, URL: "https://x/pull/7", Status: forge.Open, Title: title, Body: body}
}

func editedReads(t *testing.T, title, body string) bool {
	t.Helper()

	s, ok := trace.ParseState(body)
	if !ok {
		t.Fatalf("no block in %q", body)
	}

	return s.Edited(title, body)
}

func TestStampedBodyRecordsTheFinalText(t *testing.T) {
	t.Parallel()

	p := writtenPR(t)
	draft := "Adds the thing, and [GH-2: another](https://x/issues/2).\n\n<!-- state {\"v\":1,\"task\":\"GH-1\",\"step\":\"pr\"} -->\n"

	out, err := prcmd.StampedBody(p, "GH-1: Add both things", draft, false, false)
	if err != nil {
		t.Fatal(err)
	}

	if editedReads(t, "GH-1: Add both things", out) {
		t.Error("the text just written reads as edited")
	}

	// the title alone: the body goes too, since its checksum covers the title
	out, err = prcmd.StampedBody(p, "GH-1: Add the thing, renamed", "", false, false)
	if err != nil || out == "" || out == p.Body {
		t.Fatalf("a title alone sent body %q, %v; want the body with a new checksum", out, err)
	}

	if editedReads(t, "GH-1: Add the thing, renamed", out) {
		t.Error("a retitle by the command reads as edited")
	}

	// no block, no stamp, and a title alone sends no body
	bare := forge.PR{Status: forge.Open, Title: "Add", Body: "Adds.\n"}
	if out, err := prcmd.StampedBody(bare, "Add it", "", false, false); err != nil || out != "" {
		t.Errorf("a body with no block: %q, %v; want no body sent", out, err)
	}
}

func TestStampedBodyRefusesTextAPersonEdited(t *testing.T) {
	t.Parallel()

	p := writtenPR(t)
	p.Body = strings.Replace(p.Body, "Adds the thing.", "Adds the thing, as I put it.", 1)

	draft := "Adds the thing, rewritten.\n\n<!-- state {\"v\":1,\"task\":\"GH-1\",\"step\":\"pr\"} -->\n"

	_, err := prcmd.StampedBody(p, "", draft, false, false)

	var exit cli.ExitCoder
	if !errors.As(err, &exit) || exit.ExitCode() != ui.ExitDeclined {
		t.Fatalf("an edited body: %v, want a declined refusal", err)
	}

	// a title edited by hand is refused the same way
	retitled := writtenPR(t)
	retitled.Title = "GH-1: Add the thing (do not merge yet)"

	if _, err := prcmd.StampedBody(retitled, "", draft, false, false); err == nil {
		t.Error("a title edited by hand was written over")
	}

	// a yes: written, and it reads as written from here on
	out, err := prcmd.StampedBody(p, "", draft, true, false)
	if err != nil || editedReads(t, p.Title, out) {
		t.Errorf("--over-edits: %v, edited %v", err, err == nil && editedReads(t, p.Title, out))
	}

	// a patch keeps the person's edit in the body, and it still reads as edited
	patched := p.Body + "\n## Catchup\n\na.go: kept ours, the newer shape\n"

	out, err = prcmd.StampedBody(p, "", patched, false, true)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "as I put it") || !editedReads(t, p.Title, out) {
		t.Errorf("--patch: the edit must stay and still read as edited:\n%s", out)
	}

	// a patch over text as written renews the checksum
	w := writtenPR(t)

	out, err = prcmd.StampedBody(w, "", w.Body+"\n## Catchup\n\na.go: kept ours\n", false, true)
	if err != nil || editedReads(t, w.Title, out) {
		t.Errorf("--patch over text as written: %v", err)
	}
}

func TestDescribedLines(t *testing.T) {
	t.Parallel()

	head := "0123456789abcdef0123456789abcdef01234567"
	p := writtenPR(t)
	p.HeadSHA = head

	if got := prcmd.DescribedLines(
		t.Context(),
		io.Discard,
		t.TempDir(),
		p,
	); got != "described: unknown\ntext: as written\n" {
		t.Errorf("a block naming no head: %q", got)
	}

	body, err := trace.Rewrite(p.Body, trace.Update{Step: "pr", Task: "GH-1", Head: head})
	if err != nil {
		t.Fatal(err)
	}

	p.Body = strings.Replace(body, "Adds the thing.", "Adds the thing, by hand.", 1)

	if got := prcmd.DescribedLines(
		t.Context(),
		io.Discard,
		t.TempDir(),
		p,
	); got != "described: 0123456 (current)\ntext: edited by hand\n" {
		t.Errorf("the described head, edited: %q", got)
	}

	if got := prcmd.DescribedLines(
		t.Context(),
		io.Discard,
		t.TempDir(),
		forge.PR{Status: forge.Open, Body: "Adds.\n"},
	); got != "" {
		t.Errorf("no block: %q, want no lines", got)
	}
}
