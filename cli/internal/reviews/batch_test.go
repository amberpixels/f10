package reviews_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The reviews of many requests read at once: the batch and the read per
// request are two ways to fill one reviewer, and must judge a review alike.

const (
	ghBatch = "gh api graphql -f query=query($owner: String!, $name: String!) { viewer"
	glBatch = "glab api graphql -f query=query($path: ID!) { currentUser"

	batchCommits = `"commits":{"totalCount":3,"nodes":[` +
		`{"commit":{"oid":"c1","committedDate":"2026-10-06T10:00:00Z"}},` +
		`{"commit":{"oid":"c2","committedDate":"2026-10-06T12:00:00Z"}},` +
		`{"commit":{"oid":"c3","committedDate":"2026-10-06T14:00:00Z"}}]}`
)

// ghPull is one request of a gh batch answer holding one comment by the
// bot, GraphQL's way: the login without `[bot]`, reactions in capitals.
func ghPull(number int, updated, reactions string) string {
	return fmt.Sprintf(`"p%d":{"number":%d,"url":"https://github.com/o/r/pull/%d","headRefOid":"c3",%s,`+
		`"comments":{"totalCount":1,"nodes":[{"fullDatabaseId":"100","url":"u","body":"findings",`+
		`"createdAt":"2026-10-06T11:00:00Z","updatedAt":%q,"author":{"__typename":"Bot","login":"claude"},`+
		`"reactions":{"totalCount":%d,"nodes":[%s]}}]}}`,
		number, number, number, batchCommits, updated, strings.Count(reactions, "content"), reactions)
}

func ghAnswer(pulls ...string) string {
	return `{"data":{"viewer":{"login":"eugene"},"repository":{` + strings.Join(pulls, ",") + `}}}`
}

// ghReaction is the viewer's reaction, left half an hour after the comment.
func ghReaction(content string) string {
	return fmt.Sprintf(`{"content":%q,"createdAt":"2026-10-06T11:30:00Z","user":{"login":"eugene"}}`, content)
}

// openOf is which of the requests hold a review nobody handled.
func openOf(t *testing.T, rvs map[int]*reviews.Reviewer) map[int]bool {
	t.Helper()

	open := map[int]bool{}

	for n, rv := range rvs {
		found, err := rv.Candidates(t.Context())
		if err != nil {
			t.Fatalf("request %d: %v", n, err)
		}

		open[n] = len(found) > 0 && !found[0].Handled
	}

	return open
}

func TestBatchedReviewsJudgeHandledAndSettled(t *testing.T) {
	for _, c := range []struct {
		name      string
		facts     facts.Review
		updated   string
		reactions string
		open      bool
		settled   bool
	}{
		{name: "no reaction", facts: testkit.StickyFacts(), updated: "2026-10-06T11:00:00Z", open: true},
		{
			name: "handled", facts: testkit.StickyFacts(), updated: "2026-10-06T11:00:00Z",
			reactions: ghReaction("EYES"),
		},
		{
			name: "edited after the reaction", facts: testkit.StickyFacts(), updated: "2026-10-06T13:00:00Z",
			reactions: ghReaction("EYES"), open: true,
		},
		{
			name: "another reaction", facts: testkit.StickyFacts(), updated: "2026-10-06T11:00:00Z",
			reactions: ghReaction("THUMBS_UP"), open: true,
		},
		{
			name: "settled", facts: testkit.SettledFacts(), updated: "2026-10-06T11:00:00Z",
			reactions: ghReaction("ROCKET"), settled: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			f.Defaults = map[string]string{ghBatch: ghAnswer(ghPull(5, c.updated, c.reactions))}

			rvs, errs := reviews.NewReviewers(t.Context(), hostops.NewHost("gh", "."), c.facts, []int{5})
			if len(errs) > 0 || rvs[5] == nil {
				t.Fatalf("reviewers = %v, %v", rvs, errs)
			}

			found, err := rvs[5].Candidates(t.Context())
			if err != nil || len(found) != 1 {
				t.Fatalf("candidates = %+v, %v", found, err)
			}

			if got := found[0]; got.Handled == c.open || got.Settled != c.settled || got.Author != "claude[bot]" {
				t.Errorf("handled %v settled %v by %q, want open %v settled %v by the bot",
					got.Handled, got.Settled, got.Author, c.open, c.settled)
			}

			if len(f.Calls) != 1 {
				t.Errorf("a loaded request asked the host again: %v", f.Calls)
			}
		})
	}
}

