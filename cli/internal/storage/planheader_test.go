package storage_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// Only the lines before the first section are the header, so a Kind: line
// in the body never changes what the plan is.
func TestReadPlanHeader(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want storage.PlanHeader
	}{
		"header": {
			"# T\n\nRoles: x\nKind: Bug - a regression\nAreas: api, web\nDesign: small - one cause\n\n## Stages\n",
			storage.PlanHeader{Kind: "bug", Areas: []string{"api", "web"}, Small: true},
		},
		"kind in the body only": {
			"# T\n\nSize: normal - two areas\n\n## Stages\n\nKind: spike\nAreas: none\n",
			storage.PlanHeader{},
		},
	} {
		path := filepath.Join(t.TempDir(), "p.md")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := storage.ReadPlanHeader(path)
		if err != nil || got.Kind != c.want.Kind || got.Small != c.want.Small ||
			!slices.Equal(got.Areas, c.want.Areas) {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, c.want)
		}
	}

	if _, err := storage.ReadPlanHeader(filepath.Join(t.TempDir(), "none.md")); err == nil {
		t.Error("a missing plan read without an error")
	}
}
