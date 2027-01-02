package forge

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const commitsQuery = "gh api graphql -f query=query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) {" +
	" p4: pullRequest(number: 4) { commits(first: 100) { totalCount nodes { commit { oid message authoredDate author { email } parents { totalCount } } } } }" +
	" p7: pullRequest(number: 7) { commits(first: 100) { totalCount nodes { commit { oid message authoredDate author { email } parents { totalCount } } } } }" +
	" } } -F owner={owner} -F name={repo}"

// One query reads the commits of every request named, as PullCommits reads
// one. A request with more commits than the page holds is read alone.
func TestPullsCommitsReadsThemInOneQuery(t *testing.T) {
	script(t, map[string]string{
		commitsQuery: `{"data":{"repository":{
		  "p4":{"commits":{"totalCount":2,"nodes":[
		    {"commit":{"oid":"a1","message":"Fix it\n\nTask: FT-4","authoredDate":"2026-10-19T10:00:00Z",
		      "author":{"email":"a@example.com"},"parents":{"totalCount":1}}},
		    {"commit":{"oid":"a2","message":"Merge main","authoredDate":"2026-10-19T11:00:00Z",
		      "author":{"email":"a@example.com"},"parents":{"totalCount":2}}}]}},
		  "p7":{"commits":{"totalCount":140,"nodes":[]}}}}}`,
		"gh api --paginate repos/{owner}/{repo}/pulls/7/commits?per_page=100": `[{"sha":"b1","parents":[{"sha":"p"}],
		  "commit":{"message":"Alone","author":{"email":"b@example.com","date":"2026-10-19T12:00:00Z"}}}]`,
	})

	got, errs := Host{Name: "gh"}.PullsCommits(t.Context(), []int{4, 7})
	if len(errs) != 0 {
		t.Fatal(errs)
	}

	if c := got[4]; len(c) != 2 || c[0].SHA != "a1" || c[0].Subject != "Fix it" ||
		!strings.Contains(c[0].Message, "Task: FT-4") || c[0].Email != "a@example.com" ||
		c[0].At.IsZero() || c[0].Parents != 1 || c[1].Parents != 2 {
		t.Errorf("request 4 = %+v", c)
	}

	if c := got[7]; len(c) != 1 || c[0].SHA != "b1" {
		t.Errorf("request 7, past the page, = %+v, want it read alone", c)
	}
}

// A query that fails again in both halves is an error for each request it
// named, and none read.
func TestPullsCommitsFailsPerRequest(t *testing.T) {
	const fields = "commits(first: 100) { totalCount nodes { commit " +
		"{ oid message authoredDate author { email } parents { totalCount } } } }"

	// the batch, then each half of it
	script(t, map[string]string{
		commitsQuery: "FAIL HTTP 502",
		"gh " + strings.Join(pullsQuery([]int{4}, fields, ""), " "): "FAIL HTTP 502",
		"gh " + strings.Join(pullsQuery([]int{7}, fields, ""), " "): "FAIL HTTP 502",
	})

	got, errs := Host{Name: "gh"}.PullsCommits(t.Context(), []int{4, 7})
	if len(got) != 0 || errs[4] == nil || errs[7] == nil {
		t.Errorf("got %v, errs %v", got, errs)
	}

	got, errs = Host{Name: "gh"}.PullsCommits(t.Context(), nil)
	if len(got) != 0 || len(errs) != 0 {
		t.Errorf("no requests: got %v, errs %v", got, errs)
	}
}

const glCommitsQuery = "glab api graphql -f query=query($path: ID!) { currentUser { username } project(fullPath: $path) " +
	`{ mergeRequests(iids: ["4","7","8"], first: 3) { nodes { iid commits(first: 100) { pageInfo { hasNextPage } ` +
	"nodes { sha title message authoredDate authorEmail } } } } } } -f path=o/r"

