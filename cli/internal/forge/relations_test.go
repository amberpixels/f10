package forge

import (
	"errors"
	"slices"
	"testing"
)

const (
	typesCall = "gh api graphql -f query=" + IssueTypesQuery + " -F owner={owner} -F name={repo}"
	typedGh   = "gh version 2.94.0 (2026-06-10)\n"
)

// Issue types and blocked-by links came with gh 2.94.0: an older gh, a
// version that cannot be read and GitLab all count as without them.
func TestVersionAtLeast(t *testing.T) {
	t.Parallel()

	for out, want := range map[string]bool{
		"gh version 2.94.0 (2026-06-10)\nhttps://github.com/cli/cli/releases/tag/v2.94.0\n": true,
		"gh version 2.108.0 (2026-12-16)\n":                                                 true,
		"gh version 3.0.0\n":                                                                true,
		"gh version 2.93.9 (2026-05-20)\n":                                                  false,
		"gh version 2.9.0\n":                                                                false,
		"gh version DEV\n":                                                                  false,
		"":                                                                                  false,
	} {
		if got := versionAtLeast(out, typedSince); got != want {
			t.Errorf("versionAtLeast(%q) = %v, want %v", out, got, want)
		}
	}
}

// The repository's enabled types are listed by name. A repository with
// none, a GitHub without the field, an older gh and GitLab are unsupported,
// so the kind is filed as a label there.
func TestIssueTypes(t *testing.T) {
	listed := `{"data":{"repository":{"issueTypes":{"nodes":[
{"name":"Task","isEnabled":true},{"name":"Bug","isEnabled":true},{"name":"Epic","isEnabled":false}]}}}}`

	for _, tc := range []struct {
		name, host, version, answer string
		want                        []string
		unsupported                 bool
	}{
		{"types listed", "gh", typedGh, listed, []string{"Task", "Bug"}, false},
		{"none", "gh", typedGh, `{"data":{"repository":{"issueTypes":{"nodes":[]}}}}`, nil, true},
		{"a user repository", "gh", typedGh, `{"data":{"repository":{"issueTypes":null}}}`, nil, true},
		{"field missing", "gh", typedGh, "FAIL Field 'issueTypes' doesn't exist on type 'Repository'", nil, true},
		{"an older gh", "gh", "gh version 2.93.0 (2026-05-20)\n", listed, nil, true},
		{"GitLab", "glab", typedGh, listed, nil, true},
	} {
		script(t, map[string]string{"gh --version": tc.version, typesCall: tc.answer})

		got, err := Host{Name: tc.host}.IssueTypes(t.Context())
		if !slices.Equal(got, tc.want) || errors.Is(err, ErrUnsupported) != tc.unsupported {
			t.Errorf("%s: IssueTypes = %v, %v", tc.name, got, err)
		}
	}

	script(t, map[string]string{"gh --version": typedGh, typesCall: "FAIL HTTP 502"})

	if _, err := (Host{Name: "gh"}).IssueTypes(t.Context()); err == nil || errors.Is(err, ErrUnsupported) {
		t.Errorf("a failed read = %v, want its own error", err)
	}
}

// gh takes the type, the assignee and the milestone at create and on an
// edit. glab's calls carry neither the type nor gh's milestone.
func TestIssueWritesCarryTypeAssigneeAndMilestone(t *testing.T) {
	n := NewIssue{Title: "T", Body: "B", Labels: []string{"ui"}, Type: "Bug", Assignee: "ann", Milestone: "v2"}

	script(t, map[string]string{
		"gh issue create --title T --body B --label ui --type Bug --assignee ann --milestone v2":  "https://github.com/o/r/issues/7\n",
		"glab issue create --title T --description B --no-editor --yes --label ui --assignee ann": "https://gitlab.com/g/p/-/issues/8\n",
		"gh issue edit 7 --type Bug --milestone v2":                                               "",
		"gh issue edit 7 --remove-type":                                                           "",
		"glab issue update 7 --title T":                                                           "",
	})

	for _, host := range []string{"gh", "glab"} {
		if _, _, err := (Host{Name: host}).CreateIssue(t.Context(), n); err != nil {
			t.Errorf("%s create: %v", host, err)
		}
	}

	for _, e := range []IssueEdit{{Type: "Bug", Milestone: "v2"}, {RemoveType: true}} {
		if err := (Host{Name: "gh"}).EditIssue(t.Context(), "7", e); err != nil {
			t.Errorf("gh edit %+v: %v", e, err)
		}
	}

	if err := (Host{Name: "glab"}).EditIssue(
		t.Context(),
		"7",
		IssueEdit{Title: "T", Type: "Bug", Milestone: "v2"},
	); err != nil {
		t.Errorf("glab edit: %v", err)
	}
}

