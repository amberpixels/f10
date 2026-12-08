package forge

import (
	"context"
	"strings"
)

// A PlanningStatus is one of a GitHub repository's issue statuses. Closed
// says its category closes the issue, and Reason is the close's reason.
type PlanningStatus struct {
	ID     string
	Name   string
	Key    string // the category's key: started, completed, not_planned...
	Closed bool
	Reason string // COMPLETED, NOT_PLANNED or DUPLICATE when Closed
}

// PlanningStatusesQuery reads a repository's issue statuses.
const PlanningStatusesQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    planningStatuses(first: 50) { nodes { id name category { key state stateReason } } }
  }
}`

// PlanningStatuses reads the repository's issue statuses. GitLab, and a
// GitHub without them (an unknown field, or none listed), answer ErrUnsupported.
func (h Host) PlanningStatuses(ctx context.Context) ([]PlanningStatus, error) {
	if h.glab() {
		return nil, ErrUnsupported
	}

	var payload struct {
		Data struct {
			Repository struct {
				PlanningStatuses struct {
					Nodes []struct {
						ID       string `json:"id"`
						Name     string `json:"name"`
						Category struct {
							Key         string `json:"key"`
							State       string `json:"state"`
							StateReason string `json:"stateReason"`
						} `json:"category"`
					} `json:"nodes"`
				} `json:"planningStatuses"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &payload, "api", "graphql", "-f", "query="+PlanningStatusesQuery,
		"-F", "owner={owner}", "-F", "name={repo}")
	if err != nil {
		if strings.Contains(err.Error(), "doesn't exist on type") {
			return nil, ErrUnsupported
		}

		return nil, err
	}

	nodes := payload.Data.Repository.PlanningStatuses.Nodes
	if len(nodes) == 0 {
		return nil, ErrUnsupported
	}

	out := make([]PlanningStatus, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, PlanningStatus{
			ID: n.ID, Name: n.Name, Key: n.Category.Key,
			Closed: n.Category.State == "CLOSED", Reason: n.Category.StateReason,
		})
	}

	return out, nil
}

// IssueNodeQuery reads an issue's node id, which the status mutation takes.
const IssueNodeQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) { issue(number: $number) { id } }
}`

// SetIssueStatusMutation moves an issue to a status.
const SetIssueStatusMutation = `mutation($issue: ID!, $status: ID!) {
  setIssueStatus(input: {issueId: $issue, statusId: $status}) { issue { state } }
}`

// SetIssueStatus moves the issue to s. A closing status whose write left
// the issue open is followed by a close, since nothing documents that
// GitHub ties the two.
func (h Host) SetIssueStatus(ctx context.Context, number string, s PlanningStatus) error {
	if h.glab() {
		return ErrUnsupported
	}

	var node struct {
		Data struct {
			Repository struct {
				Issue struct {
					ID string `json:"id"`
				} `json:"issue"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &node, "api", "graphql", "-f", "query="+IssueNodeQuery,
		"-F", "owner={owner}", "-F", "name={repo}", "-F", "number="+number)
	if err != nil {
		return err
	}

	var set struct {
		Data struct {
			SetIssueStatus struct {
				Issue struct {
					State string `json:"state"`
				} `json:"issue"`
			} `json:"setIssueStatus"`
		} `json:"data"`
	}

	err = h.decode(ctx, &set, "api", "graphql", "-f", "query="+SetIssueStatusMutation,
		"-f", "issue="+node.Data.Repository.Issue.ID, "-f", "status="+s.ID)
	if err != nil {
		return err
	}

	if !s.Closed || set.Data.SetIssueStatus.Issue.State != "OPEN" {
		return nil
	}

	reason := "completed"
	if s.Reason == "NOT_PLANNED" {
		reason = "not planned"
	}

	_, err = h.run(ctx, "issue", "close", number, "--reason", reason)

	return err
}
