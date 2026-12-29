package tasksource_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// On GitHub a re-link moves the issue from the parent it has, an unlink
// removes it from the parent the issue names, and an issue with no parent
// is left alone; GitLab takes no issue parent, which update answers with
// exit 3.
func TestHostRelink(t *testing.T) {
	f := testkit.NewFakes(t)
	gh := hostops.NewHost("gh", "")

	f.Script("gh api repos/{owner}/{repo}/issues/12",
		`{"id":555,"parent_issue_url":"https://api.github.com/repos/o/r/issues/3"}`)
	f.Script("gh api -X POST repos/{owner}/{repo}/issues/7/sub_issues -F sub_issue_id=555 -F replace_parent=true",
		`{}`)
	f.Script("gh api -X DELETE repos/o/r/issues/3/sub_issue -F sub_issue_id=555", `{}`)

	if err := gh.Relink(t.Context(), "7", "12"); err != nil ||
		!f.Called("gh api -X POST repos/{owner}/{repo}/issues/7/sub_issues") {
		t.Errorf("relink to 7: %v", err)
	}

	if err := gh.Relink(t.Context(), "", "12"); err != nil ||
		!f.Called("gh api -X DELETE repos/o/r/issues/3/sub_issue -F sub_issue_id=555") {
		t.Errorf("unlink: %v", err)
	}

	f.Script("gh api repos/{owner}/{repo}/issues/13", `{"id":556}`)

	before := len(f.Calls)

	if err := gh.Relink(t.Context(), "", "13"); err != nil || len(f.Calls) != before+1 {
		t.Errorf("unlink with no parent: %v", err)
	}

	err := tasksource.TasksFor(testkit.ChildTarget(t, "glab")).Relink(t.Context(), &bytes.Buffer{},
		ref.Ref{ID: "FT-12", Number: "12"}, "7", tasksource.UnwrittenNothing)
	if testkit.ExitCode(err) != ui.ExitDeclined {
		t.Errorf("glab relink: err = %v, want exit %d", err, ui.ExitDeclined)
	}
}

