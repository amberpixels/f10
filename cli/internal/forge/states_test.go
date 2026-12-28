package forge

import (
	"errors"
	"strings"
	"testing"
)

const stateFields = "title url state mergedAt closedAt additions deletions"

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
			`{ mergeRequests(iids: ["4"], first: 1) { nodes { iid title webUrl state mergedAt closedAt ` +
			"diffStatsSummary { additions deletions } } } } } -f path=o/r": `{"data":{"currentUser":{"username":"e"},
		  "project":{"mergeRequests":{"nodes":[{"iid":"4","title":"Fix it","webUrl":"https://example.com/4",
		  "state":"merged","mergedAt":"2026-12-28T10:00:00Z","diffStatsSummary":{"additions":3,"deletions":1}}]}}}}`,
	})

	got, errs := Host{Name: "glab"}.PullsState(t.Context(), []int{4})
	if s := got[4]; len(errs) != 0 || s.Status != Merged || s.Additions != 3 || s.Deletions != 1 ||
		s.MergedAt.IsZero() {
		t.Errorf("got %+v, errs %v", got, errs)
	}
}
