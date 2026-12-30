package lookaround

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
)

// The feed says where a merged request stands, whether its base landed in
// the window, before it, or never.
func TestDeriveFeedStanding(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	merged := func(n int, head, base string) forge.Touched {
		return forge.Touched{
			Number: n, Status: forge.Merged, Head: head, Base: base, CreatedAt: at, MergedAt: at,
		}
	}
	f := Facts{
		Prefix: "FT", Default: "main",
		Activity: &forge.Activity{Requests: []forge.Touched{
			merged(1, "FT-1/a", "main"), merged(2, "FT-2/b", "FT-20/open"), merged(3, "FT-3/c", "FT-30/landed"),
			merged(4, "FT-4/d", "FT-40/unread"),
		}},
		Bases: []forge.PR{
			{Number: 20, Status: forge.Open, Head: "FT-20/open", Base: "main"},
			{Number: 30, Status: forge.Merged, Head: "FT-30/landed", Base: "main", MergedAt: at.Add(time.Hour)},
		},
		BasesUnread: map[string]bool{"FT-40/unread": true},
	}

	var got []string
	for _, r := range DeriveFeed(f, at.Add(2*time.Hour), Window{Since: at.Add(-time.Hour)}).Feed.Rows {
		got = append(got, r.Key+" "+r.PR.HeldBy+"|"+r.PR.LandedOn+" "+r.Summary)
	}

	slices.Sort(got)

	if want := "FT-1 |main merged, FT-2 FT-20| merged into FT-20, FT-3 |main merged, FT-4 | merged"; strings.Join(
		got,
		", ",
	) != want {
		t.Errorf("rows = %s, want %s", strings.Join(got, ", "), want)
	}
}

// Each base is asked for once, the ones above it too, and never the
// default branch or one whose landing the window holds.
func TestCollectBases(t *testing.T) {
	at := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	merged := func(n int, head, base string) forge.Touched {
		return forge.Touched{Number: n, Status: forge.Merged, Head: head, Base: base, MergedAt: at}
	}
	calls := hostScript(t, map[string]string{
		"repo view": `{"defaultBranchRef":{"name":"main"}}`,
		"--head FT-20/lead": `[{"number":20,"state":"MERGED","headRefName":"FT-20/lead","baseRefName":"FT-21/outer",
			"mergedAt":"2026-10-20T00:00:00Z"}]`,
		"--head FT-21/outer": `[{"number":21,"state":"OPEN","headRefName":"FT-21/outer","baseRefName":"main"}]`,
		"--head FT-30/down":  "FAIL HTTP 502",
	})
	in := Inputs{Prefix: "FT", Host: &forge.Host{Name: "gh"}}

	def, bases, unread := collectBases(t.Context(), in, []forge.Touched{
		merged(1, "FT-1/a", "main"), merged(2, "FT-2/b", "FT-20/lead"), merged(3, "FT-3/c", "FT-20/lead"),
		merged(4, "FT-4/d", "FT-1/a"), merged(5, "FT-5/e", "FT-30/down"),
		{Number: 6, Status: forge.Open, Base: "FT-60/x"},
	})

	if def != "main" || len(bases) != 2 || !unread["FT-30/down"] || len(unread) != 1 {
		t.Errorf("def %q, bases %+v, unread %v", def, bases, unread)
	}

	heads := 0

	for _, c := range *calls {
		if strings.Contains(c, "--head") {
			heads++
		}
	}

	if heads != 3 {
		t.Errorf("asked for %d branches, want 3: %v", heads, *calls)
	}

	*calls = nil

	if def, _, _ := collectBases(t.Context(), in, []forge.Touched{{Status: forge.Open}}); def != "" || len(*calls) > 0 {
		t.Errorf("with nothing merged it asked %v", *calls)
	}
}
