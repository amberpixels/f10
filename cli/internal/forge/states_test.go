package forge

import (
	"errors"
	"strings"
	"testing"
)

const stateFields = pullStateFields

// One query reads where every request named stands and how large it is. One
// the host does not know is an error of its own, and the rest are read.
func TestPullsStateReadsThemInOneQuery(t *testing.T) {
	script(t, map[string]string{
		"gh " + strings.Join(pullsQuery([]int{4, 7, 9}, stateFields, ""), " "): `{"data":{"repository":{
		  "p4":{"title":"Fix it","url":"https://example.com/4","state":"MERGED","mergedAt":"2026-12-28T10:00:00Z",
		    "closedAt":"2026-12-28T10:00:00Z","additions":40,"deletions":2},
		  "p7":{"title":"Open","url":"https://example.com/7","state":"OPEN","mergedAt":null,"closedAt":null,
		    "additions":7,"deletions":0},
		  "p9":null}}}`,
	})

	got, errs := Host{Name: "gh"}.PullsState(t.Context(), []int{4, 7, 9})

	if s := got[4]; s.Status != Merged || s.MergedAt.IsZero() || s.Additions != 40 || s.Deletions != 2 ||
		s.Title != "Fix it" {
		t.Errorf("request 4 = %+v", s)
	}

	if s := got[7]; s.Status != Open || !s.MergedAt.IsZero() || s.Additions != 7 {
		t.Errorf("request 7 = %+v", s)
	}

	if _, ok := got[9]; ok || !errors.Is(errs[9], ErrNotFound) || len(errs) != 1 {
		t.Errorf("request 9: got %v, errs %v", got[9], errs)
	}
}

// A query that fails again in both halves is an error for each request.
func TestPullsStateFailsPerRequest(t *testing.T) {
	script(t, map[string]string{
		"gh " + strings.Join(pullsQuery([]int{4, 7}, stateFields, ""), " "): "FAIL HTTP 502",
		"gh " + strings.Join(pullsQuery([]int{4}, stateFields, ""), " "):    "FAIL HTTP 502",
		"gh " + strings.Join(pullsQuery([]int{7}, stateFields, ""), " "):    `{"data":{"repository":{"p7":{"state":"CLOSED"}}}}`,
	})

	got, errs := Host{Name: "gh"}.PullsState(t.Context(), []int{4, 7})
	if got[7].Status != Closed || errs[4] == nil || len(errs) != 1 {
		t.Errorf("got %v, errs %v", got, errs)
	}
}

func TestPullsStateOnGitLab(t *testing.T) {
	script(t, map[string]string{
		"glab repo view -F json": `{"path_with_namespace":"o/r"}`,
		"glab api graphql -f query=query($path: ID!) { currentUser { username } project(fullPath: $path) " +
			`{ mergeRequests(iids: ["4"], first: 1) { nodes { ` + mergeRequestStateFields +
			" } } } } -f path=o/r": `{"data":{"currentUser":{"username":"e"},
		  "project":{"mergeRequests":{"nodes":[{"iid":"4","title":"Fix it","webUrl":"https://example.com/4",
		  "state":"merged","draft":false,"diffHeadSha":"abc","mergedAt":"2026-12-28T10:00:00Z","approved":true,
		  "detailedMergeStatus":"CHECKING","headPipeline":{"status":"FAILED"},
		  "diffStatsSummary":{"additions":3,"deletions":1}}]}}}}`,
	})

	got, errs := Host{Name: "glab"}.PullsState(t.Context(), []int{4})
	if s := got[4]; len(errs) != 0 || s.Status != Merged || s.Additions != 3 || s.Deletions != 1 ||
		s.MergedAt.IsZero() {
		t.Errorf("got %+v, errs %v", got, errs)
	}

	// a merge status GitLab is still working out reads as unknown
	if s := got[4]; s.HeadSHA != "abc" || s.Checks != Red || s.Decision != Approved || s.Mergeable != "" {
		t.Errorf("request 4's standing = %+v", s)
	}
}

// The batch also reads what a page follows: the head, its checks, whether
// it merges clean, the review decision and the latest review.
func TestPullsStateReadsTheStanding(t *testing.T) {
	script(t, map[string]string{
		"gh " + strings.Join(pullsQuery([]int{4}, stateFields, ""), " "): `{"data":{"repository":{
		  "p4":{"state":"OPEN","isDraft":true,"headRefOid":"abc","updatedAt":"2026-12-28T10:00:00Z",
		    "reviewDecision":"CHANGES_REQUESTED","mergeable":"CONFLICTING","mergeStateStatus":"DIRTY",
		    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]},
		    "reviews":{"nodes":[{"author":{"login":"ann"},"state":"CHANGES_REQUESTED",
		      "submittedAt":"2026-12-28T09:00:00Z"}]}}}}}`,
	})

	got, _ := Host{Name: "gh"}.PullsState(t.Context(), []int{4})

	s := got[4]
	if !s.Draft || s.HeadSHA != "abc" || s.Checks != Red || s.Mergeable != Conflicts ||
		s.Decision != ChangesRequested || s.UpdatedAt.IsZero() {
		t.Errorf("request 4 = %+v", s)
	}

	if s.Review.Author != "ann" || s.Review.State != ChangesRequested || s.Review.At.IsZero() {
		t.Errorf("request 4's review = %+v", s.Review)
	}
}

// A mergeability GitHub has not worked out, and a head with no checks, read
// as unknown, never as a state.
func TestPullsStateLeavesTheUnknownEmpty(t *testing.T) {
	script(t, map[string]string{
		"gh " + strings.Join(pullsQuery([]int{4}, stateFields, ""), " "): `{"data":{"repository":{
		  "p4":{"state":"OPEN","mergeable":"UNKNOWN","mergeStateStatus":"UNKNOWN",
		    "commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]},"reviews":{"nodes":[]}}}}}`,
	})

	got, _ := Host{Name: "gh"}.PullsState(t.Context(), []int{4})
	if s := got[4]; s.Checks != "" || s.Mergeable != "" || s.Decision != "" || !s.Review.At.IsZero() {
		t.Errorf("request 4 = %+v", s)
	}
}

// A rate limit is not read again in halves: every request fails with it
// after the one query.
func TestPullsStateStopsAtARateLimit(t *testing.T) {
	script(t, map[string]string{
		"gh " + strings.Join(pullsQuery([]int{4, 7}, stateFields, ""), " "): "FAIL API rate limit exceeded for user ID 1.",
	})

	_, errs := Host{Name: "gh"}.PullsState(t.Context(), []int{4, 7})
	if !errors.Is(errs[4], ErrRateLimited) || !errors.Is(errs[7], ErrRateLimited) {
		t.Errorf("errs = %v", errs)
	}
}

func TestRateReset(t *testing.T) {
	script(t, map[string]string{
		"gh api rate_limit": `{"resources":{"graphql":{"remaining":0,"reset":1798452000}}}`,
	})

	at, err := Host{Name: "gh"}.RateReset(t.Context())
	if err != nil || at.Unix() != 1798452000 {
		t.Errorf("reset = %v, %v", at, err)
	}

	if at, err := (Host{Name: "glab"}).RateReset(t.Context()); err != nil || !at.IsZero() {
		t.Errorf("glab reset = %v, %v", at, err)
	}
}
