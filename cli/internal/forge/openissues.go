package forge

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// StatusedIssuesQuery pages a repository's issues with what `issue list`
// cannot give: each one's issue status and its parent.
const StatusedIssuesQuery = `query($owner: String!, $name: String!, $states: [IssueState!], $since: DateTime, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    issues(first: 100, after: $endCursor, states: $states, filterBy: {since: $since}, orderBy: {field: UPDATED_AT, direction: DESC}) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number title state url body createdAt
        labels(first: 30) { nodes { name } }
        assignees(first: 5) { nodes { login } }
        status { name category { key state } }
        parent { number }
      }
    }
  }
}`

type statusedPage struct {
	Data struct {
		Repository struct {
			Issues struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []statusedIssue `json:"nodes"`
			} `json:"issues"`
		} `json:"repository"`
	} `json:"data"`
}

type statusedIssue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	URL       string    `json:"url"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	Labels    struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
	Assignees struct {
		Nodes []user `json:"nodes"`
	} `json:"assignees"`
	Status *issueStatus `json:"status"`
	Parent *struct {
		Number int `json:"number"`
	} `json:"parent"`
}

// issueStatus is a GitHub issue's status field.
type issueStatus struct {
	Name     string `json:"name"`
	Category struct {
		Key   string `json:"key"`
		State string `json:"state"`
	} `json:"category"`
}

// on puts the status on iss, and nothing for an issue with none.
func (s *issueStatus) on(iss *Issue) {
	if s == nil {
		return
	}

	iss.Status, iss.StatusKey, iss.StatusOpen = s.Name, s.Category.Key, s.Category.State == "OPEN"
}

func (s statusedIssue) issue() Issue {
	out := Issue{
		Number: strconv.Itoa(s.Number), Title: s.Title, State: s.State, URL: s.URL, Body: s.Body,
		CreatedAt: s.CreatedAt,
	}

	for _, l := range s.Labels.Nodes {
		out.Labels = append(out.Labels, l.Name)
	}

	for _, a := range s.Assignees.Nodes {
		if name := a.name(); name != "" {
			out.Assignees = append(out.Assignees, name)
		}
	}

	s.Status.on(&out)

	if s.Parent != nil && s.Parent.Number > 0 {
		out.Parent = strconv.Itoa(s.Parent.Number)
	}

	return out
}

// StatusedIssues is the repository's issues with each one's issue status
// and parent, newest change first, limit at most. With no since they are
// the open ones, and with one every issue changed at or after it. GitLab,
// and a GitHub whose issues have no status field, answer ErrUnsupported.
func (h Host) StatusedIssues(ctx context.Context, since time.Time, limit int) ([]Issue, error) {
	if h.glab() {
		return nil, ErrUnsupported
	}

	args := []string{
		"api", "graphql", "-f", "query=" + StatusedIssuesQuery, "-F", "owner={owner}", "-F", "name={repo}",
	}

	if since.IsZero() {
		args = append(args, "-f", "states[]=OPEN")
	} else {
		args = append(args, "-f", "states[]=OPEN", "-f", "states[]=CLOSED",
			"-f", "since="+since.UTC().Format(time.RFC3339))
	}

	var all []Issue

	// paged here and not by the CLI, which would read every page before the
	// limit could stop it
	for cursor := ""; ; {
		call := args
		if cursor != "" {
			call = append(slices.Clone(args), "-f", "endCursor="+cursor)
		}

		var page statusedPage

		if err := h.decode(ctx, &page, call...); err != nil {
			if strings.Contains(err.Error(), "doesn't exist on type") {
				return nil, ErrUnsupported
			}

			return nil, err
		}

		issues := page.Data.Repository.Issues

		for _, n := range issues.Nodes {
			if len(all) >= limit {
				return all, nil
			}

			all = append(all, n.issue())
		}

		if !issues.PageInfo.HasNextPage || issues.PageInfo.EndCursor == "" || len(all) >= limit {
			return all, nil
		}

		cursor = issues.PageInfo.EndCursor
	}
}

// ClosedWord reports a status word that reads as closed, whichever tracker
// spelled it.
func ClosedWord(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "closed", "done", "merged", "resolved", "completed", "cancelled", "canceled":
		return true
	default:
		return false
	}
}

// OpenIssues lists the open issues past one page, limit at most, with the
// fields Issues gives. gh takes the limit whole. glab lists a page of
// allIssuesPage at a time, so its pages are read until one comes short.
func (h Host) OpenIssues(ctx context.Context, limit int) ([]Issue, error) {
	if !h.glab() {
		return h.Issues(ctx, "", limit)
	}

	var all []issue

	for page := 1; len(all) < limit; page++ {
		var found []issue
		if err := h.decode(ctx, &found, "issue", "list", "--output", "json",
			"--per-page", strconv.Itoa(allIssuesPage), "--page", strconv.Itoa(page)); err != nil {
			return nil, err
		}

		all = append(all, found...)

		if len(found) < allIssuesPage {
			break
		}
	}

	if len(all) > limit {
		all = all[:limit]
	}

	return issues(all), nil
}