// GitLab's commits come from one query too. A merge request whose page was
// cut, or that the answer lacks, is read alone.
func TestPullsCommitsOnGitLab(t *testing.T) {
	script(t, map[string]string{
		"glab repo view -F json": `{"path_with_namespace":"o/r"}`,
		glCommitsQuery: `{"data":{"currentUser":{"username":"eugene"},"project":{"mergeRequests":{"nodes":[
		  {"iid":"4","commits":{"pageInfo":{"hasNextPage":false},"nodes":[{"sha":"a1","title":"Fix it",
		    "message":"Fix it\n\nTask: FT-4","authoredDate":"2026-10-19T10:00:00Z","authorEmail":"a@example.com"}]}},
		  {"iid":"7","commits":{"pageInfo":{"hasNextPage":true},"nodes":[]}}]}}}}`,
		"glab api --paginate projects/:fullpath/merge_requests/7/commits?per_page=100": `[{"id":"b1","title":"Alone",
		  "message":"Alone\n","author_email":"b@example.com","authored_date":"2026-10-19T10:00:00Z","parent_ids":["p"]}]`,
		"glab api --paginate projects/:fullpath/merge_requests/8/commits?per_page=100": "FAIL 502",
	})

	got, errs := Host{Name: "glab"}.PullsCommits(t.Context(), []int{4, 7, 8})

	if c := got[4]; len(c) != 1 || c[0].SHA != "a1" || c[0].Subject != "Fix it" ||
		!strings.Contains(c[0].Message, "Task: FT-4") || c[0].Email != "a@example.com" || c[0].At.IsZero() {
		t.Errorf("request 4 = %+v", c)
	}

	if len(got[7]) != 1 || got[7][0].SHA != "b1" || errs[8] == nil || len(errs) != 1 {
		t.Errorf("got %+v, errs %v, want 7 read alone and 8 failed alone", got, errs)
	}
}

// A GitLab query that fails, by an exit or by an error inside a 200, reads
// its merge requests alone.
func TestPullsCommitsOnGitLabFallBackWhenTheBatchFails(t *testing.T) {
	const batch = "glab api graphql -f query=query($path: ID!) { currentUser { username } project(fullPath: $path) " +
		`{ mergeRequests(iids: ["4"], first: 1) { nodes { iid commits(first: 100) { pageInfo { hasNextPage } ` +
		"nodes { sha title message authoredDate authorEmail } } } } } } -f path=o/r"

	script(t, map[string]string{
		"glab repo view -F json": `{"path_with_namespace":"o/r"}`,
		batch:                    `{"errors":[{"message":"Query has complexity of 300, which exceeds max complexity of 250"}]}`,
		"glab api --paginate projects/:fullpath/merge_requests/4/commits?per_page=100": `[{"id":"a1","title":"Fix it",
		  "message":"Fix it\n","author_email":"a@example.com","authored_date":"2026-10-19T10:00:00Z","parent_ids":["p"]}]`,
	})

	got, errs := Host{Name: "glab"}.PullsCommits(t.Context(), []int{4})
	if len(errs) != 0 || len(got[4]) != 1 || got[4][0].Parents != 1 {
		t.Errorf("got %+v, errs %v", got, errs)
	}
}

// A bot's login reads as REST spells it, and a reaction by REST's name.
func TestBatchSpellsLoginsAndReactionsAsREST(t *testing.T) {
	t.Parallel()

	if got := (actor{Typename: "Bot", Login: "claude"}).name(); got != "claude[bot]" {
		t.Errorf("a bot = %q", got)
	}

	if got := (actor{Typename: "User", Login: "eugene"}).name(); got != "eugene" {
		t.Errorf("a user = %q", got)
	}

	var id bigID
	for in, want := range map[string]string{`"8151871507"`: "8151871507", `161767068567`: "161767068567", `null`: ""} {
		if err := id.UnmarshalJSON([]byte(in)); err != nil || string(id) != want {
			t.Errorf("id %s = %q, %v", in, id, err)
		}
	}
}

func batchKey(t *testing.T, fields string) string {
	t.Helper()

	return strings.Join(pullsQuery([]int{5}, ghPullFields+fields, "viewer { login } "), " ")
}

const batchHead = `{"data":{"viewer":{"login":"eugene"},"repository":{"p5":{"number":5,"url":"u","headRefOid":"c3",` +
	`"commits":{"totalCount":1,"nodes":[{"commit":{"oid":"c3","committedDate":"2026-10-06T10:00:00Z"}}]},`

