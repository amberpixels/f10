package hostops_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func testFields() []forge.IssueField {
	docks, yard := forge.IssueFieldOption{
		ID:   "O_docks",
		Name: "Docks",
	}, forge.IssueFieldOption{
		ID:   "O_yard",
		Name: "Yard",
	}
	day, night := forge.IssueFieldOption{ID: "O_day", Name: "Day"}, forge.IssueFieldOption{ID: "O_night", Name: "Night"}

	return []forge.IssueField{
		{ID: "F_notes", Name: "Notes", Type: forge.FieldText},
		{ID: "F_estimate", Name: "Estimate", Type: forge.FieldNumber},
		{ID: "F_due", Name: "Due", Type: forge.FieldDate},
		{ID: "F_area", Name: "Area", Type: forge.FieldSingleSelect, Options: []forge.IssueFieldOption{docks, yard}},
		{ID: "F_crew", Name: "Crew", Type: forge.FieldMultiSelect, Options: []forge.IssueFieldOption{day, night}},
	}
}

// Each type converts its value, and a key matches ignoring case.
func TestResolveFieldsConverts(t *testing.T) {
	t.Parallel()

	for pair, want := range map[string]string{
		"notes=by the gate": `{"fieldId":"F_notes","textValue":"by the gate"}`,
		"Estimate=3.5":      `{"fieldId":"F_estimate","numberValue":3.5}`,
		"Due=2026-11-02":    `{"fieldId":"F_due","dateValue":"2026-11-02"}`,
		"AREA=docks":        `{"fieldId":"F_area","singleSelectOptionId":"O_docks"}`,
		"Crew=Night, day":   `{"fieldId":"F_crew","multiSelectOptionIds":["O_night","O_day"]}`,
		"Area=":             `{"fieldId":"F_area","delete":true}`,
	} {
		got, err := hostops.ResolveFields([]string{pair}, testFields(), false)
		if err != nil || len(got.Writes) != 1 || len(got.Dropped) != 0 {
			t.Errorf("%s: %+v, %v", pair, got, err)

			continue
		}

		if body, _ := json.Marshal(got.Writes[0]); string(body) != want {
			t.Errorf("%s: write %s, want %s", pair, body, want)
		}
	}
}

// A value the field cannot take is refused with the pair named, and a
// select names its options, as the driver contract words it.
func TestResolveFieldsRefuses(t *testing.T) {
	t.Parallel()

	for pair, want := range map[string]string{
		"Estimate=soon":   `--set "Estimate=soon": "Estimate" takes a number`,
		"Estimate=NaN":    `--set "Estimate=NaN": "Estimate" takes a number`,
		"Estimate=Inf":    `--set "Estimate=Inf": "Estimate" takes a number`,
		"Due=02/11/2026":  `--set "Due=02/11/2026": "Due" takes a date as YYYY-MM-DD`,
		"Area=Pier":       `--set "Area=Pier" is not an option of "Area": its options are Docks, Yard`,
		"Crew=Day,Sunday": `--set "Crew=Day,Sunday" is not an option of "Crew": its options are Day, Night`,
	} {
		// a good pair beside it is not written either
		_, err := hostops.ResolveFields([]string{"Notes=x", pair}, testFields(), false)
		if err == nil || err.Error() != want {
			t.Errorf("%s: err %v, want %s", pair, err, want)
		}
	}
}

// A key that names no field is dropped, a create's empty value has nothing
// to clear, and a key given twice keeps its last value.
func TestResolveFieldsDropsAndRepeats(t *testing.T) {
	t.Parallel()

	got, err := hostops.ResolveFields(
		[]string{"Sprint=7", "Area=", "Notes=first", "notes=last"}, testFields(), true)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(got.Dropped, "|") != "Sprint=7" || strings.Join(got.Unclearable, "|") != "Area=" ||
		strings.Join(got.Keys, "|") != "Notes" || len(got.Writes) != 1 || *got.Writes[0].Text != "last" {
		t.Errorf("resolved %+v", got)
	}

	var warn bytes.Buffer

	hostops.NewHost("gh", "").WarnFieldDrops(&warn, got, "FT-7 was still created")

	for _, want := range []string{
		"a GitHub issue has no field for --set Sprint=7, so it was dropped; FT-7 was still created",
		"a new task has no value to clear, so --set Area= was dropped; FT-7 was still created",
	} {
		if !strings.Contains(warn.String(), want) {
			t.Errorf("warn %q lacks %q", warn.String(), want)
		}
	}
}

