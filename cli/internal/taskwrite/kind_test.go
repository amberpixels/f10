package taskwrite

import (
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
)

func TestApplyKind(t *testing.T) {
	t.Parallel()

	e := &facts.Effective{
		TrackerKinds: map[string][]string{"bug": {"type:bug"}},
		CreateStatus: "Todo",
		CreateLabels: []string{"triage"},
	}

	for _, tt := range []struct {
		name, kind string
		created    bool
		in         hostops.Props
		want       hostops.Props
	}{
		{"bug with defaults", "bug", true, hostops.Props{}, hostops.Props{Status: "Todo", Labels: []string{"type:bug", "triage"}}},
		{"explicit status wins", "refactor", true, hostops.Props{Status: "Doing"}, hostops.Props{Status: "Doing", Labels: []string{"refactor", "triage"}}},
		{"a feature adds no kind label", "feature", true, hostops.Props{}, hostops.Props{Status: "Todo", Labels: []string{"triage"}}},
		{"no label doubled", "bug", true, hostops.Props{Labels: []string{"Type:Bug"}}, hostops.Props{Status: "Todo", Labels: []string{"Type:Bug", "triage"}}},
		{"update adds only the kind", "spike", false, hostops.Props{}, hostops.Props{Labels: []string{"spike"}}},
	} {
		p := tt.in
		if err := ApplyKind(e, &p, tt.kind, tt.created); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		if p.Status != tt.want.Status || !slices.Equal(p.Labels, tt.want.Labels) {
			t.Errorf("%s: got %+v, want %+v", tt.name, p, tt.want)
		}
	}

	off := &facts.Effective{CreateStatus: "Todo", TrackerStatusOff: true}
	if p := (hostops.Props{}); ApplyKind(off, &p, "", true) != nil || p.Status != "" {
		t.Errorf("status off: got %q, want no status", p.Status)
	}

	if err := ApplyKind(nil, &hostops.Props{}, "chore", true); err == nil {
		t.Error("an unknown kind was taken")
	}
}