// The same review read both ways is the same review: its sha, its staleness
// and its marks.
func TestBatchedReviewMatchesTheReadPerRequest(t *testing.T) {
	f := testkit.NewFakes(t)
	h := hostops.NewHost("gh", ".")
	rf := testkit.SettledFacts()

	f.Script("gh pr view 5 --json number,url,headRefOid,commits",
		`{"number":5,"url":"https://github.com/o/r/pull/5","headRefOid":"c3",`+
			`"commits":[{"oid":"c1","committedDate":"2026-10-06T10:00:00Z"},`+
			`{"oid":"c2","committedDate":"2026-10-06T12:00:00Z"},{"oid":"c3","committedDate":"2026-10-06T14:00:00Z"}]}`)
	f.Script(testkit.CommentsPath, `[{"id":100,"body":"findings","html_url":"u","created_at":"2026-10-06T11:00:00Z",
	  "updated_at":"2026-10-06T11:00:00Z","user":{"login":"claude[bot]"}}]`)
	f.Script("gh api user", testkit.ViewerJSON)
	f.Script(strings.Replace(testkit.ReactionsPath, "%s", "100", 1),
		`[{"content":"eyes","created_at":"2026-10-06T11:30:00Z","user":{"login":"eugene"}}]`)

	alone, err := reviews.NewReviewer(t.Context(), h, rf, "5")
	if err != nil {
		t.Fatal(err)
	}

	want, err := alone.Candidates(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	f.Defaults = map[string]string{
		ghBatch: ghAnswer(ghPull(5, "2026-10-06T11:00:00Z", ghReaction("EYES"))),
	}

	rvs, errs := reviews.NewReviewers(t.Context(), h, rf, []int{5})
	if len(errs) > 0 {
		t.Fatal(errs)
	}

	got, err := rvs[5].Candidates(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	// the first commit precedes the comment, so the review is of c1 and stale
	if len(want) != 1 || !want[0].Stale || want[0].SHA != "c1" || !want[0].Handled {
		t.Fatalf("the read per request = %+v", want)
	}

	//nolint:govet // the one error in a review is its threads', nil on a comment
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the batch reads the review differently\nbatch: %+v\nalone: %+v", got, want)
	}
}

// A list the page cut off is not trusted: that request is read alone, and a
// request that then fails is an error of its own, the others kept.
func TestBatchedReviewsFallBackOnACutOffPage(t *testing.T) {
	f := testkit.NewFakes(t)

	cut := strings.Replace(
		ghPull(6, "2026-10-06T11:00:00Z", ""),
		`"comments":{"totalCount":1`,
		`"comments":{"totalCount":150`,
		1,
	)
	long := strings.Replace(
		ghPull(7, "2026-10-06T11:00:00Z", ""),
		`"commits":{"totalCount":3`,
		`"commits":{"totalCount":300`,
		1,
	)
	f.Defaults = map[string]string{ghBatch: ghAnswer(ghPull(5, "2026-10-06T11:00:00Z", ""), cut, long)}

	f.Script("gh pr view 6 --json number,url,headRefOid,commits",
		`{"number":6,"url":"https://github.com/o/r/pull/6","headRefOid":"c3","commits":[]}`)
	f.Script("gh api --paginate repos/{owner}/{repo}/issues/6/comments?per_page=100", `[]`)
	f.Fail("gh pr view 7 --json number,url,headRefOid,commits", shell.Result{Code: 1, Stderr: "HTTP 502"})

	rvs, errs := reviews.NewReviewers(t.Context(), hostops.NewHost("gh", "."), testkit.StickyFacts(), []int{5, 6, 7})

	if errs[7] == nil || len(errs) != 1 {
		t.Errorf("errors = %v, want request 7 alone", errs)
	}

	if open := openOf(t, rvs); !open[5] || open[6] || len(open) != 2 {
		t.Errorf("open = %v, want 5 open from the batch and 6 read alone with no review", open)
	}

	if !f.Called("gh api --paginate repos/{owner}/{repo}/issues/6/comments") {
		t.Errorf("the cut-off request was not read alone: %v", f.Calls)
	}
}

// The host is called once per 20 requests, never once per request.
func TestBatchedReviewsCallCountIsFixed(t *testing.T) {
	calls := func(requests int) int {
		f := testkit.NewFakes(t)

		var (
			pulls   []string
			numbers []int
		)

		for n := 1; n <= requests; n++ {
			numbers = append(numbers, n)
			pulls = append(pulls, ghPull(n, "2026-10-06T11:00:00Z", ""))
		}

		f.Defaults = map[string]string{ghBatch: ghAnswer(pulls...)}

		rvs, errs := reviews.NewReviewers(t.Context(), hostops.NewHost("gh", "."), testkit.StickyFacts(), numbers)
		if len(errs) > 0 || len(openOf(t, rvs)) != requests {
			t.Fatalf("%d requests: %d read, %v", requests, len(rvs), errs)
		}

		return len(f.Calls)
	}

	if few, full, more := calls(2), calls(20), calls(30); few != 1 || full != 1 || more != 2 {
		t.Errorf("%d calls for 2 requests, %d for 20, %d for 30, want 1, 1 and 2", few, full, more)
	}
}

func glAnswer(awards string) string {
	return `{"data":{"currentUser":{"username":"eugene"},"project":{"mergeRequests":{"nodes":[` +
		`{"iid":"5","webUrl":"https://gitlab.com/o/r/-/merge_requests/5","diffHeadSha":"c3",` +
		`"commits":{"pageInfo":{"hasNextPage":false},"nodes":[{"sha":"c3","committedDate":"2026-10-06T10:00:00Z"}]},` +
		`"notes":{"pageInfo":{"hasNextPage":false},"nodes":[` +
		`{"id":"gid://gitlab/Note/100","body":"findings","system":false,"createdAt":"2026-10-06T11:00:00Z",` +
		`"updatedAt":"2026-10-06T11:00:00Z","author":{"username":"claude"},"awardEmoji":{"nodes":[` + awards + `]}},` +
		`{"id":"gid://gitlab/Note/101","body":"added 1 commit","system":true,"createdAt":"2026-10-06T11:05:00Z",` +
		`"updatedAt":"2026-10-06T11:05:00Z","author":{"username":"claude"},"awardEmoji":{"nodes":[]}}]}}]}}}}`
}

// GitLab's reactions carry no time: a note with none of the viewer's is
// settled from the batch, and one with it is confirmed by the note's own read.
func TestBatchedReviewsOnGitLab(t *testing.T) {
	const awards = "glab api projects/:fullpath/merge_requests/5/notes/100/award_emoji?per_page=100"

	rf := testkit.StickyFacts()
	rf.Reviewer = "claude"

	for _, c := range []struct {
		name    string
		batch   string
		confirm string // the award emoji read's answer, or "" to expect no such read
		open    bool
	}{
		{name: "no reaction", batch: glAnswer(""), open: true},
		{name: "another user's", batch: glAnswer(`{"name":"eyes","user":{"username":"someone"}}`), open: true},
		{
			name: "the viewer's, newer than the note", batch: glAnswer(`{"name":"eyes","user":{"username":"eugene"}}`),
			confirm: `[{"name":"eyes","created_at":"2026-10-06T11:30:00Z","user":{"username":"eugene"}}]`,
		},
		{
			name: "the viewer's, older than the edit", batch: glAnswer(`{"name":"eyes","user":{"username":"eugene"}}`),
			confirm: `[{"name":"eyes","created_at":"2026-10-06T10:30:00Z","user":{"username":"eugene"}}]`, open: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			f.Script("glab repo view -F json", `{"path_with_namespace":"o/r"}`)
			f.Defaults = map[string]string{glBatch: c.batch}

			if c.confirm != "" {
				f.Script(awards, c.confirm)
			}

			rvs, errs := reviews.NewReviewers(t.Context(), hostops.NewHost("glab", "."), rf, []int{5})
			if len(errs) > 0 {
				t.Fatal(errs)
			}

			if open := openOf(t, rvs); open[5] != c.open {
				t.Errorf("open = %v, want %v", open[5], c.open)
			}

			if f.Called(awards) != (c.confirm != "") {
				t.Errorf("award emoji read = %v, want %v: %v", f.Called(awards), c.confirm != "", f.Calls)
			}
		})
	}
}