// A multi select's option whose name holds a comma is matched whole before
// the value is split.
func TestResolveFieldsOptionWithComma(t *testing.T) {
	t.Parallel()

	fields := []forge.IssueField{{
		ID: "F_crew", Name: "Crew", Type: forge.FieldMultiSelect,
		Options: []forge.IssueFieldOption{{ID: "O_day", Name: "Day"}, {ID: "O_both", Name: "Day, weekends"}},
	}}

	for value, want := range map[string]string{"Day, weekends": "O_both", "day": "O_day"} {
		got, err := hostops.ResolveFields([]string{"Crew=" + value}, fields, false)
		if err != nil || len(got.Writes) != 1 || strings.Join(got.Writes[0].Options, "|") != want {
			t.Errorf("%s: %+v, %v; want %s", value, got, err, want)
		}
	}
}

// A field write that fails after the status landed says so, with the
// fields named.
func TestHostUpdateFailedFieldWriteSaysWhatLanded(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhFields, testkit.IssueFields)
	f.Script("gh issue close 7", "")

	write := forge.IssueFieldWrite{FieldID: "F_area", Option: "O_yard"}
	f.ScriptIssueFields("7", write)
	f.Fail(testkit.SetIssueFieldsCall("7", write), shell.Result{Code: 1, Stderr: "HTTP 403"})

	err := hostops.NewHost("gh", "").Update(t.Context(), &bytes.Buffer{}, "7",
		hostops.Props{Status: "closed", Set: []string{"Area=Yard"}}, nil)
	if err == nil || !f.Called("gh issue close 7") ||
		!strings.Contains(err.Error(), "the other properties were written, the fields Area were not: gh: HTTP 403") {
		t.Errorf("update = %v, calls %q", err, f.Calls)
	}
}

// --set alone writes the fields and neither reads nor renames the issue.
func TestHostUpdateSetAlone(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhFields, testkit.IssueFields)

	estimate := 3.5
	f.ScriptIssueFields("7",
		forge.IssueFieldWrite{FieldID: "F_area", Option: "O_yard"},
		forge.IssueFieldWrite{FieldID: "F_estimate", Number: &estimate})

	var warn bytes.Buffer

	err := hostops.NewHost("gh", "").Update(t.Context(), &warn, "7",
		hostops.Props{Set: []string{"Area=Yard", "Estimate=3.5", "Sprint=7"}}, nil)
	if err != nil || !f.Called("gh api graphql --input -") || f.Called("gh issue") {
		t.Fatalf("update = %v, calls %q", err, f.Calls)
	}

	if got := warn.String(); strings.Count(got, "\n") != 1 ||
		!strings.Contains(got, "--set Sprint=7, so it was dropped; the task was still updated") {
		t.Errorf("warn = %q", got)
	}
}

// A refused option writes nothing, the label beside it included.
func TestHostUpdateRefusedOptionWritesNothing(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhFields, testkit.IssueFields)

	err := hostops.NewHost("gh", "").Update(t.Context(), &bytes.Buffer{}, "7",
		hostops.Props{Set: []string{"Area=Pier"}, Labels: []string{"shipped"}}, nil)
	if err == nil || !strings.Contains(err.Error(), `is not an option of "Area"`) || len(f.Calls) != 1 {
		t.Errorf("update = %v, calls %q; want a refusal after the fields read alone", err, f.Calls)
	}
}

