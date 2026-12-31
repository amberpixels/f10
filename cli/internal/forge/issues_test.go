package forge

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// GitLab children come from the work-item hierarchy, labels included.
func TestChildrenFromGitLab(t *testing.T) {
	script(t, map[string]string{
		"glab repo view -F json": `{"path_with_namespace":"group/repo"}`,
		"glab api graphql -f query=" + childItemsQuery + " -f path=group/repo -f iid=71": `{"data":{"project":{
		"workItems":{"nodes":[{"widgets":[{},{"children":{"nodes":[
			{"iid":"72","title":"base","state":"OPEN","webUrl":"https://g/72","description":"",
			 "widgets":[{},{"labels":{"nodes":[{"title":"draft"}]}}]},
			{"iid":"73","title":"gone","state":"CLOSED","webUrl":"https://g/73","description":"","widgets":[]}
		]}}]}]}}}}`,
	})

	kids, err := Host{Name: "glab"}.Children(t.Context(), "71")
	if err != nil {
		t.Fatal(err)
	}

	if len(kids) != 2 || kids[0].Number != "72" || !slices.Equal(kids[0].Labels, []string{"draft"}) ||
		kids[0].URL != "https://g/72" || kids[1].State != "CLOSED" {
		t.Errorf("children = %+v", kids)
	}
}

