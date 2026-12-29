package hostops_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Host issues take a comment through each CLI's own verb, and refuse a
// pull request's number.
func TestHostComment(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script(
		"gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/issues/7"}`,
	)
	f.Script("gh issue comment 7 --body hi", "https://github.com/o/r/issues/7#issuecomment-1\n")
	f.Script("glab issue view 7 -F json", `{"web_url":"https://gitlab.example.com/g/r/-/issues/7"}`)
	f.Script("glab issue note 7 --message hi", "")
	f.Script(
		"gh issue view 8 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/pull/8"}`,
	)

	if got, err := hostops.NewHost("gh", "").CommentIssue(t.Context(), "7", "hi"); err != nil ||
		got != "https://github.com/o/r/issues/7#issuecomment-1" {
		t.Errorf("gh comment = %q, %v", got, err)
	}

	if got, err := hostops.NewHost("glab", "").CommentIssue(t.Context(), "7", "hi"); err != nil || got != "" {
		t.Errorf("glab comment = %q, %v; want no url", got, err)
	}

	if _, err := hostops.NewHost("gh", "").
		CommentIssue(t.Context(), "8", "hi"); err == nil ||
		f.Called("gh issue comment 8") {
		t.Errorf("comment on a pull request: err = %v", err)
	}
}

// A host update moves the priority label, adds labels and the assignee,
// then closes; the level's other labels come off.
func TestHostUpdate(t *testing.T) {
	f := testkit.NewFakes(t)

	view := `{"url":"https://github.com/o/r/issues/7","labels":[{"name":"P2"},{"name":"bug"}],` +
		`"assignees":[{"login":"bob"},{"login":"Ann"}]}`
	f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees", view)
	f.Script(
		"gh issue edit 7 --add-label shipped --add-label p1 --remove-label P2 --add-assignee ann --remove-assignee bob",
		"",
	)
	f.Script("gh issue close 7", "")
	f.Script("glab issue view 7 -F json", `{"web_url":"https://gitlab.example.com/g/r/-/issues/7","labels":["P2"]}`)
	f.Script("glab issue update 7 --label p1 --unlabel P2", "")
	f.Script("glab issue reopen 7", "")

	priorities := map[string]string{"p1": "high", "p2": "medium"}

	err := hostops.NewHost("gh", "").Update(t.Context(), io.Discard, "7",
		hostops.Props{Status: "Closed", Priority: "high", Labels: []string{"shipped"}, Assignee: "ann"}, priorities)
	if err != nil || !f.Called("gh issue close 7") {
		t.Errorf("gh update: %v", err)
	}

	if err := hostops.NewHost(
		"glab",
		"",
	).Update(t.Context(), io.Discard, "7", hostops.Props{Status: "open", Priority: "high"}, priorities); err != nil ||
		!f.Called("glab issue reopen 7") {
		t.Errorf("glab update: %v", err)
	}

	// @me keeps the signed-in login and drops the others
	f.Script("gh api user", `{"login":"Ann"}`)
	f.Script("gh issue edit 7 --add-assignee @me --remove-assignee bob", "")

	if err := hostops.NewHost("gh", "").
		Update(t.Context(), io.Discard, "7", hostops.Props{Assignee: "@me"}, priorities); err != nil ||
		!f.Called("gh issue edit 7 --add-assignee @me --remove-assignee bob") {
		t.Errorf("gh update @me: %v", err)
	}

	for _, p := range []hostops.Props{
		{Status: "In progress"},
		{Priority: "urgent"},
	} {
		if err := hostops.NewHost("gh", "").Update(t.Context(), io.Discard, "7", p, priorities); err == nil {
			t.Errorf("%+v: accepted", p)
		}
	}
}

// A milestone reaches a driver as a flag and counts as a write. The kind is
// neither, since it rides beside the labels it became.
func TestPropsMilestoneAndKind(t *testing.T) {
	t.Parallel()

	p := hostops.Props{Milestone: "v2", Kind: "bug"}
	if got := strings.Join(p.Args(), " "); p.Empty() || got != "--milestone v2" {
		t.Errorf("Args = %q, Empty = %v; want the milestone alone", got, p.Empty())
	}

	if !(hostops.Props{Kind: "bug"}).Empty() {
		t.Error("a kind alone counted as a write")
	}
}

