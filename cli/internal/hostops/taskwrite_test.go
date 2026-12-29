package hostops_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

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

// A --set key that names no field and a milestone are each dropped with one
// warning, and an update of nothing else only reads the repository's fields.
func TestHostUpdateDrops(t *testing.T) {
	f := testkit.NewFakes(t)

	var warn bytes.Buffer

	err := hostops.NewHost("gh", "").Update(t.Context(), &warn, "7",
		hostops.Props{Set: []string{"Sprint=7", "Team=web"}, Milestone: "v2"}, nil)
	if err != nil || strings.Count(warn.String(), "\n") != 3 || len(f.Calls) != 1 || !f.Called(testkit.GhFields) {
		t.Errorf("update = %v, warn %q, calls %q; want three warnings and the fields read alone",
			err, warn.String(), f.Calls)
	}

	if !strings.Contains(warn.String(), "nothing was written") {
		t.Errorf("warn = %q, want it to say nothing was written", warn.String())
	}

	for _, want := range []string{"--set Sprint=7", "--set Team=web", "--milestone v2"} {
		if !strings.Contains(warn.String(), "has no field for "+want+", so it was dropped") {
			t.Errorf("warn = %q, want %s", warn.String(), want)
		}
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
