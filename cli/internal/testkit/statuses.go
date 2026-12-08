package testkit

import "github.com/amberpixels/f10/cli/internal/forge"

// GhStatuses is the gh call that reads a repository's issue statuses.
const GhStatuses = "gh api graphql -f query=" + forge.PlanningStatusesQuery + " -F owner={owner} -F name={repo}"

// NoStatuses answers GhStatuses for a repository without issue statuses, so
// host issues stay open or closed until a test scripts IssueStatuses.
const NoStatuses = `{"data":{"repository":{"planningStatuses":{"nodes":[]}}}}`

// IssueStatuses answers GhStatuses with GitHub's default set; each id is
// IS_ and the name's first word, lower-cased.
const IssueStatuses = `{"data":{"repository":{"planningStatuses":{"nodes":[
{"id":"IS_backlog","name":"Backlog","category":{"key":"backlog","state":"OPEN","stateReason":null}},
{"id":"IS_todo","name":"Todo","category":{"key":"planned","state":"OPEN","stateReason":null}},
{"id":"IS_in","name":"In progress","category":{"key":"started","state":"OPEN","stateReason":null}},
{"id":"IS_review","name":"In review","category":{"key":"started","state":"OPEN","stateReason":null}},
{"id":"IS_done","name":"Done","category":{"key":"completed","state":"CLOSED","stateReason":"COMPLETED"}},
{"id":"IS_not","name":"Not planned","category":{"key":"not_planned","state":"CLOSED","stateReason":"NOT_PLANNED"}}
]}}}}`

// ScriptIssueStatus scripts moving issue number to statusID: the node id
// read, then the mutation, whose issue reads state afterwards.
func (f *Fakes) ScriptIssueStatus(number, statusID, state string) {
	node := "I_" + number
	f.Script("gh api graphql -f query="+forge.IssueNodeQuery+" -F owner={owner} -F name={repo} -F number="+number,
		`{"data":{"repository":{"issue":{"id":"`+node+`"}}}}`)
	f.Script("gh api graphql -f query="+forge.SetIssueStatusMutation+" -f issue="+node+" -f status="+statusID,
		`{"data":{"setIssueStatus":{"issue":{"state":"`+state+`"}}}}`)
}

// SetIssueStatusCall is the prefix of the mutation moving issue number, for Called.
func SetIssueStatusCall(number string) string {
	return "gh api graphql -f query=" + forge.SetIssueStatusMutation + " -f issue=I_" + number
}
