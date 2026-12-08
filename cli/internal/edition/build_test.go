package edition

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// repoRoot is the plugin source: this checkout's root.
var repoRoot = filepath.Join("..", "..", "..")

func build(t *testing.T, name string, skills []string) string {
	t.Helper()

	e, err := New(repoRoot, name, skills)
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), name)
	if _, err := Build(repoRoot, out, e); err != nil {
		t.Fatal(err)
	}

	return out
}

// files lists every file under root, relative to it.
func files(t *testing.T, root string) []string {
	t.Helper()

	var out []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(root, path)
		out = append(out, rel)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

var fenceLine = regexp.MustCompile(`(?m)^\s*<!-- edition:.*-->\s*\n`)

// The default edition is the source: every file it writes, plugin.json and
// hooks.json included, matches its source byte for byte bar the fence lines.
// It also runs the fence parser over every real prose file.
func TestDefaultEditionIsTheSource(t *testing.T) {
	out := build(t, DefaultName, nil)

	got := files(t, out)
	if len(got) < 50 {
		t.Fatalf("the default build wrote only %d files", len(got))
	}

	for _, rel := range got {
		if rel == markerFile {
			continue
		}

		want, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil {
			t.Fatalf("%s has no source: %v", rel, err)
		}

		have, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(have, fenceLine.ReplaceAll(want, nil)) {
			t.Errorf("%s differs from its source", rel)
		}
	}

	for _, rel := range []string{pluginFile, hooksFile, filepath.Join("skills", "plan", "SKILL.md"), filepath.Join("bin", "f10")} {
		if _, err := os.Stat(filepath.Join(out, rel)); err != nil {
			t.Errorf("the default build has no %s", rel)
		}
	}

	src, err := os.Stat(filepath.Join(repoRoot, "bin", "f10"))
	if err != nil {
		t.Fatal(err)
	}

	built, err := os.Stat(filepath.Join(out, "bin", "f10"))
	if err != nil {
		t.Fatal(err)
	}

	if built.Mode().Perm() != src.Mode().Perm() {
		t.Errorf("bin/f10 mode %v, want %v", built.Mode().Perm(), src.Mode().Perm())
	}
}

// identifier is a token the name rule leaves alone on purpose. A token outside
// it means new prose put the word in a context the rule does not foresee.
var (
	tokenRe    = regexp.MustCompile(`[\w.~/@$-]*f10[\w.~/@$-]*`)
	identifier = regexp.MustCompile(`[./-]f10|f10[-@_/]|f10\.\w|\wf10|f10\w`)
)

func TestProbeEdition(t *testing.T) {
	all, err := SourceSkills(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	var kept []string

	for _, s := range all {
		if s != "review" {
			kept = append(kept, s)
		}
	}

	out := build(t, "acme", kept)

	if _, err := os.Stat(filepath.Join(out, "skills", "review")); err == nil {
		t.Error("the cut review skill was written")
	}

	var plugin struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}

	readJSON(t, filepath.Join(out, pluginFile), &plugin)

	var source struct {
		Version string `json:"version"`
	}

	readJSON(t, filepath.Join(repoRoot, pluginFile), &source)

	if plugin.Name != "acme" || plugin.Version != source.Version {
		t.Errorf("plugin.json name %q version %q, want acme %q", plugin.Name, plugin.Version, source.Version)
	}

	hooks, err := os.ReadFile(filepath.Join(out, hooksFile))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(hooks, []byte(`"matcher": "acme:.*"`)) || bytes.Contains(hooks, []byte(`"f10:.*"`)) {
		t.Errorf("hooks.json's skill matcher was not renamed:\n%s", hooks)
	}

	for _, rel := range files(t, out) {
		if strings.HasPrefix(rel, "bin"+string(filepath.Separator)) {
			continue
		}

		data, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}

		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "/f10:") {
				t.Errorf("%s:%d: /f10: survived: %s", rel, i+1, line)
			}

			for _, tok := range tokenRe.FindAllString(line, -1) {
				if !identifier.MatchString(strings.TrimRight(tok, ".")) {
					t.Errorf("%s:%d: f10 survived outside an identifier: %q", rel, i+1, tok)
				}
			}
		}
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func TestBuildReplacesAPreviousBuild(t *testing.T) {
	e, err := DefaultSpec(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "dist", "f10")

	if _, err := Build(repoRoot, out, e); err != nil {
		t.Fatal(err)
	}

	stray := filepath.Join(out, "skills", "gone", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(stray, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Build(repoRoot, out, e); err != nil {
		t.Fatalf("a second build into the same out: %v", err)
	}

	if _, err := os.Stat(stray); err == nil {
		t.Error("the second build kept a file the first one's out held")
	}

	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Errorf("the build left temporary directories beside out: %v", entries)
	}
}

func TestBuildRefusesOut(t *testing.T) {
	e, err := DefaultSpec(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	notBuild := t.TempDir()
	if err := os.WriteFile(filepath.Join(notBuild, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	// another plugin checkout holds a plugin.json but no build marker
	plugin := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plugin, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(plugin, pluginFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	abs, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(t.TempDir(), "src")
	if err := os.Symlink(abs, link); err != nil {
		t.Fatal(err)
	}

	skillsLink := filepath.Join(t.TempDir(), "skills")
	if err := os.Symlink(filepath.Join(abs, "skills"), skillsLink); err != nil {
		t.Fatal(err)
	}

	cases := []struct{ out, want string }{
		{repoRoot, "holds the source"},
		{filepath.Join(repoRoot, ".."), "holds the source"},
		{filepath.Join(repoRoot, "skills", "x"), "inside the source's skills/"},
		{notBuild, "not a previous build"},
		{plugin, "not a previous build"},
		{link, "holds the source"},
		{skillsLink, "inside the source's skills/"},
	}

	for _, c := range cases {
		if _, err := Build(repoRoot, c.out, e); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Build into %s: %v, want %q", c.out, err, c.want)
		}
	}

	if data, err := os.ReadFile(filepath.Join(notBuild, "notes.txt")); err != nil || string(data) != "mine" {
		t.Error("a refused build touched the out directory")
	}

	if _, err := os.Stat(filepath.Join(plugin, pluginFile)); err != nil {
		t.Error("a refused build touched the other plugin checkout")
	}
}
