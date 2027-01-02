package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The data types of a GitHub issue field.
const (
	FieldText         = "TEXT"
	FieldNumber       = "NUMBER"
	FieldDate         = "DATE"
	FieldSingleSelect = "SINGLE_SELECT"
	FieldMultiSelect  = "MULTI_SELECT"
)

// An IssueField is one of a GitHub repository's issue fields. Options is
// set for the two selects.
type IssueField struct {
	ID      string
	Name    string
	Type    string
	Options []IssueFieldOption
}

type IssueFieldOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IssueFieldsQuery reads a repository's issue fields.
const IssueFieldsQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    issueFields(first: 100) { nodes {
      ... on IssueFieldText { id name dataType }
      ... on IssueFieldNumber { id name dataType }
      ... on IssueFieldDate { id name dataType }
      ... on IssueFieldSingleSelect { id name dataType options { id name } }
      ... on IssueFieldMultiSelect { id name dataType options { id name } }
    } }
  }
}`

// IssueFields reads the repository's issue fields. GitLab answers
// ErrUnsupported, and so does a GitHub whose schema lacks them. A repository
// with none answers an empty list: that is a fact, not a missing feature.
func (h Host) IssueFields(ctx context.Context) ([]IssueField, error) {
	if h.glab() {
		return nil, ErrUnsupported
	}

	var payload struct {
		Data struct {
			Repository struct {
				IssueFields struct {
					Nodes []struct {
						ID       string             `json:"id"`
						Name     string             `json:"name"`
						DataType string             `json:"dataType"`
						Options  []IssueFieldOption `json:"options"`
					} `json:"nodes"`
				} `json:"issueFields"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &payload, "api", "graphql", "-f", "query="+IssueFieldsQuery,
		"-F", "owner={owner}", "-F", "name={repo}")
	if err != nil {
		if strings.Contains(err.Error(), "doesn't exist on type") {
			return nil, ErrUnsupported
		}

		return nil, err
	}

	nodes := payload.Data.Repository.IssueFields.Nodes
	out := make([]IssueField, 0, len(nodes))

	for _, n := range nodes {
		out = append(out, IssueField{ID: n.ID, Name: n.Name, Type: n.DataType, Options: n.Options})
	}

	return out, nil
}

// An IssueFieldValue is one field an issue carries, with its value as text.
// A select's value is its option's name, and a multi select's is its
// options' names joined by ", ".
type IssueFieldValue struct {
	Name  string
	Value string
}

// IssueFieldValuesQuery reads the fields an issue carries. The number's
// value is aliased, since one response name cannot hold a string and a float.
const IssueFieldValuesQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    issue(number: $number) { issueFieldValues(first: 100) { nodes {
      ... on IssueFieldTextValue { value field { ... on IssueFieldText { name } } }
      ... on IssueFieldNumberValue { number: value field { ... on IssueFieldNumber { name } } }
      ... on IssueFieldDateValue { value field { ... on IssueFieldDate { name } } }
      ... on IssueFieldSingleSelectValue { name field { ... on IssueFieldSingleSelect { name } } }
      ... on IssueFieldMultiSelectValue { options { name } field { ... on IssueFieldMultiSelect { name } } }
    } } }
  }
}`

// IssueFactsQuery is IssueFieldValuesQuery with the issue's status, for a
// repository known to have issue statuses: one unknown field fails a query.
const IssueFactsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    issue(number: $number) { status { name category { key state } } issueFieldValues(first: 100) { nodes {
      ... on IssueFieldTextValue { value field { ... on IssueFieldText { name } } }
      ... on IssueFieldNumberValue { number: value field { ... on IssueFieldNumber { name } } }
      ... on IssueFieldDateValue { value field { ... on IssueFieldDate { name } } }
      ... on IssueFieldSingleSelectValue { name field { ... on IssueFieldSingleSelect { name } } }
      ... on IssueFieldMultiSelectValue { options { name } field { ... on IssueFieldMultiSelect { name } } }
    } } }
  }
}`

// IssueFieldValues reads the fields the issue carries, ErrUnsupported where
// IssueFields is.
func (h Host) IssueFieldValues(ctx context.Context, number string) ([]IssueFieldValue, error) {
	values, _, err := h.issueFacts(ctx, number, IssueFieldValuesQuery)

	return values, err
}