// A GitLab without work items has no parent link to read.
func TestChildrenWithoutWorkItems(t *testing.T) {
	script(t, map[string]string{
		"glab repo view -F json": `{"path_with_namespace":"group/repo"}`,
		"glab api graphql -f query=" + childItemsQuery + " -f path=group/repo -f iid=71": "FAIL " +
			"Field 'workItems' doesn't exist on type 'Project'",
	})

	if _, err := (Host{Name: "glab"}).Children(t.Context(), "71"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
}

// One issue shape reads both CLIs: object labels against plain ones, iid
// against number, and a merge request's url refused as no issue.
func TestIssueReadsBothCLIs(t *testing.T) {
	script(t, map[string]string{
		"gh issue view 7 --json " + issueFields: `{"number":7,"title":"T","state":"OPEN",` +
			`"url":"https://github.com/o/r/issues/7","labels":[{"name":"bug"}],"assignees":[{"login":"me"}]}`,
		"glab issue view 8 -F json": `{"iid":8,"title":"G","state":"opened",` +
			`"web_url":"https://gitlab.com/o/r/-/issues/8","labels":["bug"],"assignees":[{"username":"you"}]}`,
		"glab issue view 9 -F json": `{"iid":9,"web_url":"https://gitlab.com/o/r/-/merge_requests/9"}`,
	})

	gh, err := Host{Name: "gh"}.Issue(t.Context(), "7")
	if err != nil || gh.Number != "7" || gh.Labels[0] != "bug" || gh.Assignees[0] != "me" {
		t.Errorf("gh issue = %+v, %v", gh, err)
	}

	gl, err := Host{Name: "glab"}.Issue(t.Context(), "8")
	if err != nil || gl.Number != "8" || gl.Labels[0] != "bug" || gl.Assignees[0] != "you" || gl.URL == "" {
		t.Errorf("glab issue = %+v, %v", gl, err)
	}

	_, err = Host{Name: "glab"}.Issue(t.Context(), "9")
	if !errors.Is(err, ErrNotIssue) || err.Error() != "#9 is a pull request, not an issue" {
		t.Errorf("a merge request read as an issue: %v", err)
	}

	if item, err := (Host{Name: "glab"}).Item(t.Context(), "9"); err != nil || !item.Pull {
		t.Errorf("Item = %+v, %v; want the merge request flagged", item, err)
	}
}

// glab's JSON issue view carries no notes, so a read with comments asks the
// notes API, oldest first, leaves out system notes such as label changes, and
// flags internal notes.
func TestIssueWithCommentsReadsGitLabNotes(t *testing.T) {
	notes := "glab api --paginate projects/:fullpath/issues/%s/notes?per_page=100&sort=asc&order_by=created_at"

	script(t, map[string]string{
		"glab issue view 8 -F json": `{"iid":8,"title":"G","state":"opened","web_url":"https://gitlab.com/o/r/-/issues/8"}`,
		fmt.Sprintf(notes, "8"): `[{"id":1,"body":"squash the schema","system":false,"author":{"username":"ann"}},` +
			`{"id":2,"body":"added ~bug label","system":true,"author":{"username":"ann"}}]` + "\n" +
			`[{"id":3,"body":"agreed","system":false,"internal":true,"author":{"username":"bo"}}]`,
		"glab issue view 9 -F json": `{"iid":9,"title":"H","state":"opened","web_url":"https://gitlab.com/o/r/-/issues/9"}`,
		fmt.Sprintf(notes, "9"):     `[]`,
	})

	gl, err := Host{Name: "glab"}.IssueWithComments(t.Context(), "8")
	want := []IssueComment{{Author: "ann", Body: "squash the schema"}, {Author: "bo", Body: "agreed", Internal: true}}

	if err != nil || !slices.Equal(gl.Comments, want) {
		t.Errorf("glab comments = %+v, %v; want %+v", gl.Comments, err, want)
	}

	if bare, err := (Host{Name: "glab"}).IssueWithComments(t.Context(), "9"); err != nil || len(bare.Comments) != 0 {
		t.Errorf("glab issue without notes = %+v, %v", bare.Comments, err)
	}
}

// A create's number comes from the url the CLI prints last, in every issue
// url shape IssuePath accepts.
func TestCreateIssueReadsEveryIssueURL(t *testing.T) {
	for _, tc := range []struct{ host, out, url, number string }{
		{"gh", "https://github.com/o/r/issues/7\n", "https://github.com/o/r/issues/7", "7"},
		{"glab", "Creating issue\nhttps://gitlab.com/g/p/-/issues/8\n", "https://gitlab.com/g/p/-/issues/8", "8"},
		{"glab", "Creating issue\nhttps://gitlab.com/g/p/-/work_items/9\n", "https://gitlab.com/g/p/-/work_items/9", "9"},
	} {
		script(t, map[string]string{
			"gh issue create --title T --body B":                            tc.out,
			"glab issue create --title T --description B --no-editor --yes": tc.out,
		})

		url, number, err := Host{Name: tc.host}.CreateIssue(t.Context(), NewIssue{Title: "T", Body: "B"})
		if err != nil || url != tc.url || number != tc.number {
			t.Errorf("%s create of %q = %q, %q, %v; want %q, %q", tc.host, tc.out, url, number, err, tc.url, tc.number)
		}
	}
}

// glab gets every field as its flag, the estimate under each verb's own
// name. gh gets none of them, since its issues have no such field here.
// It takes the assignee at create as glab does.
func TestIssueFieldsReachGlabAlone(t *testing.T) {
	on, off := true, false
	fields := GitLabFields{
		Milestone: "v2", Weight: "3", DueDate: "2027-01-15", Estimate: "3h30m", Epic: "42", Confidential: &on,
	}

	create := "glab issue create --title T --description B --no-editor --yes --label bug --assignee ann " +
		"--milestone v2 --weight 3 --due-date 2027-01-15 --time-estimate 3h30m --epic 42 --confidential"
	update := "glab issue update 8 --assignee ann --milestone v2 --weight 3 --due-date 2027-01-15 --estimate 3h30m --public"

	script(t, map[string]string{
		create: "https://gitlab.com/g/p/-/work_items/8\n",
		update: "",
		"gh issue create --title T --body B --label bug --assignee ann": "https://github.com/o/r/issues/7\n",
		"gh issue edit 7 --add-assignee ann":                            "",
	})

	n := NewIssue{Title: "T", Body: "B", Labels: []string{"bug"}, Assignee: "ann", Fields: fields}

	for _, host := range []string{"glab", "gh"} {
		if _, _, err := (Host{Name: host}).CreateIssue(t.Context(), n); err != nil {
			t.Errorf("%s create: %v", host, err)
		}
	}

	// update has no flag for the epic, and only it makes an issue public
	fields.Confidential = &off

	if err := (Host{Name: "glab"}).EditIssue(t.Context(), "8", IssueEdit{Assignee: "ann", Fields: fields}); err != nil {
		t.Errorf("glab update: %v", err)
	}

	if err := (Host{Name: "gh"}).EditIssue(t.Context(), "7", IssueEdit{Assignee: "ann", Fields: fields}); err != nil {
		t.Errorf("gh edit: %v", err)
	}
}

// A link goes through the issues API by the project's path. A pair already
// linked is a success, and an unlink removes a relates_to link alone.
func TestLinkIssue(t *testing.T) {
	post := "glab api -X POST projects/:fullpath/issues/8/links -f target_project_id=g/p " +
		"-f target_issue_iid=%s -f link_type=relates_to"

	script(t, map[string]string{
		"glab repo view -F json": `{"path_with_namespace":"g/p"}`,
		fmt.Sprintf(post, "4"):   `{}`,
		fmt.Sprintf(post, "5"):   "FAIL glab: Issue(s) already assigned (HTTP 409)",
		fmt.Sprintf(post, "6"):   "FAIL glab: 404 Not found (HTTP 404)",
		"glab api projects/:fullpath/issues/8/links": `[` +
			`{"iid":4,"issue_link_id":76,"link_type":"relates_to","references":{"full":"other/p#4"}},` +
			`{"iid":4,"issue_link_id":77,"link_type":"relates_to","references":{"full":"g/p#4"}},` +
			`{"iid":5,"issue_link_id":78,"link_type":"blocks"}]`,
		"glab api -X DELETE projects/:fullpath/issues/8/links/77": `{}`,
	})

	gl := Host{Name: "glab"}

	for target, want := range map[string]error{"4": nil, "5": nil, "6": ErrNotFound} {
		if err := gl.LinkIssue(t.Context(), "8", target); !errors.Is(err, want) {
			t.Errorf("link to %s: %v, want %v", target, err, want)
		}
	}

	// 5 is linked as blocks and 9 not at all: neither is this link to remove,
	// and neither is another project's issue 4, whose DELETE is unscripted
	for _, target := range []string{"4", "5", "9"} {
		if err := gl.UnlinkIssue(t.Context(), "8", target); err != nil {
			t.Errorf("unlink from %s: %v", target, err)
		}
	}

	if err := (Host{Name: "gh"}).LinkIssue(t.Context(), "8", "4"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("gh link: %v, want unsupported", err)
	}
}

// glab looks a milestone and an assignee up before it writes, so its refusal
// of either is told apart from a failure that may have left an issue.
func TestClassifyMissingValue(t *testing.T) {
	for _, stderr := range []string{
		"failed to find milestone by title: v9.",
		"failed to find user by name: nobody.",
	} {
		if got := classify(stderr); !errors.Is(got, ErrMissingValue) {
			t.Errorf("classify(%q) = %v", stderr, got)
		}
	}
}

// A parent must not close over a request the list left out, so a full page is
// an error. Each request comes with its head branch and body.
func TestOpenRequestsMissesNone(t *testing.T) {
	page := func(n int) string {
		return "[" + strings.TrimSuffix(
			strings.Repeat(`{"iid":1,"source_branch":"GH-5","description":"b"},`, n),
			",",
		) + "]"
	}

	script(t, map[string]string{
		"gh pr list --state open --limit 1000 --json number,title,state,url,headRefName,body": `[{"number":7,"headRefName":"GH-5/x","body":"Closes #5"}]`,
		"glab mr list --per-page 100 -F json":                                                 page(100),
	})

	prs, err := Host{Name: "gh"}.OpenRequests(t.Context())
	if err != nil || len(prs) != 1 || prs[0].Head != "GH-5/x" || prs[0].Body != "Closes #5" {
		t.Errorf("gh = %+v, %v", prs, err)
	}

	if _, err := (Host{Name: "glab"}).OpenRequests(t.Context()); err == nil {
		t.Error("a full page on glab is no error")
	}
}

// GitHub says why a sub-issue closed: only a completed one delivered something.
func TestChildrenSayWhatWasDropped(t *testing.T) {
	script(t, map[string]string{
		"gh api --paginate repos/{owner}/{repo}/issues/7/sub_issues": `[
			{"number":1,"state":"closed","state_reason":"completed"},
			{"number":2,"state":"closed","state_reason":"not_planned"},
			{"number":3,"state":"closed","state_reason":"duplicate"},
			{"number":4,"state":"open","state_reason":null}]`,
	})

	kids, err := Host{Name: "gh"}.Children(t.Context(), "7")
	if err != nil || len(kids) != 4 {
		t.Fatalf("children = %+v, %v", kids, err)
	}

	for i, want := range []bool{false, true, true, false} {
		if kids[i].Dropped != want {
			t.Errorf("#%s dropped = %v, want %v", kids[i].Number, kids[i].Dropped, want)
		}
	}
}