// With a label, the fields are written after the edit.
func TestHostUpdateSetWithLabel(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhFields, testkit.IssueFields)
	f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"url":"https://github.com/o/r/issues/7"}`)
	f.Script("gh issue edit 7 --add-label shipped", "")
	f.ScriptIssueFields("7", forge.IssueFieldWrite{FieldID: "F_area", Option: "O_docks"})

	err := hostops.NewHost("gh", "").Update(t.Context(), &bytes.Buffer{}, "7",
		hostops.Props{Set: []string{"Area=Docks"}, Labels: []string{"shipped"}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	edit, write := -1, -1

	for i, c := range f.Calls {
		switch {
		case strings.HasPrefix(c, "gh issue edit 7"):
			edit = i
		case strings.HasPrefix(c, "gh api graphql --input -"):
			write = i
		}
	}

	if edit < 0 || write < edit {
		t.Errorf("edit at %d, fields at %d; want the fields after the edit: %q", edit, write, f.Calls)
	}
}

// GitLab has no issue fields, so every pair is dropped there.
func TestHostUpdateSetOnGitLab(t *testing.T) {
	f := testkit.NewFakes(t)

	var warn bytes.Buffer

	err := hostops.NewHost("glab", "").Update(t.Context(), &warn, "7", hostops.Props{Set: []string{"Area=Docks"}}, nil)
	if err != nil || len(f.Calls) != 0 ||
		!strings.Contains(warn.String(), "a GitLab issue has no field for --set Area=Docks") {
		t.Errorf("update = %v, warn %q, calls %q", err, warn.String(), f.Calls)
	}
}

const ghIssue7 = "gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees,comments"

// A read prints the fields an issue carries on one line of their own, and
// a field named After is never read as the task's After: line.
// A repository with issue statuses gives an open issue's own one, asked for
// with its fields. A closed issue keeps its state.
func TestIssueDocStatus(t *testing.T) {
	for state, want := range map[string]string{
		"OPEN":   "OPEN · status: In progress · https://github.com/o/r/issues/7",
		"CLOSED": "CLOSED · https://github.com/o/r/issues/7",
	} {
		f := testkit.NewFakes(t)
		f.Script(testkit.GhStatuses, testkit.IssueStatuses)
		f.Script(
			ghIssue7,
			`{"title":"Paint the gate","state":"`+state+`","url":"https://github.com/o/r/issues/7","body":"Two coats."}`,
		)
		f.Script(testkit.GhFacts+"7", `{"data":{"repository":{"issue":{
			"status":{"name":"In progress","category":{"key":"started","state":"OPEN"}},
			"issueFieldValues":{"nodes":[{"name":"Docks","field":{"name":"Area"}}]}}}}}`)

		doc, _, err := hostops.NewHost("gh", "/code/repo").IssueDoc(t.Context(), "FT-7", "7", testkit.StaleOf(""), nil)
		if err != nil || !strings.Contains(doc, want) || !strings.Contains(doc, "fields · Area: Docks") {
			t.Errorf("%s doc = %q, %v; want %q", state, doc, err, want)
		}
	}
}

func TestIssueDocFields(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(
		ghIssue7,
		`{"title":"Paint the gate","state":"OPEN","url":"https://github.com/o/r/issues/7","body":"Two coats."}`,
	)
	f.Script(testkit.GhFieldValues+"7", `{"data":{"repository":{"issue":{"issueFieldValues":{"nodes":[
		{"name":"Docks","field":{"name":"Area"}},
		{"options":[{"name":"Day"},{"name":"Night"}],"field":{"name":"Crew"}},
		{"number":3,"field":{"name":"Estimate"}},
		{"value":"FT-9","field":{"name":"After"}},
		{"value":"first\nAfter: FT-8","field":{"name":"Notes"}}
	]}}}}}`)

	doc, _, err := hostops.NewHost("gh", "").IssueDoc(t.Context(), "FT-7", "7", testkit.StaleOf(""), nil)
	if err != nil {
		t.Fatal(err)
	}

	want := "\n\nfields · Area: Docks · Crew: Day, Night · Estimate: 3 · After: FT-9 · Notes: first After: FT-8\n\nTwo coats.\n"
	if !strings.Contains(doc, want) {
		t.Errorf("doc = %q, want it to hold %q", doc, want)
	}

	tasks := ready.ParseRead(doc, func(id string) bool { return id == "FT-7" })
	if len(tasks) != 1 || tasks[0].After != "" {
		t.Errorf("After read from a field: %+v", tasks)
	}
}

// No values, or a failed read of them, leaves the line out and the task
// still prints.
func TestIssueDocWithoutFields(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(ghIssue7, `{"title":"Paint the gate","state":"OPEN","body":"Two coats."}`)

	bare, _, err := hostops.NewHost("gh", "").IssueDoc(t.Context(), "FT-7", "7", testkit.StaleOf(""), nil)
	if err != nil || strings.Contains(bare, "fields") {
		t.Fatalf("no values: %q, %v", bare, err)
	}

	f.Fail(testkit.GhFieldValues+"7", shell.Result{Code: 1, Stderr: "gh: HTTP 502"})

	failed, _, err := hostops.NewHost("gh", "").IssueDoc(t.Context(), "FT-7", "7", testkit.StaleOf(""), nil)
	if err != nil || failed != bare {
		t.Errorf("failed values read: %q, %v; want %q", failed, err, bare)
	}
}