// A GitLab batch that fails, by an exit or by an error inside a 200, reads
// every request alone, as before there was a batch.
func TestBatchedReviewsOnGitLabFallBackWhenTheBatchFails(t *testing.T) {
	rf := testkit.StickyFacts()
	rf.Reviewer = "claude"

	for name, batch := range map[string]string{
		"an error in the answer": `{"errors":[{"message":"Query has complexity of 300, which exceeds max complexity of 250"}]}`,
		"no project":             `{"data":{"project":null}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			f.Script("glab repo view -F json", `{"path_with_namespace":"o/r"}`)
			f.Defaults = map[string]string{glBatch: batch}

			f.Script(
				"glab mr view 5 -F json",
				`{"iid":5,"web_url":"https://gitlab.com/o/r/-/merge_requests/5","sha":"c3"}`,
			)
			f.Script("glab api --paginate projects/:fullpath/merge_requests/5/commits?per_page=100", `[]`)
			f.Script("glab api --paginate projects/:fullpath/merge_requests/5/notes?per_page=100",
				`[{"id":100,"body":"findings","created_at":"2026-10-06T11:00:00Z","updated_at":"2026-10-06T11:00:00Z",
				  "author":{"username":"claude"}}]`)
			f.Script("glab api user", `{"username":"eugene"}`)
			f.Script("glab api projects/:fullpath/merge_requests/5/notes/100/award_emoji?per_page=100", `[]`)

			rvs, errs := reviews.NewReviewers(t.Context(), hostops.NewHost("glab", "."), rf, []int{5})
			if len(errs) > 0 {
				t.Fatal(errs)
			}

			if open := openOf(t, rvs); !open[5] {
				t.Errorf("the request read alone lost its review: %v", f.Calls)
			}
		})
	}
}