// A --set key that names no field is dropped with one warning, and an
// update of nothing else only reads the repository's fields.
func TestHostUpdateDrops(t *testing.T) {
	f := testkit.NewFakes(t)

	var warn bytes.Buffer

	err := hostops.NewHost("gh", "").Update(t.Context(), &warn, "7",
		hostops.Props{Set: []string{"Sprint=7", "Team=web"}}, nil)
	if err != nil || strings.Count(warn.String(), "\n") != 2 || len(f.Calls) != 1 || !f.Called(testkit.GhFields) {
		t.Errorf("update = %v, warn %q, calls %q; want two warnings and the fields read alone",
			err, warn.String(), f.Calls)
	}

	if !strings.Contains(warn.String(), "nothing was written") {
		t.Errorf("warn = %q, want it to say nothing was written", warn.String())
	}

	for _, want := range []string{"--set Sprint=7", "--set Team=web"} {
		if !strings.Contains(warn.String(), "has no field for "+want+", so it was dropped") {
			t.Errorf("warn = %q, want %s", warn.String(), want)
		}
	}
}

// A GitHub issue takes a milestone: alone, it is one edit and no warning.
func TestHostUpdateMilestone(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("gh issue view 7 --json "+testkit.ReadFields, `{"url":"https://github.com/o/r/issues/7"}`)
	f.Script("gh issue edit 7 --milestone v2", "")

	var warn bytes.Buffer

	err := hostops.NewHost("gh", "").Update(t.Context(), &warn, "7", hostops.Props{Milestone: "v2"}, nil)
	if err != nil || warn.Len() != 0 || !f.Called("gh issue edit 7 --milestone v2") {
		t.Errorf("update = %v, warn %q, calls %q", err, warn.String(), f.Calls)
	}
}

// A kind is filed as the issue type where the repository has an enabled one
// of its name, and its built-in label is left out. A label the caller
// passed stays. With no such type, a disabled one, an older gh or a failed
// lookup, the label is filed as before.
func TestHostUpdateFilesTheKindAsTheIssueType(t *testing.T) {
	typed := "gh issue view 7 --json " + testkit.TypedReadFields
	plain := "gh issue view 7 --json " + testkit.ReadFields
	issue := `{"url":"https://github.com/o/r/issues/7"}`

	for _, tc := range []struct {
		name, version, types, view, issue string
		failTypes                         bool
		props                             hostops.Props
		edit                              string
	}{
		{
			"a type of that name", testkit.TypedGh, testkit.IssueTypes, typed, issue, false,
			hostops.Props{Kind: "bug", Labels: []string{"bug"}, KindLabels: []string{"bug"}},
			"gh issue edit 7 --type Bug",
		},
		{
			"a kind with no label", testkit.TypedGh, testkit.IssueTypes, typed, issue, false,
			hostops.Props{Kind: "feature"},
			"gh issue edit 7 --type Feature",
		},
		{
			"the caller's own label stays", testkit.TypedGh, testkit.IssueTypes, typed, issue, false,
			hostops.Props{Kind: "bug", Labels: []string{"bug", "ui"}},
			"gh issue edit 7 --add-label bug --add-label ui --type Bug",
		},
		{
			"no type of that name", testkit.TypedGh, testkit.IssueTypes, typed, issue, false,
			hostops.Props{Kind: "refactor", Labels: []string{"refactor"}, KindLabels: []string{"refactor"}},
			"gh issue edit 7 --add-label refactor",
		},
		{
			"a disabled type", testkit.TypedGh, testkit.IssueTypes, typed, issue, false,
			hostops.Props{Kind: "spike", Labels: []string{"spike"}, KindLabels: []string{"spike"}},
			"gh issue edit 7 --add-label spike",
		},
		{
			"a type of another kind comes off", testkit.TypedGh, testkit.IssueTypes, typed,
			`{"url":"https://github.com/o/r/issues/7","issueType":{"name":"Bug"}}`, false,
			hostops.Props{Kind: "refactor", Labels: []string{"refactor"}, KindLabels: []string{"refactor"}},
			"gh issue edit 7 --add-label refactor --remove-type",
		},
		{
			"a type that names no kind stays", testkit.TypedGh, testkit.IssueTypes, typed,
			`{"url":"https://github.com/o/r/issues/7","issueType":{"name":"Task"}}`, false,
			hostops.Props{Kind: "refactor", Labels: []string{"refactor"}, KindLabels: []string{"refactor"}},
			"gh issue edit 7 --add-label refactor",
		},
		{
			"an older gh", testkit.OldGh, testkit.IssueTypes, plain, issue, false,
			hostops.Props{Kind: "bug", Labels: []string{"bug"}, KindLabels: []string{"bug"}},
			"gh issue edit 7 --add-label bug",
		},
		{
			"a failed lookup", testkit.TypedGh, "", typed, issue, true,
			hostops.Props{Kind: "bug", Labels: []string{"bug"}, KindLabels: []string{"bug"}},
			"gh issue edit 7 --add-label bug",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			f.Script(testkit.GhVersion, tc.version)
			f.Script(testkit.GhTypes, tc.types)

			if tc.failTypes {
				f.Fail(testkit.GhTypes, shell.Result{Code: 1, Stderr: "HTTP 502"})
			}

			f.Script(tc.view, tc.issue)
			f.Script(tc.edit, "")

			err := hostops.NewHost("gh", "").Update(t.Context(), io.Discard, "7", tc.props, nil)
			if err != nil || !f.Called(tc.edit) {
				t.Errorf("update = %v, calls %q; want %q", err, f.Calls, tc.edit)
			}
		})
	}
}

