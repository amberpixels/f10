package storage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBundlePlans(t *testing.T) {
	bundled := "# A\n\nBundle: A+B\nSize: large\n\n## Stages\n"
	own := "# A\n\nSize: small\n\n## Stages\n"
	late := "# A\n\nSize: small\n\n## Riders\nBundle: A+B\n"

	for _, tc := range []struct {
		name      string
		plans     map[string]string
		members   []string
		want      []string
		unplanned []string
		planned   bool
		several   bool
	}{
		{
			name: "no plan at all", members: []string{"A", "B"},
			unplanned: []string{"A", "B"},
		},
		{
			name: "only the rider planned", plans: map[string]string{"B": own}, members: []string{"A", "B"},
			want: []string{"B"}, unplanned: []string{"A"}, several: true,
		},
		{
			name: "lead plan covers the bundle", plans: map[string]string{"A": bundled, "B": own}, members: []string{"A", "B"},
			want: []string{"A"}, planned: true,
		},
		{
			name: "each member planned alone", plans: map[string]string{"A": own, "B": own}, members: []string{"A", "B"},
			want: []string{"A", "B"}, planned: true, several: true,
		},
		{
			name: "rider unplanned", plans: map[string]string{"A": own}, members: []string{"A", "B", "C"},
			want: []string{"A"}, unplanned: []string{"B", "C"}, several: true,
		},
		{
			name: "Bundle: under a section is not a header", plans: map[string]string{"A": late}, members: []string{"A", "B"},
			want: []string{"A"}, unplanned: []string{"B"}, several: true,
		},
		{
			name: "a task alone", plans: map[string]string{"A": own}, members: []string{"A"},
			want: []string{"A"}, planned: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := Root(t.TempDir())
			if err := os.MkdirAll(root.Plans(), 0o750); err != nil {
				t.Fatal(err)
			}

			for id, body := range tc.plans {
				if err := os.WriteFile(filepath.Join(root.Plans(), id+".md"), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			got := root.BundlePlans(tc.members)
			if !slices.Equal(got.Plans, tc.want) || !slices.Equal(got.Unplanned, tc.unplanned) {
				t.Errorf("plans %v unplanned %v; want %v and %v", got.Plans, got.Unplanned, tc.want, tc.unplanned)
			}

			if got.Planned() != tc.planned || got.Several() != tc.several {
				t.Errorf("planned %v several %v; want %v and %v", got.Planned(), got.Several(), tc.planned, tc.several)
			}
		})
	}
}