// A gh that knows issue types is asked for the type with every single
// issue. An older one keeps its field list, so its reads never fail on a
// field it does not know.
func TestIssueReadsTheTypeWhereGhKnowsIt(t *testing.T) {
	script(t, map[string]string{
		"gh --version": typedGh,
		"gh issue view 7 --json " + issueFields + ",issueType": `{"number":7,"url":"https://github.com/o/r/issues/7","issueType":{"name":"Bug"}}`,
	})

	if iss, err := (Host{Name: "gh"}).Issue(t.Context(), "7"); err != nil || iss.Type != "Bug" {
		t.Errorf("typed read = %+v, %v; want the Bug type", iss, err)
	}

	script(t, map[string]string{
		"gh issue view 7 --json " + issueFields: `{"number":7,"url":"https://github.com/o/r/issues/7"}`,
	})

	if iss, err := (Host{Name: "gh"}).Issue(t.Context(), "7"); err != nil || iss.Type != "" {
		t.Errorf("older gh read = %+v, %v; want no type and no failure", iss, err)
	}
}

// A sub-issue carries its type in GitHub's payload, so a parent's children
// read their kinds without a call each.
func TestSubIssuesCarryTheType(t *testing.T) {
	script(t, map[string]string{
		"gh api --paginate repos/{owner}/{repo}/issues/7/sub_issues": `[
{"number":8,"title":"a","state":"open","type":{"name":"Bug"},"labels":[{"name":"ui"}]},
{"number":9,"title":"b","state":"open","type":null}]`,
	})

	kids, err := Host{Name: "gh"}.Children(t.Context(), "7")
	if err != nil || len(kids) != 2 || kids[0].Type != "Bug" || kids[1].Type != "" {
		t.Errorf("children = %+v, %v", kids, err)
	}
}

// The blocked-by links are read and written on a gh that knows them. An
// older gh and GitLab are unsupported and run nothing.
func TestBlockedBy(t *testing.T) {
	script(t, map[string]string{
		"gh --version":                          typedGh,
		"gh issue view 7 --json blockedBy":      `{"blockedBy":{"nodes":[{"number":4},{"number":9}],"totalCount":2}}`,
		"gh issue edit 7 --add-blocked-by 5":    "",
		"gh issue edit 7 --remove-blocked-by 4": "",
	})

	h := Host{Name: "gh"}

	if got, err := h.BlockedBy(t.Context(), "7"); err != nil || !slices.Equal(got, []string{"4", "9"}) {
		t.Errorf("BlockedBy = %v, %v", got, err)
	}

	if err := errors.Join(
		h.SetBlockedBy(t.Context(), "7", "5", true),
		h.SetBlockedBy(t.Context(), "7", "4", false),
	); err != nil {
		t.Errorf("SetBlockedBy: %v", err)
	}

	script(t, map[string]string{})

	for _, host := range []string{"gh", "glab"} {
		_, err := Host{Name: host}.BlockedBy(t.Context(), "7")
		if set := (Host{Name: host}).SetBlockedBy(t.Context(), "7", "5", true); !errors.Is(err, ErrUnsupported) ||
			!errors.Is(set, ErrUnsupported) {
			t.Errorf("%s without blocked-by links: %v, %v", host, err, set)
		}
	}
}
