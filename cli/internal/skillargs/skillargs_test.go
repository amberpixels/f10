package skillargs

import (
	"slices"
	"testing"
)

// A colon after an id is punctuation, and one after any other first word is a flow.
func TestParseColon(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw, flow, subject string
		ids                []string
		colon              bool
	}{
		{"FT-1: how should this look?", "", "FT-1", []string{"FT-1"}, true},
		{"FT-1 how should this look?", "", "FT-1", []string{"FT-1"}, false},
		{"FT-1+FT-2: both", "", "FT-1+FT-2", []string{"FT-1", "FT-2"}, true},
		{"FT-T12: an idea", "", "FT-T12", []string{"FT-T12"}, true},
		{"#12: a note", "", "#12", []string{"#12"}, true},
		{"12: a note", "", "12", []string{"12"}, true},
		{
			"https://github.com/acme/app/issues/9: a note", "", "https://github.com/acme/app/issues/9",
			[]string{"https://github.com/acme/app/issues/9"},
			true,
		},
		{"--driven FT-1: a note", "", "FT-1", []string{"FT-1"}, true},
		{"chore: FT-1: a note", "chore", "FT-1", []string{"FT-1"}, true},
		{"chore: Add a flag", "chore", "Add", nil, false},
		{"add FT-1: a note", "", "add", nil, false},
		{"FT-1+: a note", "FT-1+", "a", nil, false},
		{"plans/FT-5.md", "", "plans/FT-5.md", nil, false},
	} {
		a := Parse(tc.raw)
		if a.Flow != tc.flow || a.Subject != tc.subject || a.Colon != tc.colon || !slices.Equal(a.TaskIDs(), tc.ids) {
			t.Errorf("Parse(%q) = flow %q subject %q colon %v ids %v", tc.raw, a.Flow, a.Subject, a.Colon, a.TaskIDs())
		}
	}
}