// An inline review loaded by the batch folds its comments as the read per
// request does, and knows its threads. It answers its reactions, and whether
// its threads are resolved, with no further call.
func TestBatchLoadsAnInlineReview(t *testing.T) {
	script(t, map[string]string{
		"gh " + batchKey(t, ghInlineFields): batchHead + `"reviews":{"totalCount":1,"nodes":[{"fullDatabaseId":"900",
		  "url":"r","body":"Two things.","state":"COMMENTED","submittedAt":"2026-10-06T11:00:00Z","commit":{"oid":"c3"},
		  "author":{"__typename":"User","login":"reviewer"},
		  "comments":{"totalCount":2,"nodes":[
		    {"fullDatabaseId":"901","path":"a.go","line":7,"body":" first ","updatedAt":"2026-10-06T11:00:00Z"},
		    {"fullDatabaseId":"902","path":"b.go","line":9,"body":"second","updatedAt":"2026-10-06T11:20:00Z"}]},
		  "first":{"nodes":[{"fullDatabaseId":"901","reactions":{"totalCount":1,"nodes":[
		    {"content":"EYES","createdAt":"2026-10-06T11:30:00Z","user":{"login":"eugene"}}]}}]}}]},
		  "reviewThreads":{"totalCount":2,"nodes":[
		    {"id":"T1","isResolved":true,"comments":{"nodes":[{"pullRequestReview":{"fullDatabaseId":"900"}}]}},
		    {"id":"T2","isResolved":false,"comments":{"nodes":[{"pullRequestReview":{"fullDatabaseId":"900"}}]}}]}}}}}`,
	})

	got, errs := Host{Name: "gh"}.OpenReviewsOf(t.Context(), []int{5}, ReviewNeed{Inline: true})
	if len(errs) != 0 || got[5] == nil {
		t.Fatalf("got %v, %v", got, errs)
	}

	p := got[5]

	notes, err := p.InlineReviews(t.Context(), func(login string) bool { return login == "reviewer" })
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes = %+v, %v", notes, err)
	}

	n := notes[0]
	if n.Body != "Two things.\n\n### a.go:7\n\nfirst\n\n### b.go:9\n\nsecond" || n.Stored != "Two things." ||
		n.CommentID != "901" || n.SHA != "c3" || !n.Inline || n.Pending || len(n.Threads) != 2 ||
		n.UpdatedAt.Format("15:04") != "11:20" {
		t.Errorf("review = %+v", n)
	}

	if resolved, err := p.ThreadsResolved(t.Context(), n); err != nil || resolved {
		t.Errorf("resolved = %v, %v, want false with one thread open", resolved, err)
	}

	if fresh, err := p.FreshReactions(t.Context(), n); err != nil || !fresh["eyes"] {
		t.Errorf("fresh = %v, %v", fresh, err)
	}

	if other, _ := p.InlineReviews(t.Context(), func(string) bool { return false }); len(other) != 0 {
		t.Errorf("another author's review was kept: %+v", other)
	}
}

// The head's check runs loaded by the batch answer by name.
func TestBatchLoadsTheHeadsChecks(t *testing.T) {
	script(t, map[string]string{
		"gh " + batchKey(t, ghCheckFields): batchHead + `"head":{"nodes":[{"commit":{"oid":"c3","checkSuites":{"totalCount":1,
		  "nodes":[{"checkRuns":{"totalCount":2,"nodes":[
		    {"databaseId":71,"name":"claude-review","status":"COMPLETED","permalink":"run","title":"Findings",
		     "summary":"one","text":null,"startedAt":"2026-10-06T10:01:00Z","completedAt":"2026-10-06T10:05:00Z"},
		    {"databaseId":72,"name":"ci","status":"IN_PROGRESS","permalink":"ci","startedAt":"2026-10-06T10:01:00Z"}]}}]}}}]}}}}}`,
	})

	got, errs := Host{Name: "gh"}.OpenReviewsOf(t.Context(), []int{5}, ReviewNeed{Check: true})
	if len(errs) != 0 || got[5] == nil {
		t.Fatalf("got %v, %v", got, errs)
	}

	notes, err := got[5].Checks(t.Context(), "Claude-Review")
	if err != nil || len(notes) != 1 {
		t.Fatalf("checks = %+v, %v", notes, err)
	}

	if n := notes[0]; n.ID != "71" || n.URL != "run" || n.Body != "Findings\n\none" || n.SHA != "c3" || !n.Concluded ||
		n.UpdatedAt.Format("15:04") != "10:05" {
		t.Errorf("check = %+v", n)
	}
}

