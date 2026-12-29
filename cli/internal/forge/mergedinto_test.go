package forge

import (
	"strconv"
	"testing"
)

func TestMergedInto(t *testing.T) {
	limit := strconv.Itoa(MergedIntoLimit)

	script(t, map[string]string{
		"gh pr list --state merged --search -base:main --json " + MergedIntoFields + " --limit " + limit: `[
		  {"number":8,"state":"MERGED","headRefName":"GH-8","baseRefName":"GH-7","mergedAt":"2026-10-05T00:00:00Z"},
		  {"number":9,"state":"MERGED","headRefName":"GH-9","baseRefName":"release","mergedAt":"2026-10-06T00:00:00Z"}]`,
		"glab api projects/:fullpath/merge_requests?not%5Btarget_branch%5D=main&order_by=updated_at&per_page=" +
			limit + "&sort=desc&state=merged": `[
		  {"iid":4,"state":"merged","source_branch":"GH-8","target_branch":"GH-7","merged_at":"2026-10-05T00:00:00Z"}]`,
	})

	for _, name := range []string{"gh", "glab"} {
		got, capped, err := Host{Name: name}.MergedInto(t.Context(), "main", []string{"GH-7"})
		if err != nil || capped || len(got) != 1 || got[0].Head != "GH-8" || got[0].Base != "GH-7" {
			t.Errorf("%s = %+v, capped %v, %v", name, got, capped, err)
		}
	}

	// no default branch asks nothing: the script holds no such call
	if got, _, err := (Host{Name: "gh"}).MergedInto(t.Context(), "", []string{"GH-7"}); err != nil || got != nil {
		t.Errorf("no default = %+v, %v", got, err)
	}

	// no heads keeps every request merged into another branch
	if got, _, err := (Host{Name: "gh"}).MergedInto(t.Context(), "main", nil); err != nil || len(got) != 2 {
		t.Errorf("every head = %+v, %v", got, err)
	}
}