// GitLab takes no issue under an issue, so the link is refused without a
// call and create warns.
func TestLinkParentGitLab(t *testing.T) {
	f := testkit.NewFakes(t)

	if err := hostops.NewHost("glab", "").LinkParent(t.Context(), "7", "12"); !errors.Is(err, forge.ErrNoIssueParent) {
		t.Errorf("linkParent = %v", err)
	}

	if f.Called("glab api") {
		t.Error("glab was called")
	}
}

// An After: line is replaced in place, appended when missing, and dropped
// with an empty id; a body already saying so is not edited.
func TestWithAfter(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ body, id, want string }{
		{"text\n\nAfter: FT-1\n", "FT-2", "text\n\nAfter: FT-2\n"},
		{"text\n\nAfter: [FT-1: base](https://x/1)\n", "FT-2", "text\n\nAfter: FT-2\n"},
		{"text\n", "FT-2", "text\n\nAfter: FT-2\n"},
		{"text\n\nAfter: FT-1\nmore\n", "", "text\n\nmore\n"},
		{"text\n", "", "text\n"},
		{"text\n  After: indented is not the line\n", "FT-3", "text\n  After: indented is not the line\n\nAfter: FT-3\n"},
	} {
		if got := hostops.WithAfter(c.body, c.id); got != c.want {
			t.Errorf("WithAfter(%q, %q) = %q, want %q", c.body, c.id, got, c.want)
		}
	}
}

func TestHostSetAfter(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/issues/7","body":"do it\n"}`)
	f.Script("gh issue edit 7 --body do it\n\nAfter: FT-4\n", "")
	f.Script("glab issue view 7 -F json",
		`{"web_url":"https://gitlab.example.com/g/r/-/issues/7","description":"do it\n\nAfter: FT-4\n"}`)

	if was, err := hostops.NewHost("gh", "").SetAfter(t.Context(), "7", "FT-4"); err != nil || was != "" ||
		!f.Called("gh issue edit 7 --body") {
		t.Errorf("gh SetAfter: %q, %v", was, err)
	}

	if was, err := hostops.NewHost("glab", "").SetAfter(t.Context(), "7", "FT-4"); err != nil || was != "FT-4" ||
		f.Called("glab issue update 7") {
		t.Errorf("glab SetAfter rewrote a body that already says so: %q, %v", was, err)
	}

	// an older gh and GitLab have no blocked-by link, and say nothing of it
	var warn bytes.Buffer

	hostops.NewHost("gh", "").FollowAfter(t.Context(), &warn, "7", "4", "")
	hostops.NewHost("glab", "").FollowAfter(t.Context(), &warn, "7", "4", "")

	if f.Called("gh issue view 7 --json blockedBy") || warn.Len() != 0 {
		t.Errorf("a host without blocked-by links was asked for one: %v, warn %q", f.Calls, warn.String())
	}
}

