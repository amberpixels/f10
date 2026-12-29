package forge

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// typedSince is the gh release that added issue types and blocked-by links,
// as flags and as JSON fields.
var typedSince = [3]int{2, 94, 0}

// typedCLIs holds each CLI's answer, since its version holds for the process.
var typedCLIs sync.Map // CLI name -> bool

// ForgetVersions empties the version cache, so each test reads its own.
func ForgetVersions() { typedCLIs.Clear() }

var versionRe = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

// typed reports a gh that knows issue types and blocked-by links. GitLab,
// an older gh and a version that cannot be read all answer no, so a caller
// files the kind as a label and links nothing, as before either existed.
func (h Host) typed(ctx context.Context) bool {
	if h.glab() || h.Local {
		return false
	}

	if got, ok := typedCLIs.Load(h.Name); ok {
		yes, _ := got.(bool)

		return yes
	}

	// not through run, which would name the repository on the call
	res, err := shell.Capture(ctx, h.Dir, h.Name, "--version")
	yes := err == nil && res.Code == 0 && versionAtLeast(res.Stdout, typedSince)
	typedCLIs.Store(h.Name, yes)

	return yes
}

func versionAtLeast(out string, least [3]int) bool {
	m := versionRe.FindStringSubmatch(out)
	if m == nil {
		return false
	}

	for i, want := range least {
		got, _ := strconv.Atoi(m[i+1])
		if got != want {
			return got > want
		}
	}

	return true
}

// IssueTypesQuery reads a repository's issue types.
const IssueTypesQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    issueTypes(first: 50) { nodes { name isEnabled } }
  }
}`

// IssueTypes is the names of the repository's enabled issue types. GitLab
// and a gh too old to set one answer ErrUnsupported, and so does a GitHub
// that lacks the field or lists none.
func (h Host) IssueTypes(ctx context.Context) ([]string, error) {
	if !h.typed(ctx) {
		return nil, ErrUnsupported
	}

	var payload struct {
		Data struct {
			Repository struct {
				IssueTypes *struct {
					Nodes []struct {
						Name      string `json:"name"`
						IsEnabled bool   `json:"isEnabled"`
					} `json:"nodes"`
				} `json:"issueTypes"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &payload, "api", "graphql", "-f", "query="+IssueTypesQuery,
		"-F", "owner={owner}", "-F", "name={repo}")
	if err != nil {
		if strings.Contains(err.Error(), "doesn't exist on type") {
			return nil, ErrUnsupported
		}

		return nil, err
	}

	var names []string

	if types := payload.Data.Repository.IssueTypes; types != nil {
		for _, n := range types.Nodes {
			if n.IsEnabled {
				names = append(names, n.Name)
			}
		}
	}

	if len(names) == 0 {
		return nil, ErrUnsupported
	}

	return names, nil
}

// BlockedBy is the numbers of the issues number is marked blocked by.
// GitLab and a gh too old to read them answer ErrUnsupported.
func (h Host) BlockedBy(ctx context.Context, number string) ([]string, error) {
	if !h.typed(ctx) {
		return nil, ErrUnsupported
	}

	var payload struct {
		BlockedBy struct {
			Nodes []struct {
				Number int `json:"number"`
			} `json:"nodes"`
		} `json:"blockedBy"`
	}

	if err := h.decode(ctx, &payload, "issue", "view", number, "--json", "blockedBy"); err != nil {
		return nil, err
	}

	out := make([]string, 0, len(payload.BlockedBy.Nodes))
	for _, n := range payload.BlockedBy.Nodes {
		out = append(out, strconv.Itoa(n.Number))
	}

	return out, nil
}

// SetBlockedBy marks number as blocked by base, or with blocked false takes
// the mark off. GitLab and a gh too old to write it answer ErrUnsupported.
func (h Host) SetBlockedBy(ctx context.Context, number, base string, blocked bool) error {
	if !h.typed(ctx) {
		return ErrUnsupported
	}

	flag := "--add-blocked-by"
	if !blocked {
		flag = "--remove-blocked-by"
	}

	_, err := h.run(ctx, "issue", "edit", number, flag, base)

	return err
}
