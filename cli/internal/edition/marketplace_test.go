package edition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// marketplaceRepo is a manifest with a built plugin beside it at dist/acme.
func marketplaceRepo(t *testing.T, body string) (Manifest, string) {
	t.Helper()

	path := writeManifest(t, body)
	out := filepath.Join(filepath.Dir(path), "dist", "acme")

	if err := os.MkdirAll(filepath.Join(out, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}

	plugin := `{"name": "acme", "version": "1.0.0", "description": "the acme edition"}`
	if err := os.WriteFile(filepath.Join(out, pluginFile), []byte(plugin), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}

	return m, out
}

func TestWriteMarketplace(t *testing.T) {
	t.Parallel()

	m, out := marketplaceRepo(t, "name: acme\nf10: 0.100.0\nmarketplace: {name: acme-tools, owner: Acme Platform}\n")
	root := filepath.Dir(m.Path)

	got, err := WriteMarketplace(root, m, out)
	if err != nil || !got.Created || got.Name != "acme-tools" {
		t.Fatalf("WriteMarketplace = %+v, %v; want acme-tools created", got, err)
	}

	var doc marketplaceDoc

	readJSON(t, got.Path, &doc)

	if doc.Owner.Name != "Acme Platform" || len(doc.Plugins) != 1 || doc.Plugins[0].Name != "acme" ||
		string(doc.Plugins[0].Source) != `"./dist/acme"` || doc.Plugins[0].Description != "the acme edition" {
		t.Errorf("marketplace.json reads %+v", doc)
	}

	// a second publish leaves the file as the team keeps it
	kept := `{"name":"acme-tools","owner":{"name":"x"},"plugins":[{"name":"other","source":{"source":"github","repo":"a/b"}},{"name":"acme","source":"./dist/acme"}]}`
	if err := os.WriteFile(got.Path, []byte(kept), 0o644); err != nil {
		t.Fatal(err)
	}

	again, err := WriteMarketplace(root, m, out)
	if err != nil || again.Created {
		t.Fatalf("WriteMarketplace over an existing file = %+v, %v", again, err)
	}

	if have, _ := os.ReadFile(got.Path); string(have) != kept {
		t.Errorf("the existing file was rewritten:\n%s", have)
	}
}

func TestWriteMarketplaceRefuses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, body, existing, want string
		outside                    bool
	}{
		{name: "no entry", existing: `{"name":"acme","plugins":[]}`, want: "lists no plugin named acme"},
		{
			name: "an entry elsewhere", existing: `{"name":"acme","plugins":[{"name":"acme","source":"./build"}]}`,
			want: "the build is at ./dist/acme",
		},
		{
			name: "another marketplace name", body: "marketplace: {name: tools}\n",
			existing: `{"name":"acme","plugins":[{"name":"acme","source":"./dist/acme"}]}`, want: "make them the same",
		},
		{name: "an out outside the root", outside: true, want: "is not inside the marketplace"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			m, out := marketplaceRepo(t, "name: acme\nf10: 0.100.0\n"+c.body)
			root := filepath.Dir(m.Path)

			if c.outside {
				out = t.TempDir()
			}

			if c.existing != "" {
				path := filepath.Join(root, MarketplaceFile)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(path, []byte(c.existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			if _, err := WriteMarketplace(root, m, out); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestMarketplaceNames(t *testing.T) {
	t.Parallel()

	// a declared name is checked when the manifest is read
	for _, name := range []string{"claude-plugins-official", "claude.code.plugins", "claudeai-x", "a..b", "-x"} {
		path := writeManifest(t, "name: acme\nf10: 0.100.0\nmarketplace: {name: "+name+"}\n")
		if _, err := ReadManifest(path); err == nil || !strings.Contains(err.Error(), "marketplace.name") {
			t.Errorf("%s: err = %v, want a marketplace.name refusal", name, err)
		}
	}

	// the edition's own name is checked only when it becomes the marketplace's
	m, err := ReadManifest(writeManifest(t, "name: inline\nf10: 0.100.0\n"))
	if err != nil {
		t.Fatal(err)
	}

	if err := m.CheckMarketplace(); err == nil || !strings.Contains(err.Error(), "set `marketplace.name`") {
		t.Errorf("CheckMarketplace = %v, want the fix to set marketplace.name", err)
	}

	m.Marketplace.Name = "inline-tools"
	if err := m.CheckMarketplace(); err != nil {
		t.Errorf("CheckMarketplace with a declared name = %v", err)
	}
}

func TestBumpVersion(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, body, want string }{
		{
			"keeps the comment", "name: acme # ours\nf10: 0.100.0\nversion: 1.2.0  # the plugin's own\n",
			"name: acme # ours\nf10: 0.100.0\nversion: 1.2.1  # the plugin's own\n",
		},
		{
			"a quoted version",
			"name: acme\nversion: \"1.2.0\"\nf10: 0.100.0\n",
			"name: acme\nversion: 1.2.1\nf10: 0.100.0\n",
		},
		{
			"adds the line",
			"name: acme\nf10: 0.100.0\nskills: [ship]\n",
			"name: acme\nf10: 0.100.0\nversion: 1.2.1\nskills: [ship]\n",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			path := writeManifest(t, c.body)
			if err := BumpVersion(path, "1.2.1"); err != nil {
				t.Fatal(err)
			}

			if got, _ := os.ReadFile(path); string(got) != c.want {
				t.Errorf("the manifest reads:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}

	// a version the manifest's own check refuses leaves the file as it was
	path := writeManifest(t, "name: acme\nf10: 0.100.0\nversion: 1.2.0\n")
	if err := BumpVersion(path, "next"); err == nil {
		t.Error("BumpVersion took a version that is not X.Y.Z")
	}

	if got, _ := os.ReadFile(path); !strings.Contains(string(got), "version: 1.2.0") {
		t.Errorf("a refused bump changed the manifest:\n%s", got)
	}
}

func TestNextVersion(t *testing.T) {
	t.Parallel()

	for part, want := range map[string]string{"patch": "1.2.4", "minor": "1.3.0", "major": "2.0.0"} {
		if got, err := NextVersion("1.2.3", part); err != nil || got != want {
			t.Errorf("NextVersion(1.2.3, %s) = %q, %v; want %s", part, got, err, want)
		}
	}

	if _, err := NextVersion("1.2.3", "build"); err == nil {
		t.Error("NextVersion took an unknown part")
	}
}