// The blocked-by link follows the After: line. The new base is linked when
// it is not yet, and the base the old line named comes off. A link to any
// other issue stays. A rerun over an unchanged line adds a missing link.
func TestHostSetAfterFollowsWithABlockedByLink(t *testing.T) {
	view := "gh issue view 7 --json " + testkit.TypedReadFields
	was := func(id string) string { return strings.TrimPrefix(id, "FT-") }

	for _, tc := range []struct {
		name, body, linked, id, base string
		calls, never                 []string
	}{
		{
			"a new line", "do it\n", "", "FT-4", "4",
			[]string{"gh issue edit 7 --body", "gh issue edit 7 --add-blocked-by 4"},
			[]string{"--remove-blocked-by"},
		},
		{
			"a changed base", "do it\n\nAfter: FT-3\n", `{"number":3},{"number":9}`, "FT-4", "4",
			[]string{"gh issue edit 7 --add-blocked-by 4", "gh issue edit 7 --remove-blocked-by 3"},
			[]string{"--remove-blocked-by 9"},
		},
		{
			"none", "do it\n\nAfter: FT-3\n", `{"number":3}`, "", "",
			[]string{"gh issue edit 7 --body", "gh issue edit 7 --remove-blocked-by 3"},
			[]string{"--add-blocked-by"},
		},
		{
			"an unchanged line with the link missing", "do it\n\nAfter: FT-4\n", "", "FT-4", "4",
			[]string{"gh issue edit 7 --add-blocked-by 4"},
			[]string{"gh issue edit 7 --body"},
		},
		{
			"a link already there", "do it\n\nAfter: FT-4\n", `{"number":4}`, "FT-4", "4",
			nil,
			[]string{"gh issue edit"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			f.Script(testkit.GhVersion, testkit.TypedGh)
			f.Script(view, `{"url":"https://github.com/o/r/issues/7","body":`+strconv.Quote(tc.body)+`}`)
			f.Script("gh issue view 7 --json blockedBy", `{"blockedBy":{"nodes":[`+tc.linked+`]}}`)
			f.Defaults["gh issue edit 7"] = ""

			var warn bytes.Buffer

			h := hostops.NewHost("gh", "")

			named, err := h.SetAfter(t.Context(), "7", tc.id)
			h.FollowAfter(t.Context(), &warn, "7", tc.base, was(named))

			if err != nil || warn.Len() != 0 {
				t.Fatalf("SetAfter = %v, warn %q", err, warn.String())
			}

			for _, c := range tc.calls {
				if !f.Called(c) {
					t.Errorf("no call %q in %q", c, f.Calls)
				}
			}

			for _, c := range tc.never {
				if slices.ContainsFunc(f.Calls, func(call string) bool { return strings.Contains(call, c) }) {
					t.Errorf("call %q in %q", c, f.Calls)
				}
			}
		})
	}
}

// The After: line is the record, so a link the host refuses is a warning
// that names both tasks, and the write still succeeds.
func TestHostSetAfterWarnsWhenTheLinkFails(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhVersion, testkit.TypedGh)
	f.Script(
		"gh issue view 7 --json "+testkit.TypedReadFields,
		`{"url":"https://github.com/o/r/issues/7","body":"do it\n"}`,
	)
	f.Script("gh issue edit 7 --body do it\n\nAfter: FT-4\n", "")
	f.Script("gh issue view 7 --json blockedBy", `{"blockedBy":{"nodes":[]}}`)
	f.Fail("gh issue edit 7 --add-blocked-by 4", shell.Result{Code: 1, Stderr: "#4 is a pull request"})

	h := hostops.NewHost("gh", "")
	h.Prefix = "FT"

	var warn bytes.Buffer

	if _, err := h.SetAfter(t.Context(), "7", "FT-4"); err != nil {
		t.Fatalf("SetAfter = %v, want the line to stand", err)
	}

	h.FollowAfter(t.Context(), &warn, "7", "4", "")

	for _, want := range []string{"After: line of FT-7 was written", "blocked by FT-4", "#4 is a pull request"} {
		if !strings.Contains(warn.String(), want) {
			t.Errorf("warn = %q, want %q", warn.String(), want)
		}
	}
}

