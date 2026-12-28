package atlas

import (
	"os"
	"path/filepath"
	"testing"
)

func outlineDir(t *testing.T, name string, files map[string]string) Checkout {
	t.Helper()

	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	for f, body := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return Checkout{Main: dir, Name: name, ID: "example.com/acme/" + name}
}

func TestOutlineDrawsEdgesWithNoGitAndRealIDs(t *testing.T) {
	t.Parallel()

	// neither directory is a git checkout, so a git read would fail
	lib := outlineDir(t, "gears", map[string]string{"go.mod": "module example.com/acme/gears\n"})
	app := outlineDir(t, "shop", map[string]string{
		"go.mod": "module example.com/acme/shop\n\nrequire example.com/acme/gears v0.1.0\n",
	})
	tool := outlineDir(t, "wrench", nil)

	// the app is private and aliased: here it still goes by its own id
	entries := map[string]Entry{
		app.Main:  {Alias: "client-app"},
		tool.Main: {Links: []Link{{To: "gears", Relation: "plugin for"}}},
	}

	edges, warnings := Outline(entries, []Checkout{lib, app, tool})
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}

	got := map[string]string{}
	for _, e := range edges {
		got[e.From+" > "+e.To] = e.Kind + ":" + e.Relation + ":" + e.Manifest
	}

	if got[app.ID+" > "+lib.ID] != "depends::go.mod" {
		t.Errorf("the private app's edge = %q in %v", got[app.ID+" > "+lib.ID], got)
	}

	if got[tool.ID+" > "+lib.ID] != "link:plugin for:" {
		t.Errorf("the declared link = %q in %v", got[tool.ID+" > "+lib.ID], got)
	}
}

func TestOutlineKeepsDeclaredLinksOfABrokenManifest(t *testing.T) {
	t.Parallel()

	lib := outlineDir(t, "gears", map[string]string{"go.mod": "module example.com/acme/gears\n"})
	app := outlineDir(t, "shop", map[string]string{"package.json": "{ not json"})

	edges, warnings := Outline(
		map[string]Entry{app.Main: {Links: []Link{{To: "gears", Relation: "uses"}}}},
		[]Checkout{lib, app},
	)

	if len(warnings) != 1 {
		t.Errorf("warnings = %v, want one", warnings)
	}

	if len(edges) != 1 || edges[0].Relation != "uses" || edges[0].From != app.ID {
		t.Errorf("edges = %+v, want the declared link alone", edges)
	}
}