// SetBody writes the whole body on either host, and nothing once the issue
// was edited after the caller read it.
func TestHostSetBody(t *testing.T) {
	f := testkit.NewFakes(t)
	r := ref.Ref{ID: "FT-12", Number: "12"}

	f.Script("gh issue view 12 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/issues/12","body":"old"}`)
	f.Script("gh issue edit 12 --body new", "")
	f.Script("glab issue view 12 -F json",
		`{"web_url":"https://gitlab.example.com/g/r/-/issues/12","description":"old"}`)
	f.Script("glab issue update 12 --description new", "")

	for cli, edit := range map[string]string{
		"gh": "gh issue edit 12", "glab": "glab issue update 12",
	} {
		src := tasksource.TasksFor(testkit.ChildTarget(t, cli))

		if b, err := src.Body(t.Context(), r); err != nil || b.Text != "old" || b.Plain {
			t.Errorf("%s body = %+v, %v", cli, b, err)
		}

		if err := src.SetBody(t.Context(), r, "older", "new"); !errors.Is(err, tasksource.ErrBodyChanged) ||
			f.Called(edit) {
			t.Errorf("%s over an edit: err = %v, want ErrBodyChanged and no write", cli, err)
		}

		if err := src.SetBody(t.Context(), r, "old", "new"); err != nil || !f.Called(edit) {
			t.Errorf("%s write: %v", cli, err)
		}
	}
}

// With no driver, a host tracker creates an issue: the labels and the
// priority's label in the create, the number read from the printed url,
// then the parent link by the child's database id.
func TestHostCreate(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")
	tg.Effective.PriorityLabels = map[string]string{"p1": "high"}

	f.Script("gh issue create --title Add it --body the body --label draft --label p1",
		"Creating issue in o/r\n\nhttps://github.com/o/r/issues/12\n")
	f.Script("gh api repos/{owner}/{repo}/issues/12", `{"id":555,"number":12}`)
	f.Script("gh api -X POST repos/{owner}/{repo}/issues/7/sub_issues -F sub_issue_id=555 -F replace_parent=true", `{}`)

	var warn bytes.Buffer

	r, url, err := tasksource.TasksFor(tg).Create(t.Context(), &warn, tasksource.NewTask{
		Doc:    "# Add it\n\nthe body\n",
		Props:  hostops.Props{Priority: "high", Labels: []string{"draft"}},
		Parent: ref.Ref{ID: "FT-7", Number: "7"},
	})
	if err != nil || r.ID != "FT-12" || url != "https://github.com/o/r/issues/12" || warn.Len() > 0 {
		t.Errorf("hostCreate = %+v, %q, %v, %q", r, url, err, warn.String())
	}

	if !f.Called("gh api -X POST repos/{owner}/{repo}/issues/7/sub_issues -F sub_issue_id=555 -F replace_parent=true") {
		t.Error("the subtask was not linked")
	}
}

// The issue exists once created, so a failed parent link is a warning with
// the id still returned, never an error that invites a second create.
func TestHostCreateLinkFailureWarns(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Script("gh issue create --title A --body ", "https://github.com/o/r/issues/12\n")
	f.Fail("gh api repos/{owner}/{repo}/issues/12", shell.Result{Code: 1, Stderr: "HTTP 502"})

	var warn bytes.Buffer

	r, _, err := tasksource.TasksFor(
		tg,
	).Create(t.Context(), &warn, tasksource.NewTask{Doc: "# A\n", Parent: ref.Ref{ID: "FT-7", Number: "7"}})
	if err != nil || r.ID != "FT-12" || !strings.Contains(warn.String(), "not linked under FT-7") {
		t.Errorf("hostCreate = %+v, %v, %q; want the id and a warning", r, err, warn.String())
	}
}

// A closed status or an unmapped priority is refused before anything is
// created. A create printing no issue url may still have
// made one.
func TestHostCreateRefusals(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	for _, p := range []hostops.Props{{Status: "closed"}, {Priority: "urgent"}} {
		if _, _, err := tasksource.TasksFor(tg).
			Create(t.Context(), &bytes.Buffer{}, tasksource.NewTask{Doc: "# A\n", Props: p}); err == nil {
			t.Errorf("%+v: no error", p)
		}
	}

	if f.Called("gh issue create") {
		t.Error("an issue was created for refused input")
	}

	f.Script("gh issue create --title A --body ", "done\n")

	if _, _, err := tasksource.TasksFor(tg).
		Create(t.Context(), &bytes.Buffer{}, tasksource.NewTask{Doc: "# A\n"}); err == nil ||
		!strings.Contains(err.Error(), tasksource.MayExist) {
		t.Errorf("no url printed: err = %v, want the may-exist warning", err)
	}
}

// gh checks its labels before it writes, so a missing label comes back in
// gh's own words. No may-exist warning sends the user to look for an issue
// that was never made.
func TestHostCreateMissingLabelWroteNothing(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Fail("gh issue create --title A --body  --label refactor",
		shell.Result{Code: 1, Stderr: "could not add label: 'refactor' not found"})

	_, _, err := tasksource.TasksFor(tg).Create(t.Context(), &bytes.Buffer{},
		tasksource.NewTask{Doc: "# A\n", Props: hostops.Props{Labels: []string{"refactor"}}})
	if !errors.Is(err, forge.ErrMissingLabel) || strings.Contains(err.Error(), tasksource.MayExist) {
		t.Errorf("err = %v, want the missing label alone", err)
	}
}

// A status the repository names is set after the create, as a second write.
// A host without statuses, and a failed status write, leave the issue
// created with a warning. A name the repository does not list is refused
// before anything is created.
func TestHostCreateWithAStatus(t *testing.T) {
	create := func(t *testing.T, f *testkit.Fakes, cli, status string) (ref.Ref, string, error) {
		t.Helper()

		f.Script(cli+" issue create --title A --body ", "https://github.com/o/r/issues/12\n")

		var warn bytes.Buffer

		r, _, err := tasksource.TasksFor(testkit.ChildTarget(t, cli)).Create(t.Context(), &warn,
			tasksource.NewTask{Doc: "# A\n", Props: hostops.Props{Status: status}})

		return r, warn.String(), err
	}

	const unset = "FT-12 was created, but its status was not set to Todo"

	t.Run("named", func(t *testing.T) {
		f := testkit.NewFakes(t)
		f.Script(testkit.GhStatuses, testkit.IssueStatuses)
		f.ScriptIssueStatus("12", "IS_todo", "OPEN")

		r, warn, err := create(t, f, "gh", "Todo")
		if err != nil || r.ID != "FT-12" || warn != "" || !f.Called(testkit.SetIssueStatusCall("12")) {
			t.Errorf("create = %+v, %v, %q; want FT-12 moved to Todo", r, err, warn)
		}
	})

	t.Run("no statuses on the host", func(t *testing.T) {
		f := testkit.NewFakes(t)

		r, warn, err := create(t, f, "gh", "Todo")
		if err != nil || r.ID != "FT-12" || !strings.Contains(warn, unset) {
			t.Errorf("create = %+v, %v, %q; want FT-12 and a warning", r, err, warn)
		}
	})

	t.Run("the status write fails", func(t *testing.T) {
		f := testkit.NewFakes(t)
		f.Script(testkit.GhStatuses, testkit.IssueStatuses)
		f.Fail("gh api graphql -f query="+forge.IssueNodeQuery+" -F owner={owner} -F name={repo} -F number=12",
			shell.Result{Code: 1, Stderr: "HTTP 502"})

		r, warn, err := create(t, f, "gh", "Todo")
		if err != nil || r.ID != "FT-12" || !strings.Contains(warn, unset) {
			t.Errorf("create = %+v, %v, %q; want FT-12 and a warning", r, err, warn)
		}
	})

	t.Run("a name the repository does not list", func(t *testing.T) {
		f := testkit.NewFakes(t)
		f.Script(testkit.GhStatuses, testkit.IssueStatuses)

		_, _, err := create(t, f, "gh", "Shipping")
		if err == nil || !strings.Contains(err.Error(), "Todo") || f.Called("gh issue create") {
			t.Errorf("unknown name: err = %v, want the names listed and nothing created", err)
		}
	})

	t.Run("a closing status", func(t *testing.T) {
		f := testkit.NewFakes(t)
		f.Script(testkit.GhStatuses, testkit.IssueStatuses)

		if _, _, err := create(t, f, "gh", "Done"); err == nil || f.Called("gh issue create") {
			t.Errorf("Done: err = %v, want a refusal and nothing created", err)
		}
	})
}

// On GitHub a --set key that names an issue field is written once the
// issue exists. A key that names none and a create's empty value are each
// dropped with a warning, and the issue is still created.
func TestHostCreateWritesFields(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Script(testkit.GhFields, testkit.IssueFields)
	f.Script("gh issue create --title A --body ", "https://github.com/o/r/issues/12\n")

	due := "2026-11-02"
	f.ScriptIssueFields("12",
		forge.IssueFieldWrite{FieldID: "F_area", Option: "O_docks"},
		forge.IssueFieldWrite{FieldID: "F_due", Date: &due})

	var warn bytes.Buffer

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn, tasksource.NewTask{
		Doc:   "# A\n",
		Props: hostops.Props{Set: []string{"Area=docks", "Due=2026-11-02", "Sprint=7", "Notes="}},
	})
	if err != nil || r.ID != "FT-12" || !f.Called(testkit.SetIssueFieldsCall("12")[:len("gh api graphql --input -")]) {
		t.Fatalf("hostCreate = %+v, %v, calls %q", r, err, f.Calls)
	}

	for _, want := range []string{
		"a GitHub issue has no field for --set Sprint=7, so it was dropped; FT-12 was still created",
		"a new task has no value to clear, so --set Notes= was dropped; FT-12 was still created",
	} {
		if !strings.Contains(warn.String(), want) {
			t.Errorf("warn = %q, want %q", warn.String(), want)
		}
	}

	if strings.Count(warn.String(), "\n") != 2 {
		t.Errorf("warn = %q, want two warnings", warn.String())
	}
}

// A value the field cannot take creates nothing and says so.
func TestHostCreateRefusedFieldCreatesNothing(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Script(testkit.GhFields, testkit.IssueFields)

	_, _, err := tasksource.TasksFor(tg).Create(t.Context(), &bytes.Buffer{}, tasksource.NewTask{
		Doc: "# A\n", Props: hostops.Props{Set: []string{"Area=Pier"}},
	})
	if err == nil || f.Called("gh issue create") ||
		!strings.Contains(err.Error(), `--set "Area=Pier" is not an option of "Area": its options are Docks, Yard`) ||
		!strings.Contains(err.Error(), "nothing was created") {
		t.Errorf("hostCreate = %v, calls %q; want the refusal and no create", err, f.Calls)
	}
}

// The issue exists once created, so a failed field write, or a field list
// that could not be read, is a warning naming what to set by hand.
func TestHostCreateFieldFailuresWarn(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Script(testkit.GhFields, testkit.IssueFields)
	f.Script("gh issue create --title A --body ", "https://github.com/o/r/issues/12\n")
	f.ScriptIssueFields("12", forge.IssueFieldWrite{FieldID: "F_area", Option: "O_yard"})
	f.Fail(testkit.SetIssueFieldsCall("12", forge.IssueFieldWrite{FieldID: "F_area", Option: "O_yard"}),
		shell.Result{Code: 1, Stderr: "HTTP 502"})

	var warn bytes.Buffer

	nt := tasksource.NewTask{Doc: "# A\n", Props: hostops.Props{Set: []string{"Area=Yard"}}}

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn, nt)
	if err != nil || r.ID != "FT-12" ||
		!strings.Contains(
			warn.String(),
			"FT-12 was created, but its fields Area were not set: gh: HTTP 502; set them by hand",
		) {
		t.Errorf("failed write: %+v, %v, %q", r, err, warn.String())
	}

	warn.Reset()
	f.Fail(testkit.GhFields, shell.Result{Code: 1, Stderr: "HTTP 502"})

	r, _, err = tasksource.TasksFor(tg).Create(t.Context(), &warn, nt)
	if err != nil || r.ID != "FT-12" || !strings.Contains(warn.String(),
		"FT-12 was created, but --set Area=Yard was not set: reading the issue fields: gh: HTTP 502; set it by hand") {
		t.Errorf("unread fields: %+v, %v, %q", r, err, warn.String())
	}
}

// GitLab has no issue fields: every pair is dropped and the issue created.
func TestHostCreateDropsSetOnGitLab(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "glab")

	f.Script(
		"glab issue create --title A --description  --no-editor --yes",
		"https://gitlab.example.com/g/r/-/issues/12\n",
	)

	var warn bytes.Buffer

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn, tasksource.NewTask{
		Doc: "# A\n", Props: hostops.Props{Set: []string{"Area=Yard"}},
	})
	if err != nil || r.ID != "FT-12" ||
		!strings.Contains(warn.String(), "a GitLab issue has no field for --set Area=Yard, so it was dropped") {
		t.Errorf("hostCreate = %+v, %v, %q", r, err, warn.String())
	}
}

// On GitHub the kind is filed as the issue type in place of its label, and
// the assignee and the milestone go in the create. The After: line's base
// is linked as blocked-by once the issue exists. A link the host refuses is
// a warning, and the issue stays created.
func TestHostCreateFilesTypeAssigneeMilestoneAndBlockedBy(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Script(testkit.GhVersion, testkit.TypedGh)
	f.Script(testkit.GhTypes, testkit.IssueTypes)
	f.Script(
		"gh issue create --title Fix it --body the body\n\nAfter: FT-4 --label ui --type Bug --assignee ann --milestone v2",
		"https://github.com/o/r/issues/12\n",
	)
	f.Script("gh issue view 12 --json blockedBy", `{"blockedBy":{"nodes":[]}}`)
	f.Script("gh issue edit 12 --add-blocked-by 4", "")

	nt := tasksource.NewTask{
		Doc: "# Fix it\n\nthe body\n\nAfter: FT-4\n",
		Props: hostops.Props{
			Labels: []string{"ui", "bug"}, Kind: "bug", KindLabels: []string{"bug"}, Assignee: "ann", Milestone: "v2",
		},
		After: ref.Ref{ID: "FT-4", Number: "4"},
	}

	var warn bytes.Buffer

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn, nt)
	if err != nil || r.ID != "FT-12" || warn.Len() > 0 || !f.Called("gh issue edit 12 --add-blocked-by 4") {
		t.Errorf("create = %+v, %v, warn %q, calls %q", r, err, warn.String(), f.Calls)
	}

	f.Fail("gh issue edit 12 --add-blocked-by 4", shell.Result{Code: 1, Stderr: "#4 is a pull request"})

	r, _, err = tasksource.TasksFor(tg).Create(t.Context(), &warn, nt)
	if err != nil || r.ID != "FT-12" || !strings.Contains(warn.String(), "After: line of FT-12 was written") {
		t.Errorf("a refused link: %+v, %v, warn %q; want the issue and a warning", r, err, warn.String())
	}
}

// A GitLab issue is created with the assignee, the milestone and its own
// --set keys as glab's flags. A key it does not know is dropped with the
// warning. A weight the tier did not store is found by reading the issue
// back. The After: base becomes a linked issue.
func TestHostCreateOnGitLab(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "glab")

	f.Script("glab issue create --title Add it --description the body --no-editor --yes --assignee ann "+
		"--milestone v2 --weight 3 --due-date 2027-01-15 --time-estimate 3h30m --epic 42 --confidential",
		"- Creating issue in g/p\nhttps://gitlab.com/g/p/-/work_items/12\n")
	f.Script("glab issue view 12 -F json", `{"iid":12,"weight":0,"epic":{"id":42}}`)
	f.Script("glab repo view -F json", `{"path_with_namespace":"g/p"}`)

	link := "glab api -X POST projects/:fullpath/issues/12/links -f target_project_id=g/p " +
		"-f target_issue_iid=4 -f link_type=relates_to"
	f.Script(link, `{}`)

	var warn bytes.Buffer

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn, tasksource.NewTask{
		Doc: "# Add it\n\nthe body\n",
		Props: hostops.Props{
			Assignee: "ann", Milestone: "v2",
			Set: []string{
				"weight=3", "due_date=2027-01-15", "estimate=3h30m", "epic=42", "confidential=true", "Sprint=7",
			},
		},
		After: ref.Ref{ID: "FT-4", Number: "4"},
	})
	if err != nil || r.ID != "FT-12" || !f.Called(link) {
		t.Fatalf("create = %+v, %v, calls %q", r, err, f.Calls)
	}

	for _, want := range []string{
		"a GitLab issue has no field for --set Sprint=7, so it was dropped; FT-12 was still created",
		"this GitLab project's tier has no field for --set weight=3, so it was dropped; FT-12 was still created",
	} {
		if !strings.Contains(warn.String(), want) {
			t.Errorf("warn = %q, want %q", warn.String(), want)
		}
	}

	if strings.Count(warn.String(), "\n") != 2 {
		t.Errorf("warn = %q, want two drops: the assignee, the milestone and the epic were written", warn.String())
	}
}

// A base that is a task on this machine only is no issue to link, and a
// link that fails leaves the issue created with a warning.
func TestHostCreateOnGitLabLinksOnlyAnIssue(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "glab")

	f.Script("glab issue create --title A --description  --no-editor --yes", "https://gitlab.com/g/p/-/issues/12\n")

	var warn bytes.Buffer

	_, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn,
		tasksource.NewTask{Doc: "# A\n", After: ref.Ref{ID: "FT-T3", Number: "T3"}})
	if err != nil || warn.Len() > 0 || f.Called("glab api") || f.Called("glab repo view") {
		t.Errorf("transient base: %v, warn %q, calls %q; want no link call", err, warn.String(), f.Calls)
	}

	f.Fail("glab repo view -F json", shell.Result{Code: 1, Stderr: "502 Bad Gateway"})

	r, _, err := tasksource.TasksFor(tg).Create(t.Context(), &warn,
		tasksource.NewTask{Doc: "# A\n", After: ref.Ref{ID: "FT-4", Number: "4"}})
	if err != nil || r.ID != "FT-12" || !strings.Contains(warn.String(), "FT-12 was created, but not linked to FT-4") {
		t.Errorf("failed link: %+v, %v, warn %q; want the id and a warning", r, err, warn.String())
	}
}

// glab looks the milestone up before it writes, so its refusal carries no
// may-exist warning. A value Fields refuses never reaches glab.
func TestHostCreateOnGitLabRefusals(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "glab")

	f.Fail("glab issue create --title A --description  --no-editor --yes --milestone v9",
		shell.Result{Code: 1, Stderr: "failed to find milestone by title: v9."})

	_, _, err := tasksource.TasksFor(tg).Create(t.Context(), &bytes.Buffer{},
		tasksource.NewTask{Doc: "# A\n", Props: hostops.Props{Milestone: "v9"}})
	if !errors.Is(err, forge.ErrMissingValue) || strings.Contains(err.Error(), tasksource.MayExist) {
		t.Errorf("err = %v, want the missing milestone alone", err)
	}

	_, _, err = tasksource.TasksFor(tg).Create(t.Context(), &bytes.Buffer{},
		tasksource.NewTask{Doc: "# A\n", Props: hostops.Props{Set: []string{"estimate=banana"}}})
	if err == nil || len(f.Calls) != 1 {
		t.Errorf("bad estimate: err = %v, calls %q; want a refusal and no second call", err, f.Calls)
	}
}

// On GitLab a moved After: line moves the link with it: the former base's
// link comes off and the new base is linked. A dropped line only unlinks,
// and a base that is no issue here is neither linked nor unlinked.
func TestHostSetAfterMovesTheGitLabLink(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "glab")

	const (
		links = "glab api projects/:fullpath/issues/12/links"
		drop  = "glab api -X DELETE projects/:fullpath/issues/12/links/77"
		post  = "glab api -X POST projects/:fullpath/issues/12/links -f target_project_id=g/p " +
			"-f target_issue_iid=5 -f link_type=relates_to"
	)

	f.Script("glab issue view 12 -F json", `{"iid":12,"description":"do it\n\nAfter: FT-4\n"}`)
	f.Script("glab issue update 12 --description do it\n\nAfter: FT-5\n", "")
	f.Script("glab issue update 12 --description do it\n\n", "")
	f.Script("glab issue update 12 --description do it\n\nAfter: FT-T3\n", "")
	f.Script(links, `[{"iid":4,"issue_link_id":77,"link_type":"relates_to"}]`)
	f.Script(drop, `{}`)
	f.Script("glab repo view -F json", `{"path_with_namespace":"g/p"}`)
	f.Script(post, `{}`)

	src := tasksource.TasksFor(tg)
	r := ref.Ref{ID: "FT-12", Number: "12"}

	var warn bytes.Buffer

	if err := src.SetAfter(t.Context(), &warn, r, ref.Ref{ID: "FT-5", Number: "5"}); err != nil ||
		!f.Called(drop) || !f.Called(post) || warn.Len() > 0 {
		t.Fatalf("move: %v, warn %q, calls %q", err, warn.String(), f.Calls)
	}

	f.Calls = nil

	if err := src.SetAfter(t.Context(), &warn, r, ref.Ref{}); err != nil || !f.Called(drop) || f.Called(post) {
		t.Errorf("drop: %v, calls %q; want the unlink alone", err, f.Calls)
	}

	f.Calls = nil

	if err := src.SetAfter(t.Context(), &warn, r, ref.Ref{ID: "FT-T3", Number: "T3"}); err != nil ||
		!f.Called(drop) || f.Called("glab api -X POST") || warn.Len() > 0 {
		t.Errorf("transient base: %v, warn %q, calls %q; want no link", err, warn.String(), f.Calls)
	}
}