// Parent reads the sub-issue link off the issue: one in this repository is
// its number, none or one in another repository is "", and GitLab refuses.
func TestHostParent(t *testing.T) {
	f := testkit.NewFakes(t)

	repo := `"repository_url":"https://api.github.com/repos/o/r"`
	f.Script("gh api repos/{owner}/{repo}/issues/7",
		`{"id":70,`+repo+`,"parent_issue_url":"https://api.github.com/repos/o/r/issues/3"}`)
	f.Script("gh api repos/{owner}/{repo}/issues/8", `{"id":80,`+repo+`,"parent_issue_url":null}`)
	f.Script("gh api repos/{owner}/{repo}/issues/9",
		`{"id":90,`+repo+`,"parent_issue_url":"https://api.github.com/repos/o/other/issues/3"}`)

	h := hostops.NewHost("gh", "")
	for child, want := range map[string]string{"7": "3", "8": "", "9": ""} {
		got, err := h.Parent(t.Context(), child)
		if err != nil || got != want {
			t.Errorf("Parent(%s) = %q, %v; want %q", child, got, err, want)
		}
	}

	if _, err := hostops.NewHost("glab", "").Parent(t.Context(), "7"); !errors.Is(err, forge.ErrNoIssueParent) {
		t.Errorf("GitLab: err = %v", err)
	}
}

// On a GitHub with issue statuses, a status that is not open or closed is
// looked up by name and written with the status mutation; an unknown name
// lists the repository's statuses before anything is written.
func TestHostUpdateNativeStatus(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script(testkit.GhStatuses, testkit.IssueStatuses)
	f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/issues/7"}`)
	f.ScriptIssueStatus("7", "IS_review", "OPEN")

	h := hostops.NewHost("gh", t.TempDir())
	if err := h.Update(t.Context(), io.Discard, "7", hostops.Props{Status: "in review"}, nil); err != nil ||
		!f.Called(testkit.SetIssueStatusCall("7")) {
		t.Errorf("in review: %v", err)
	}

	err := h.Update(t.Context(), io.Discard, "8", hostops.Props{Status: "Shipping"}, nil)
	if err == nil || !strings.Contains(err.Error(), "In review, Done, Not planned") || f.Called("gh issue view 8") {
		t.Errorf("unknown name: %v", err)
	}

	if !h.HasStatuses(t.Context()) || hostops.NewHost("glab", t.TempDir()).HasStatuses(t.Context()) {
		t.Error("HasStatuses: want gh yes, glab no")
	}
}

// A word that is both an alias and a status name, such as Done, takes the
// status, so the issue shows Done and not only closed.
func TestHostUpdateDonePrefersTheStatus(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script(testkit.GhStatuses, testkit.IssueStatuses)
	f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/issues/7"}`)
	f.ScriptIssueStatus("7", "IS_done", "CLOSED")

	err := hostops.NewHost("gh", t.TempDir()).Update(t.Context(), io.Discard, "7", hostops.Props{Status: "Done"}, nil)
	if err != nil || !f.Called(testkit.SetIssueStatusCall("7")) || f.Called("gh issue close 7") {
		t.Errorf("Done: %v", err)
	}
}

