package forge

import (
	"errors"
	"testing"
)

const (
	ghStatuses = "gh api graphql -f query=" + PlanningStatusesQuery + " -F owner={owner} -F name={repo}"
	ghIssueID  = "gh api graphql -f query=" + IssueNodeQuery + " -F owner={owner} -F name={repo} -F number=7"
	ghSetDone  = "gh api graphql -f query=" + SetIssueStatusMutation + " -f issue=I_7 -f status=IS_done"
)

func TestPlanningStatuses(t *testing.T) {
	script(t, map[string]string{ghStatuses: `{"data":{"repository":{"planningStatuses":{"nodes":[
		{"id":"IS_prog","name":"In progress","category":{"key":"started","state":"OPEN","stateReason":null}},
		{"id":"IS_np","name":"Not planned","category":{"key":"not_planned","state":"CLOSED","stateReason":"NOT_PLANNED"}}
	]}}}}`})

	got, err := Host{Name: "gh"}.PlanningStatuses(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("statuses %+v, %v", got, err)
	}

	if got[0].Closed || got[0].Key != "started" || !got[1].Closed || got[1].Reason != "NOT_PLANNED" {
		t.Errorf("statuses %+v", got)
	}
}

func TestPlanningStatusesUnsupported(t *testing.T) {
	for name, answer := range map[string]string{
		"unknown field": "FAIL Field 'planningStatuses' doesn't exist on type 'Repository'",
		"none listed":   `{"data":{"repository":{"planningStatuses":{"nodes":[]}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			script(t, map[string]string{ghStatuses: answer})

			if _, err := (Host{Name: "gh"}).PlanningStatuses(t.Context()); !errors.Is(err, ErrUnsupported) {
				t.Errorf("err %v, want ErrUnsupported", err)
			}
		})
	}

	if _, err := (Host{Name: "glab"}).PlanningStatuses(t.Context()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("glab: err %v, want ErrUnsupported", err)
	}
}

func TestSetIssueStatusClosesWhatTheWriteLeftOpen(t *testing.T) {
	done := PlanningStatus{ID: "IS_done", Name: "Done", Closed: true, Reason: "COMPLETED"}
	id := `{"data":{"repository":{"issue":{"id":"I_7"}}}}`

	script(t, map[string]string{
		ghIssueID: id,
		ghSetDone: `{"data":{"setIssueStatus":{"issue":{"state":"CLOSED"}}}}`,
	})

	if err := (Host{Name: "gh"}).SetIssueStatus(t.Context(), "7", done); err != nil {
		t.Fatalf("closed by the write: %v", err)
	}

	script(t, map[string]string{
		ghIssueID:                             id,
		ghSetDone:                             `{"data":{"setIssueStatus":{"issue":{"state":"OPEN"}}}}`,
		"gh issue close 7 --reason completed": "",
	})

	if err := (Host{Name: "gh"}).SetIssueStatus(t.Context(), "7", done); err != nil {
		t.Fatalf("left open: %v", err)
	}
}
