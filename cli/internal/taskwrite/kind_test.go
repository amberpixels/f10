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
		// a kind tracker.kinds declares is the project's filing: no word, no labels to take back
		{"bug with defaults", "bug", true, hostops.Props{}, hostops.Props{Status: "Todo", Labels: []string{"type:bug", "triage"}}},
		{
			"explicit status wins", "refactor", true,
			hostops.Props{Status: "Doing"},
			hostops.Props{Status: "Doing", Labels: []string{"refactor", "triage"}, Kind: "refactor", KindLabels: []string{"refactor"}},
		},
		{
			"a feature adds no kind label", "feature", true,
			hostops.Props{},
			hostops.Props{Status: "Todo", Labels: []string{"triage"}, Kind: "feature"},
		},
		{"no label doubled", "bug", true, hostops.Props{Labels: []string{"Type:Bug"}}, hostops.Props{Status: "Todo", Labels: []string{"Type:Bug", "triage"}}},
		{
			"update adds only the kind", "spike", false,
			hostops.Props{},
			hostops.Props{Labels: []string{"spike"}, Kind: "spike", KindLabels: []string{"spike"}},
		},
		{
			"a label the caller passed is not the kind's to take back", "spike", false,
			hostops.Props{Labels: []string{"spike"}},
			hostops.Props{Labels: []string{"spike"}, Kind: "spike"},
		},
	} {
		p := tt.in
		if _, err := ApplyKind(e, &p, tt.kind, tt.created); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		if p.Status != tt.want.Status || !slices.Equal(p.Labels, tt.want.Labels) || p.Kind != tt.want.Kind ||
			!slices.Equal(p.KindLabels, tt.want.KindLabels) {
			t.Errorf("%s: got %+v, want %+v", tt.name, p, tt.want)
		}
	}

	off := &facts.Effective{CreateStatus: "Todo", TrackerStatusOff: true}
	p := hostops.Props{}
	if _, err := ApplyKind(off, &p, "", true); err != nil || p.Status != "" || p.Kind != "" {
		t.Errorf("status off: got %q and kind %q, want neither", p.Status, p.Kind)
	}

	if _, err := ApplyKind(nil, &hostops.Props{}, "chore", true); err == nil {
		t.Error("an unknown kind was taken")
	}
}
