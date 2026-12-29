package testkit

import "github.com/amberpixels/f10/cli/internal/forge"

// GhStatuses is the gh call that reads a repository's issue statuses.
const GhStatuses = "gh api graphql -f query=" + forge.PlanningStatusesQuery + " -F owner={owner} -F name={repo}"

// NoStatuses answers GhStatuses for a repository without issue statuses, so
// host issues stay open or closed until a test scripts IssueStatuses.
const NoStatuses = `{"data":{"repository":{"planningStatuses":{"nodes":[]}}}}`

// IssueStatuses answers GhStatuses with GitHub's default set. Each id is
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

// GhVersion is the call that reads gh's version. OldGh answers it by
// default, so issues carry no type and no blocked-by link until a test
// scripts TypedGh.
const (
	GhVersion = "gh --version"
	OldGh     = "gh version 2.93.0 (2026-05-20)\n"
	TypedGh   = "gh version 2.94.0 (2026-06-10)\n"
)

// GhTypes is the gh call that reads a repository's issue types, and
// IssueTypes answers it with GitHub's default set.
const (
	GhTypes    = "gh api graphql -f query=" + forge.IssueTypesQuery + " -F owner={owner} -F name={repo}"
	IssueTypes = `{"data":{"repository":{"issueTypes":{"nodes":[
{"name":"Task","isEnabled":true},{"name":"Bug","isEnabled":true},{"name":"Feature","isEnabled":true},
{"name":"Spike","isEnabled":false}]}}}}`
)

// ReadFields is the field list of a single issue's read, and TypedReadFields
// the one a gh that knows issue types is asked for.
const (
	ReadFields      = "number,title,state,labels,createdAt,url,body,assignees"
	TypedReadFields = ReadFields + ",issueType"
)
