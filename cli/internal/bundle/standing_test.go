package bundle

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
)

func TestStanding(t *testing.T) {
	t.Parallel()

	at := func(h int) time.Time { return time.Date(2026, 10, 5, h, 0, 0, 0, time.UTC) }
	merged := func(n int, head, base string, h int) forge.PR {
		return forge.PR{Number: n, Status: forge.Merged, Head: head, Base: base, MergedAt: at(h)}
	}
	in := func(n int, head, base, status string) forge.PR {
		return forge.PR{Number: n, Status: status, Head: head, Base: base}
	}
	p := merged(9, "AB-9/part", "AB-1/lead", 10)

	for _, c := range []struct {
		name   string
		pr     forge.PR
		around []forge.PR
		unread string
		want   Standing
	}{
		{"the default branch", merged(1, "AB-1/lead", "main", 9), nil, "", Standing{LandedOn: "main"}},
		{"an open request's branch", p, []forge.PR{in(1, "AB-1/lead", "main", forge.Open)}, "", Standing{HeldBy: "AB-1"}},
		{"a branch with no request", p, nil, "", Standing{HeldBy: "AB-1"}},
		{"a base closed unmerged", p, []forge.PR{in(1, "AB-1/lead", "main", forge.Closed)}, "", Standing{HeldBy: "AB-1"}},
		{"a base that landed", p, []forge.PR{merged(1, "AB-1/lead", "main", 11)}, "", Standing{LandedOn: "main"}},
		{"a base that landed at the same second", p, []forge.PR{merged(1, "AB-1/lead", "main", 10)}, "", Standing{LandedOn: "main"}},
		{
			"a base stamped a second before what it took along",
			forge.PR{Number: 9, Status: forge.Merged, Head: "AB-9/part", Base: "AB-1/lead", MergedAt: at(11).Add(time.Second)},
			[]forge.PR{merged(1, "AB-1/lead", "main", 11)},
			"",
			Standing{LandedOn: "main"},
		},
		{
			"a base that landed, then opened a second request", p,
			[]forge.PR{merged(1, "AB-1/lead", "main", 11), in(2, "AB-1/lead", "main", forge.Open)},
			"",
			Standing{LandedOn: "main"},
		},
		{
			"a base whose only landing came before", p,
			[]forge.PR{merged(1, "AB-1/lead", "main", 8), in(2, "AB-1/lead", "main", forge.Open)},
			"",
			Standing{HeldBy: "AB-1"},
		},
		{
			"nested, the outer one landed", p,
			[]forge.PR{merged(1, "AB-1/lead", "AB-2/outer", 11), merged(2, "AB-2/outer", "main", 12)},
			"",
			Standing{LandedOn: "main"},
		},
		{
			"nested, the outer one open", p,
			[]forge.PR{merged(1, "AB-1/lead", "AB-2/outer", 11), in(2, "AB-2/outer", "main", forge.Open)},
			"",
			Standing{HeldBy: "AB-1"},
		},
		{"a branch no task owns", merged(9, "AB-9/part", "stage", 10), nil, "", Standing{LandedOn: "stage"}},
		{
			"a branch no task owns, with an open request", merged(9, "AB-9/part", "stage", 10),
			[]forge.PR{in(3, "stage", "main", forge.Open)},
			"",
			Standing{HeldBy: "stage"},
		},
		{"a base not read", p, nil, "AB-1/lead", Standing{}},
		{"nested, the outer one not read", p, []forge.PR{merged(1, "AB-1/lead", "AB-2/outer", 11)}, "AB-2/outer", Standing{}},
		{
			"two branches merged into each other", p,
			[]forge.PR{merged(1, "AB-1/lead", "AB-9/part", 11), p},
			"",
			Standing{HeldBy: "AB-1"},
		},
		{"still open", in(9, "AB-9/part", "AB-1/lead", forge.Open), nil, "", Standing{}},
	} {
		r := Requests{
			Default: "main", All: c.around, Unread: map[string]bool{c.unread: true},
			Owner: func(branch string) string { return ref.Match("AB", branch) },
		}
		if got := r.Standing(c.pr); got != c.want {
			t.Errorf("%s: Standing = %+v, want %+v", c.name, got, c.want)
		}
	}

	if got := (Requests{}).Standing(p); got != (Standing{}) {
		t.Errorf("no default branch known: Standing = %+v", got)
	}
}
