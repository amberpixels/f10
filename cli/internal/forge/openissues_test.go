package forge

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

const ghOpenIssues = "gh api graphql -f query=" + StatusedIssuesQuery +
	" -F owner={owner} -F name={repo} -f states[]=OPEN"

func TestStatusedIssuesReadsStatusAndParent(t *testing.T) {
	// two pages: the second is asked for by the first one's cursor
	script(t, map[string]string{
		ghOpenIssues: `{"data":{"repository":{"issues":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[
		{"number":7,"title":"Add the index","state":"OPEN","url":"https://h/7","body":"After: #5",
		 "createdAt":"2026-12-01T10:00:00Z","labels":{"nodes":[{"name":"p1"}]},
		 "assignees":{"nodes":[{"login":"ana"}]},
		 "status":{"name":"Todo","category":{"key":"planned","state":"OPEN"}},"parent":{"number":3}}
	]}}}}`,
		ghOpenIssues + " -f endCursor=c1": `{"data":{"repository":{"issues":{"pageInfo":{"hasNextPage":false},"nodes":[
		{"number":8,"title":"No status","state":"OPEN","url":"https://h/8","body":"",
		 "labels":{"nodes":[]},"assignees":{"nodes":[]},"status":null,"parent":null}
	]}}}}`,
	})

	got, err := Host{Name: "gh"}.StatusedIssues(t.Context(), time.Time{}, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("issues %+v, %v", got, err)
	}

	one := got[0]
	if one.Number != "7" || one.Status != "Todo" || one.StatusKey != "planned" || !one.StatusOpen ||
		one.Parent != "3" || one.Assignees[0] != "ana" || one.Labels[0] != "p1" || one.CreatedAt.IsZero() {
		t.Errorf("first = %+v", one)
	}

	if two := got[1]; two.Status != "" || two.Parent != "" || two.State != "OPEN" {
		t.Errorf("second = %+v", two)
	}

	// at its limit the read stops, and asks for no further page
	script(t, map[string]string{
		ghOpenIssues: `{"data":{"repository":{"issues":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[
		{"number":7,"title":"Add the index","state":"OPEN"}]}}}}`,
	})

	if capped, err := (Host{Name: "gh"}).StatusedIssues(t.Context(), time.Time{}, 1); err != nil || len(capped) != 1 {
		t.Errorf("limit 1 gave %d, %v", len(capped), err)
	}
}

func TestStatusedIssuesUnsupported(t *testing.T) {
	script(t, map[string]string{ghOpenIssues: "FAIL Field 'status' doesn't exist on type 'Issue'"})

	if _, err := (Host{Name: "gh"}).StatusedIssues(t.Context(), time.Time{}, 10); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err %v, want ErrUnsupported", err)
	}

	if _, err := (Host{Name: "glab"}).StatusedIssues(t.Context(), time.Time{}, 10); !errors.Is(err, ErrUnsupported) {
		t.Errorf("glab: err %v, want ErrUnsupported", err)
	}
}

// GitLab lists a hundred issues a page, so a backlog past the first page is
// read page by page, up to the limit.
func TestOpenIssuesReadsEveryGitLabPage(t *testing.T) {
	rows := make([]string, allIssuesPage)
	for i := range rows {
		rows[i] = `{"iid":` + strconv.Itoa(i+1) + `,"title":"t","state":"opened"}`
	}

	full := "[" + strings.Join(rows, ",") + "]"

	const list = "glab issue list --output json --per-page 100 --page "

	script(t, map[string]string{list + "1": full, list + "2": `[{"iid":101,"title":"last","state":"opened"}]`})

	got, err := Host{Name: "glab"}.OpenIssues(t.Context(), 1000)
	if err != nil || len(got) != 101 || got[100].Number != "101" {
		t.Fatalf("issues = %d, %v", len(got), err)
	}

	if capped, err := (Host{Name: "glab"}).OpenIssues(t.Context(), 100); err != nil || len(capped) != 100 {
		t.Errorf("limit 100 gave %d, %v", len(capped), err)
	}
}
