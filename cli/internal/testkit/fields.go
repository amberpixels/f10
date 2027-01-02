package testkit

import "github.com/amberpixels/f10/cli/internal/forge"

// GhFields is the gh call that reads a repository's issue fields.
const GhFields = "gh api graphql -f query=" + forge.IssueFieldsQuery + " -F owner={owner} -F name={repo}"

// NoFields answers GhFields for a repository without issue fields.
const NoFields = `{"data":{"repository":{"issueFields":{"nodes":[]}}}}`

// IssueFields answers GhFields with one field of each type. Each id is F_
// and the name lower-cased, an option's is O_ and its name lower-cased.
const IssueFields = `{"data":{"repository":{"issueFields":{"nodes":[
{"id":"F_notes","name":"Notes","dataType":"TEXT"},
{"id":"F_estimate","name":"Estimate","dataType":"NUMBER"},
{"id":"F_due","name":"Due","dataType":"DATE"},
{"id":"F_area","name":"Area","dataType":"SINGLE_SELECT","options":[{"id":"O_docks","name":"Docks"},{"id":"O_yard","name":"Yard"}]},
{"id":"F_crew","name":"Crew","dataType":"MULTI_SELECT","options":[{"id":"O_day","name":"Day"},{"id":"O_night","name":"Night"}]}
]}}}}`

// GhFieldValues is the prefix of the gh call that reads an issue's fields.
// The issue's number follows it.
const GhFieldValues = "gh api graphql -f query=" + forge.IssueFieldValuesQuery +
	" -F owner={owner} -F name={repo} -F number="

// GhFacts is GhFieldValues for a repository with issue statuses, which asks
// for the issue's status too.
const GhFacts = "gh api graphql -f query=" + forge.IssueFactsQuery +
	" -F owner={owner} -F name={repo} -F number="

// NoFieldValues answers GhFieldValues for an issue that carries no field.
const NoFieldValues = `{"data":{"repository":{"issue":{"issueFieldValues":{"nodes":[]}}}}}`

// SetIssueFieldsCall is the call writing writes on issue number, whose node
// id is I_ and the number.
func SetIssueFieldsCall(number string, writes ...forge.IssueFieldWrite) string {
	body, err := forge.SetIssueFieldsBody("I_"+number, writes)
	if err != nil {
		panic(err)
	}

	return "gh api graphql --input - < " + body
}

// ScriptIssueFields scripts writing writes on issue number: the node id
// read, then the mutation.
func (f *Fakes) ScriptIssueFields(number string, writes ...forge.IssueFieldWrite) {
	f.Script("gh api graphql -f query="+forge.IssueNodeQuery+" -F owner={owner} -F name={repo} -F number="+number,
		`{"data":{"repository":{"issue":{"id":"I_`+number+`"}}}}`)
	f.Script(SetIssueFieldsCall(number, writes...), `{"data":{"setIssueFieldValue":{"issue":{"id":"I_`+number+`"}}}}`)
}