// A request with more commits than a page holds has the rest read in the
// batch, so the head a review saw is right without opening it alone.
func TestBatchReadsALongRequestsOtherCommits(t *testing.T) {
	more := strings.Join(pullsQuery([]int{5}, `commits(first: 100, after: "CUR") `+
		"{ pageInfo { hasNextPage endCursor } nodes { commit { oid committedDate } } }", ""), " ")

	script(t, map[string]string{
		"gh " + batchKey(t, ghCommentFields): `{"data":{"viewer":{"login":"eugene"},"repository":{"p5":{"number":5,"url":"u",
		  "headRefOid":"c3","commits":{"totalCount":3,"pageInfo":{"endCursor":"CUR"},"nodes":[
		    {"commit":{"oid":"c1","committedDate":"2026-10-06T10:00:00Z"}}]},
		  "comments":{"totalCount":1,"nodes":[{"fullDatabaseId":"100","url":"u","body":"findings",
		    "createdAt":"2026-10-06T13:00:00Z","updatedAt":"2026-10-06T13:00:00Z",
		    "author":{"__typename":"Bot","login":"claude"},"reactions":{"totalCount":0,"nodes":[]}}]}}}}}`,
		"gh " + more: `{"data":{"repository":{"p5":{"commits":{"pageInfo":{"hasNextPage":false,"endCursor":"END"},"nodes":[
		    {"commit":{"oid":"c2","committedDate":"2026-10-06T12:00:00Z"}},
		    {"commit":{"oid":"c3","committedDate":"2026-10-06T14:00:00Z"}}]}}}}}`,
	})

	got, errs := Host{Name: "gh"}.OpenReviewsOf(t.Context(), []int{5}, ReviewNeed{Comments: true})
	if len(errs) != 0 || got[5] == nil || len(got[5].Commits) != 3 {
		t.Fatalf("got %+v, %v", got[5], errs)
	}

	notes, err := got[5].Comments(t.Context(), func(string) bool { return true })
	if err != nil || len(notes) != 1 || notes[0].SHA != "c2" {
		t.Errorf("notes = %+v, %v, want the comment on c2, a commit past the first page", notes, err)
	}
}

// A batch that fails is read again in two halves, so one bad query costs at
// most half of the requests it named.
func TestHalvedRetriesAFailedBatchInHalves(t *testing.T) {
	t.Parallel()

	var (
		reads  [][]int
		failed []int
	)

	halved([]int{1, 2, 3, 4}, func(part []int) error {
		reads = append(reads, part)

		if slices.Contains(part, 4) {
			return errors.New("HTTP 502")
		}

		return nil
	}, func(n int, _ error) { failed = append(failed, n) })

	if want := [][]int{{1, 2, 3, 4}, {1, 2}, {3, 4}}; !reflect.DeepEqual(reads, want) {
		t.Errorf("reads = %v, want %v", reads, want)
	}

	if !reflect.DeepEqual(failed, []int{3, 4}) {
		t.Errorf("failed = %v, want the half that failed again", failed)
	}

	failed = nil

	halved(
		[]int{9},
		func([]int) error { return errors.New("HTTP 502") },
		func(n int, _ error) { failed = append(failed, n) },
	)

	if !reflect.DeepEqual(failed, []int{9}) {
		t.Errorf("a batch of one failed = %v", failed)
	}
}

// No half can start once the context has ended, so the first error stands.
func TestHalvedStopsWhenTheContextEnded(t *testing.T) {
	t.Parallel()

	for _, cause := range []error{context.DeadlineExceeded, context.Canceled} {
		reads, failed := 0, map[int]error{}
		ended := &NoAnswerError{Host: "gh", cause: cause}

		halved([]int{1, 2}, func([]int) error {
			reads++

			return ended
		}, func(n int, err error) { failed[n] = err })

		if want := map[int]error{1: ended, 2: ended}; reads != 1 || !maps.Equal(failed, want) {
			t.Errorf("%v: %d reads, failed = %v", cause, reads, failed)
		}
	}
}
