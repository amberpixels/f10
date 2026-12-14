package edition

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// A Manifest is a custom edition as its team keeps it, in a repo of its own.
// It holds the name, the f10 release it builds against, what it keeps and the
// prose it adds. ReadManifest resolves its paths against its own directory.
type Manifest struct {
	Path string `yaml:"-"` // the manifest file, absolute

	Name string `yaml:"name"`
	// F10 pins the release the edition builds against and runs on. Moving it
	// is the deliberate act that moves the edition to a newer f10.
	F10 string `yaml:"f10"`
	// Version is the built plugin.json's version, or the pin when empty
	Version  string   `yaml:"version"`
	Skills   []string `yaml:"skills"`
	Commands []string `yaml:"commands"`
	// Steps are the team's own steps, each a markdown file named for its step
	Steps []string `yaml:"steps"`
	// Overlays maps a step to the overlay every repo of the edition shares,
	// which the build writes into the skills after that step
	Overlays map[string]string `yaml:"overlays"`
	// Project is a markdown file of the project.md headings the repos share,
	// with no frontmatter: Facts holds that half
	Project string `yaml:"project"`
	// Facts is project.md frontmatter every repo of the edition shares, kept
	// as YAML so its checker (in facts, which imports this package) reads it
	Facts yaml.Node `yaml:"facts"`
	Out   string    `yaml:"out"`
	// Marketplace names the marketplace a publish writes (marketplace.go)
	Marketplace Marketplace `yaml:"marketplace"`
}

var (
	releaseRe  = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	teamStepRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// ReadManifest reads and checks the manifest at path. An unknown key fails,
// as one in project.md does, so a typo never builds an edition that silently
// lacks what it names.
func ReadManifest(path string) (Manifest, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return Manifest{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}

	var m Manifest

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&m); err != nil && !errors.Is(err, io.EOF) {
		return Manifest{}, fmt.Errorf("%s: %w", path, err)
	}

	m.Path = path

	if err := checkManifest(&m); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", path, err)
	}

	return m, nil
}

// checkManifest checks m and makes its paths absolute.
func checkManifest(m *Manifest) error {
	var bad []string

	switch {
	case m.Name == "":
		bad = append(bad, "name: missing; it becomes the plugin name and the skill prefix")
	case !shape.MatchString(m.Name):
		bad = append(
			bad,
			fmt.Sprintf("name: %q: use up to 32 lowercase letters, digits and hyphens, a letter first", m.Name),
		)
	}

	if !releaseRe.MatchString(m.F10) {
		bad = append(bad, fmt.Sprintf("f10: %q: pin a release as X.Y.Z", m.F10))
	}

	if m.Version != "" && !releaseRe.MatchString(m.Version) {
		bad = append(bad, fmt.Sprintf("version: %q: write X.Y.Z", m.Version))
	}

	dir := filepath.Dir(m.Path)
	seen := map[string]bool{}

	for i, s := range m.Steps {
		m.Steps[i] = resolve(dir, s)
		name := StepName(m.Steps[i])

		switch {
		case filepath.Ext(s) != ".md":
			bad = append(bad, fmt.Sprintf("steps: %s: a step is a .md file", s))
		case !teamStepRe.MatchString(name):
			bad = append(
				bad,
				fmt.Sprintf("steps: %s: %q is not a step name; lowercase letters, digits, - and _", s, name),
			)
		case seen[name]:
			bad = append(bad, fmt.Sprintf("steps: %s: a second step named %q", s, name))
		}

		seen[name] = true

		if !isFile(m.Steps[i]) {
			bad = append(bad, fmt.Sprintf("steps: %s: no such file", s))
		}
	}

	for _, step := range slices.Sorted(maps.Keys(m.Overlays)) {
		m.Overlays[step] = resolve(dir, m.Overlays[step])

		switch {
		case !teamStepRe.MatchString(step):
			bad = append(bad, fmt.Sprintf("overlays.%s: not a step name; lowercase letters, digits, - and _", step))
		case !isFile(m.Overlays[step]):
			bad = append(bad, fmt.Sprintf("overlays.%s: %s: no such file", step, m.Overlays[step]))
		}
	}

	if m.Project != "" {
		m.Project = resolve(dir, m.Project)

		data, err := os.ReadFile(m.Project)

		switch {
		case err != nil:
			bad = append(bad, fmt.Sprintf("project: %s: no such file", m.Project))
		case bytes.HasPrefix(data, []byte("---")):
			bad = append(
				bad,
				fmt.Sprintf(
					"project: %s opens with frontmatter; declare those keys under `facts:` in the manifest",
					m.Project,
				),
			)
		}
	}

	if m.Out != "" {
		m.Out = resolve(dir, m.Out)
	}

	if m.Marketplace.Name != "" {
		if err := checkMarketplaceName(m.Marketplace.Name); err != nil {
			bad = append(bad, "marketplace.name: "+err.Error())
		}
	}

	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "\n"))
	}

	return nil
}

// HasFacts reports whether the manifest declares any facts.
func (m Manifest) HasFacts() bool { return len(m.Facts.Content) > 0 }

// FactsYAML is the facts block as YAML text, for a frontmatter checker.
func (m Manifest) FactsYAML() ([]byte, error) {
	if !m.HasFacts() {
		return nil, nil
	}

	// in block style, however the manifest wrote it, since it becomes the
	// frontmatter of the project.md the plugin carries
	block := m.Facts
	blockStyle(&block)

	return yaml.Marshal(&block)
}

// blockStyle is n with every mapping and sequence in block style. It copies
// the nodes it changes, so the manifest's own stay as they were read.
func blockStyle(n *yaml.Node) {
	n.Style &^= yaml.FlowStyle
	n.Content = slices.Clone(n.Content)

	for i, c := range n.Content {
		child := *c
		blockStyle(&child)
		n.Content[i] = &child
	}
}

// Files are the manifest and every file it names, absolute.
func (m Manifest) Files() []string {
	files := append([]string{m.Path}, m.Steps...)
	for _, step := range slices.Sorted(maps.Keys(m.Overlays)) {
		files = append(files, m.Overlays[step])
	}

	if m.Project != "" {
		files = append(files, m.Project)
	}

	return files
}

// StepName is the step a team step file declares: its base name.
func StepName(path string) string { return strings.TrimSuffix(filepath.Base(path), ".md") }

func resolve(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}

	return filepath.Join(dir, path)
}

func isFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}
