package forge

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

const (
	ghFields      = "gh api graphql -f query=" + IssueFieldsQuery + " -F owner={owner} -F name={repo}"
	ghFieldValues = "gh api graphql -f query=" + IssueFieldValuesQuery + " -F owner={owner} -F name={repo} -F number=7"
)

func TestIssueFields(t *testing.T) {
	script(t, map[string]string{ghFields: `{"data":{"repository":{"issueFields":{"nodes":[
		{"id":"F_notes","name":"Notes","dataType":"TEXT"},
		{"id":"F_estimate","name":"Estimate","dataType":"NUMBER"},
		{"id":"F_due","name":"Due","dataType":"DATE"},
		{"id":"F_area","name":"Area","dataType":"SINGLE_SELECT","options":[{"id":"O_docks","name":"Docks"}]},
		{"id":"F_crew","name":"Crew","dataType":"MULTI_SELECT","options":[{"id":"O_day","name":"Day"},{"id":"O_night","name":"Night"}]}
	]}}}}`})

	got, err := Host{Name: "gh"}.IssueFields(t.Context())
	if err != nil || len(got) != 5 {
		t.Fatalf("fields %+v, %v", got, err)
	}

	types := []string{FieldText, FieldNumber, FieldDate, FieldSingleSelect, FieldMultiSelect}
	for i, want := range types {
		if got[i].Type != want {
			t.Errorf("field %s is %s, want %s", got[i].Name, got[i].Type, want)
		}
	}

	if got[3].ID != "F_area" || len(got[3].Options) != 1 ||
		got[3].Options[0] != (IssueFieldOption{"O_docks", "Docks"}) ||
		len(got[4].Options) != 2 {
		t.Errorf("selects %+v, %+v", got[3], got[4])
	}
}

// A repository with no fields is an empty list, not a missing feature.
func TestIssueFieldsNoneAndUnsupported(t *testing.T) {
	script(t, map[string]string{ghFields: `{"data":{"repository":{"issueFields":{"nodes":[]}}}}`})

	if got, err := (Host{Name: "gh"}).IssueFields(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("none listed: %+v, %v", got, err)
	}

	unknown := "FAIL Field 'issueFields' doesn't exist on type 'Repository'"
	script(t, map[string]string{ghFields: unknown, ghFieldValues: unknown})

	if _, err := (Host{Name: "gh"}).IssueFields(t.Context()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unknown field: err %v, want ErrUnsupported", err)
	}

	if _, err := (Host{Name: "gh"}).IssueFieldValues(t.Context(), "7"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unknown values field: err %v, want ErrUnsupported", err)
	}

	glab := Host{Name: "glab"}
	if _, err := glab.IssueFields(t.Context()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("glab: err %v, want ErrUnsupported", err)
	}

	if _, err := glab.IssueFieldValues(t.Context(), "7"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("glab values: err %v, want ErrUnsupported", err)
	}

	if err := glab.SetIssueFields(
		t.Context(),
		"7",
		[]IssueFieldWrite{{FieldID: "F"}},
	); !errors.Is(
		err,
		ErrUnsupported,
	) {
		t.Errorf("glab write: err %v, want ErrUnsupported", err)
	}

	if err := glab.SetIssueFields(t.Context(), "7", nil); err != nil {
		t.Errorf("glab write of nothing: %v", err)
	}
}

func TestIssueFieldValues(t *testing.T) {
	script(t, map[string]string{ghFieldValues: `{"data":{"repository":{"issue":{"issueFieldValues":{"nodes":[
		{"value":"by the gate","field":{"name":"Notes"}},
		{"number":3.5,"field":{"name":"Estimate"}},
		{"value":"2026-11-02","field":{"name":"Due"}},
		{"name":"Docks","field":{"name":"Area"}},
		{"options":[{"name":"Day"},{"name":"Night"}],"field":{"name":"Crew"}}
	]}}}}}`})

	got, err := Host{Name: "gh"}.IssueFieldValues(t.Context(), "7")
	if err != nil {
		t.Fatal(err)
	}

	want := []IssueFieldValue{
		{"Notes", "by the gate"}, {"Estimate", "3.5"}, {"Due", "2026-11-02"}, {"Area", "Docks"}, {"Crew", "Day, Night"},
	}
	if len(got) != len(want) {
		t.Fatalf("values %+v", got)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("value %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// The write is one request whose body carries a decimal as a number and
// the fields as one list.
func TestSetIssueFields(t *testing.T) {
	script(t, map[string]string{ghIssueID: `{"data":{"repository":{"issue":{"id":"I_7"}}}}`})

	var argv, input string

	seam.Swap(
		t,
		&shell.CaptureInput,
		func(_ context.Context, _, in, name string, args ...string) (shell.Result, error) {
			argv, input = name+" "+strings.Join(args, " "), in

			return shell.Result{Stdout: `{"data":{"setIssueFieldValue":{"issue":{"id":"I_7"}}}}`}, nil
		},
	)

	text, estimate := "by the gate", 3.5
	writes := []IssueFieldWrite{
		{FieldID: "F_notes", Text: &text},
		{FieldID: "F_estimate", Number: &estimate},
		{FieldID: "F_crew", Options: []string{"O_day", "O_night"}},
		{FieldID: "F_area", Delete: true},
	}

	if err := (Host{Name: "gh"}).SetIssueFields(t.Context(), "7", writes); err != nil {
		t.Fatal(err)
	}

	if argv != "gh api graphql --input -" {
		t.Errorf("argv = %q", argv)
	}

	for _, want := range []string{
		`"issue":"I_7"`,
		`{"fieldId":"F_notes","textValue":"by the gate"}`,
		`{"fieldId":"F_estimate","numberValue":3.5}`,
		`{"fieldId":"F_crew","multiSelectOptionIds":["O_day","O_night"]}`,
		`{"fieldId":"F_area","delete":true}`,
		`"query":"mutation($issue: ID!, $fields: [IssueFieldCreateOrUpdateInput!]!)`,
	} {
		if !strings.Contains(input, want) {
			t.Errorf("body %s\nlacks %s", input, want)
		}
	}
}

// A refused write is the host's error, and an empty one calls nothing.
func TestSetIssueFieldsRefused(t *testing.T) {
	script(t, map[string]string{ghIssueID: `{"data":{"repository":{"issue":{"id":"I_7"}}}}`})
	seam.Swap(t, &shell.CaptureInput, func(context.Context, string, string, string, ...string) (shell.Result, error) {
		return shell.Result{Code: 1, Stderr: "gh: Could not resolve to a node"}, nil
	})

	err := (Host{Name: "gh"}).SetIssueFields(t.Context(), "7", []IssueFieldWrite{{FieldID: "F_gone", Delete: true}})
	if err == nil || !strings.Contains(err.Error(), "Could not resolve") {
		t.Errorf("err = %v", err)
	}

	script(t, map[string]string{})

	if err := (Host{Name: "gh"}).SetIssueFields(t.Context(), "7", nil); err != nil {
		t.Errorf("empty write: %v", err)
	}
}