// IssueFacts is IssueFieldValues with the issue's status in an Issue that
// holds nothing else. A host that takes the fields alone gives no status.
func (h Host) IssueFacts(ctx context.Context, number string) ([]IssueFieldValue, Issue, error) {
	values, iss, err := h.issueFacts(ctx, number, IssueFactsQuery)
	if errors.Is(err, ErrUnsupported) {
		values, err = h.IssueFieldValues(ctx, number)
	}

	return values, iss, err
}

func (h Host) issueFacts(ctx context.Context, number, query string) ([]IssueFieldValue, Issue, error) {
	if h.glab() {
		return nil, Issue{}, ErrUnsupported
	}

	var payload struct {
		Data struct {
			Repository struct {
				Issue struct {
					Status           *issueStatus `json:"status"`
					IssueFieldValues struct {
						Nodes []struct {
							Value   string             `json:"value"`
							Number  *float64           `json:"number"`
							Name    string             `json:"name"`
							Options []IssueFieldOption `json:"options"`
							Field   struct {
								Name string `json:"name"`
							} `json:"field"`
						} `json:"nodes"`
					} `json:"issueFieldValues"`
				} `json:"issue"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &payload, "api", "graphql", "-f", "query="+query,
		"-F", "owner={owner}", "-F", "name={repo}", "-F", "number="+number)
	if err != nil {
		if strings.Contains(err.Error(), "doesn't exist on type") {
			return nil, Issue{}, ErrUnsupported
		}

		return nil, Issue{}, err
	}

	nodes := payload.Data.Repository.Issue.IssueFieldValues.Nodes
	out := make([]IssueFieldValue, 0, len(nodes))

	for _, n := range nodes {
		value := n.Value

		switch {
		case n.Number != nil:
			value = strconv.FormatFloat(*n.Number, 'f', -1, 64)
		case len(n.Options) > 0:
			names := make([]string, 0, len(n.Options))
			for _, o := range n.Options {
				names = append(names, o.Name)
			}

			value = strings.Join(names, ", ")
		case n.Name != "":
			value = n.Name
		}

		if n.Field.Name != "" {
			out = append(out, IssueFieldValue{Name: n.Field.Name, Value: value})
		}
	}

	var iss Issue

	payload.Data.Repository.Issue.Status.on(&iss)

	return out, iss, nil
}

// An IssueFieldWrite is one field's new value, in the mutation's own shape:
// exactly one of the values is set, or Delete clears the field.
type IssueFieldWrite struct {
	FieldID string   `json:"fieldId"`
	Text    *string  `json:"textValue,omitempty"`
	Number  *float64 `json:"numberValue,omitempty"`
	Date    *string  `json:"dateValue,omitempty"`
	Option  string   `json:"singleSelectOptionId,omitempty"`
	Options []string `json:"multiSelectOptionIds,omitempty"`
	Delete  bool     `json:"delete,omitempty"`
}

// SetIssueFieldsMutation writes an issue's fields in one request.
const SetIssueFieldsMutation = `mutation($issue: ID!, $fields: [IssueFieldCreateOrUpdateInput!]!) {
  setIssueFieldValue(input: {issueId: $issue, issueFields: $fields}) { issue { id } }
}`

// SetIssueFieldsBody is the request SetIssueFields sends for the issue's
// node id. It goes as a JSON body, since `gh api -F` sends a decimal as a
// string and carries no list of objects.
func SetIssueFieldsBody(issueID string, writes []IssueFieldWrite) (string, error) {
	body, err := json.Marshal(map[string]any{
		"query":     SetIssueFieldsMutation,
		"variables": map[string]any{"issue": issueID, "fields": writes},
	})
	if err != nil {
		return "", fmt.Errorf("encoding the issue fields: %w", err)
	}

	return string(body), nil
}

// SetIssueFields writes the fields on the issue.
func (h Host) SetIssueFields(ctx context.Context, number string, writes []IssueFieldWrite) error {
	if len(writes) == 0 {
		return nil
	}

	if h.glab() {
		return ErrUnsupported
	}

	var node struct {
		Data struct {
			Repository struct {
				Issue struct {
					ID string `json:"id"`
				} `json:"issue"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &node, "api", "graphql", "-f", "query="+IssueNodeQuery,
		"-F", "owner={owner}", "-F", "name={repo}", "-F", "number="+number)
	if err != nil {
		return err
	}

	body, err := SetIssueFieldsBody(node.Data.Repository.Issue.ID, writes)
	if err != nil {
		return err
	}

	_, err = h.runInput(ctx, body, "api", "graphql", "--input", "-")

	return err
}
