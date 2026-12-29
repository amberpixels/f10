package forge

import (
	"context"
	"net/url"
	"slices"
	"strconv"
)

// MergedIntoFields is what a request merged into another branch is read
// with: enough to name its task and its base.
const MergedIntoFields = "number,title,state,headRefName,baseRefName,url,author,createdAt,updatedAt,mergedAt,body"

// MergedIntoLimit caps the read. Reaching it reports capped, never an
// error: the newest requests are the ones a live branch absorbed.
const MergedIntoLimit = 200

// MergedInto is the merged requests whose base is not def, the default
// branch: the work other branches absorbed. heads keeps those merged into
// one of them, and nil keeps every one. It is one call whatever the number
// of heads. capped says the host held more than the read took, so an old
// one may be missing.
func (h Host) MergedInto(ctx context.Context, def string, heads []string) ([]PR, bool, error) {
	if def == "" {
		return nil, false, nil
	}

	var found []pull

	if h.glab() {
		q := url.Values{
			"state": {"merged"}, "not[target_branch]": {def}, "order_by": {"updated_at"}, "sort": {"desc"},
			"per_page": {strconv.Itoa(MergedIntoLimit)},
		}
		if err := h.decode(ctx, &found, "api", "projects/:fullpath/merge_requests?"+q.Encode()); err != nil {
			return nil, false, err
		}
	} else if err := h.decode(ctx, &found, "pr", "list", "--state", "merged", "--search", "-base:"+def,
		"--json", MergedIntoFields, "--limit", strconv.Itoa(MergedIntoLimit)); err != nil {
		return nil, false, err
	}

	var out []PR

	for _, p := range found {
		if pr := p.pr(); pr.Status == Merged && pr.Base != def && (heads == nil || slices.Contains(heads, pr.Base)) {
			out = append(out, pr)
		}
	}

	return out, len(found) >= MergedIntoLimit, nil
}