// A status alone writes the status and nothing else: the issue is neither
// read nor renamed, so a status moment leaves a hand-written title alone.
// With a label beside it, the update reads the issue and edits it as before.
func TestHostUpdateStatusAloneReadsNothing(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script(testkit.GhStatuses, testkit.IssueStatuses)
	f.ScriptIssueStatus("7", "IS_in", "OPEN")
	f.Script("gh issue close 8", "")

	h := hostops.NewHost("gh", t.TempDir())

	if err := h.Update(t.Context(), io.Discard, "7", hostops.Props{Status: "In progress"}, nil); err != nil ||
		!f.Called(testkit.SetIssueStatusCall("7")) {
		t.Errorf("in progress: %v", err)
	}

	if err := h.Update(t.Context(), io.Discard, "8", hostops.Props{Status: "closed"}, nil); err != nil {
		t.Errorf("closed: %v", err)
	}

	if f.Called("gh issue view") || f.Called("gh issue edit") {
		t.Errorf("a status-only update read or edited the issue: %v", f.Calls)
	}
}

// "not planned" on a host with no status list closes with GitHub's reason,
// since a bare close reads as completed there; GitLab has no reason to give.
func TestHostUpdateNotPlanned(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(`gh issue close 7 --reason not planned`, "")
	f.Script("glab issue close 7", "")

	err := hostops.NewHost("gh", "").Update(t.Context(), io.Discard, "7", hostops.Props{Status: "not planned"}, nil)
	if err != nil || !f.Called(`gh issue close 7 --reason not planned`) {
		t.Errorf("gh: %v, calls %v", err, f.Calls)
	}

	err = hostops.NewHost("glab", "").Update(t.Context(), io.Discard, "7", hostops.Props{Status: "not planned"}, nil)
	if err != nil || !f.Called("glab issue close 7") {
		t.Errorf("glab: %v, calls %v", err, f.Calls)
	}
}

// task read names the kind from the issue type first, then from the labels,
// so an issue typed Bug with no bug label still reads as a bug.
func TestIssueDocTakesTheKindFromTheType(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhVersion, testkit.TypedGh)
	f.Script("gh issue view 7 --json "+testkit.ReadFields+",comments,issueType",
		`{"url":"https://github.com/o/r/issues/7","title":"t","state":"OPEN","labels":[{"name":"tech-debt"}],`+
			`"issueType":{"name":"Bug"}}`)
	f.Script("gh issue view 8 --json "+testkit.ReadFields+",comments,issueType",
		`{"url":"https://github.com/o/r/issues/8","title":"t","state":"OPEN","labels":[{"name":"tech-debt"}],`+
			`"issueType":{"name":"Task"}}`)

	h := hostops.NewHost("gh", "")

	for number, want := range map[string]string{"7": "kind: bug", "8": "kind: refactor"} {
		doc, _, err := h.IssueDoc(t.Context(), "FT-"+number, number, facts.StaleAfter{}, facts.BuiltinKindOf)
		if err != nil || !strings.Contains(doc, " · "+want+" · ") {
			t.Errorf("#%s: doc = %q, %v; want %s", number, doc, err, want)
		}
	}
}

// A GitLab issue takes the milestone and four of its --set keys in the one
// update. A key it does not know is dropped with a warning, and so is the
// epic, which glab's update has no flag for.
func TestHostUpdateGitLabFields(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script("glab issue view 7 -F json", `{"iid":7,"web_url":"https://gitlab.example.com/g/r/-/issues/7"}`)
	f.Script("glab issue update 7 --assignee ann --milestone v2 --due-date 2027-01-15 --estimate 1w 2d --public", "")

	var warn bytes.Buffer

	err := hostops.NewHost("glab", "").Update(t.Context(), &warn, "7", hostops.Props{
		Assignee: "ann", Milestone: "v2",
		Set: []string{"due_date=2027-01-15", "estimate=1w 2d", "confidential=false", "epic=42", "Sprint=7"},
	}, nil)
	if err != nil || !f.Called("glab issue update 7 --assignee ann --milestone v2") {
		t.Fatalf("update = %v, calls %q", err, f.Calls)
	}

	for _, want := range []string{
		"glab's issue update has no field for --set epic=42",
		"a GitLab issue has no field for --set Sprint=7",
	} {
		if !strings.Contains(warn.String(), want+", so it was dropped; the task was still updated") {
			t.Errorf("warn = %q, want %q", warn.String(), want)
		}
	}

	if strings.Count(warn.String(), "\n") != 2 {
		t.Errorf("warn = %q, want two drops alone", warn.String())
	}
}

// A value no glab flag would take is refused before any call: glab would
// create or half-update the issue before GitLab refused some of them.
func TestHostFieldsRefuseABadValue(t *testing.T) {
	f := testkit.NewFakes(t)

	for _, kv := range []string{
		"weight=heavy", "weight=-1", "weight=", "due_date=tomorrow", "estimate=banana", "estimate=3",
		"epic=0", "epic=big", "confidential=yes",
	} {
		err := hostops.NewHost("glab", "").Update(t.Context(), io.Discard, "7", hostops.Props{Set: []string{kv}}, nil)
		if err == nil || !strings.Contains(err.Error(), "--set "+kv) {
			t.Errorf("%s: err = %v, want a refusal naming it", kv, err)
		}
	}

	if f.Called("glab") {
		t.Errorf("glab was called for refused input: %q", f.Calls)
	}

	// GitHub maps none of the keys, so the same pair is a drop there
	var warn bytes.Buffer
	if err := hostops.NewHost("gh", "").
		Update(t.Context(), &warn, "7", hostops.Props{Set: []string{"weight=heavy"}}, nil); err != nil ||
		!strings.Contains(warn.String(), "a GitHub issue has no field for --set weight=heavy") {
		t.Errorf("gh: %v, warn %q", err, warn.String())
	}
}

// GitLab stores no weight on a tier without one and says nothing, so the
// issue is read back and the drop is warned about. A weight that took, and
// a weight of 0, warn about nothing.
func TestHostUpdateWarnsAboutAWeightTheTierDropped(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script("glab issue update 7 --weight 3", "")
	f.Script("glab issue update 7 --weight 0", "")

	for _, tc := range []struct {
		set, read string
		warns     bool
	}{
		{"weight=3", `{"iid":7,"weight":0}`, true},
		{"weight=3", `{"iid":7,"weight":3}`, false},
		{"weight=0", `{"iid":7,"weight":0}`, false},
	} {
		f.Script("glab issue view 7 -F json", tc.read)

		var warn bytes.Buffer

		err := hostops.NewHost("glab", "").Update(t.Context(), &warn, "7", hostops.Props{Set: []string{tc.set}}, nil)

		want := "this GitLab project's tier has no field for --set " + tc.set +
			", so it was dropped; the task was still updated"
		if err != nil || strings.Contains(warn.String(), want) != tc.warns || (!tc.warns && warn.Len() > 0) {
			t.Errorf("%s read as %s: err %v, warn %q", tc.set, tc.read, err, warn.String())
		}
	}
}

// A read back that fails says so: the weight was sent, and whether the tier
// stored it is unknown.
func TestHostUpdateWarnsWhenTheReadBackFails(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script("glab issue update 7 --weight 3", "")
	f.Answers["glab issue view 7 -F json"] = []shell.Result{
		{Stdout: `{"iid":7}`}, {Code: 1, Stderr: "502 Bad Gateway"},
	}

	var warn bytes.Buffer

	err := hostops.NewHost("glab", "").Update(t.Context(), &warn, "7", hostops.Props{Set: []string{"weight=3"}}, nil)
	if err != nil || !strings.Contains(warn.String(), "--set weight=3 was sent, but reading the issue back failed") {
		t.Errorf("update = %v, warn %q", err, warn.String())
	}
}

// A status alone still reads nothing on GitLab, and so does a status beside
// properties that were all dropped.
func TestHostUpdateStatusAloneReadsNothingOnGitLab(t *testing.T) {
	f := testkit.NewFakes(t)

	f.Script("glab issue close 7", "")

	err := hostops.NewHost("glab", "").Update(t.Context(), io.Discard, "7",
		hostops.Props{Status: "closed", Set: []string{"Sprint=7", "epic=42"}}, nil)
	if err != nil || f.Called("glab issue view") || f.Called("glab issue update") {
		t.Errorf("update = %v, calls %q; want the close alone", err, f.Calls)
	}
}
