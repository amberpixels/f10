package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// A Mutant plants one known defect in a copy of the plugin: Find, which must
// occur exactly once in File, becomes Replace. A scenario's checks should
// fail on it, else they do not test the rule it breaks.
type Mutant struct {
	Why     string `json:"why"`
	File    string `json:"file"` // relative to the checkout, inside one of pluginDirs
	Find    string `json:"find"`
	Replace string `json:"replace"`
	Check   string `json:"check"` // the scenario check that should fail on it
}

// mutantsFile sits beside scenario.json, because a mutant names plugin text,
// not anything the scenario sets up.
const mutantsFile = "mutants.json"

// mutantArm is the arm prefix a mutant runs under: mutant:<name>.
const mutantArm = "mutant:"

// pluginDirs are the plugin source a build reads. A copy holds these alone, so
// it never carries .git or ts/node_modules.
var pluginDirs = edition.SourceDirs()

// mutantBuild is the report's plugin for a mutant arm.
const mutantBuild = "mutant build"

var mutantName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func mutantOf(arm string) (string, bool) { return strings.CutPrefix(arm, mutantArm) }

// loadMutants reads a scenario dir's mutants.json, none when it is absent.
func loadMutants(dir string) (map[string]Mutant, error) {
	body, err := os.ReadFile(filepath.Join(dir, mutantsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	var ms map[string]Mutant
	if err := json.Unmarshal(body, &ms); err != nil {
		return nil, fmt.Errorf("%s: %w", mutantsFile, err)
	}

	for _, name := range sortedMutants(ms) {
		if err := ms[name].check(name); err != nil {
			return nil, fmt.Errorf("%s: %w", mutantsFile, err)
		}
	}

	return ms, nil
}

func (m Mutant) check(name string) error {
	switch {
	case !mutantName.MatchString(name):
		return fmt.Errorf("mutant %q: the name must be lower-kebab, since it lands in a file name", name)
	case m.Why == "":
		return fmt.Errorf("mutant %s: no why", name)
	case m.File == "":
		return fmt.Errorf("mutant %s: no file", name)
	case !filepath.IsLocal(m.File):
		return fmt.Errorf("mutant %s: file %q is outside the plugin", name, m.File)
	case !slices.Contains(pluginDirs, strings.SplitN(filepath.ToSlash(m.File), "/", 2)[0]):
		// a run copies only pluginDirs, so any other file would go stale only
		// after the build and the f10 arm had spent
		return fmt.Errorf("mutant %s: file %q is in none of the plugin dirs a run copies (%s)",
			name, m.File, strings.Join(pluginDirs, ", "))
	case m.Find == "":
		return fmt.Errorf("mutant %s: no find", name)
	case m.Find == m.Replace:
		return fmt.Errorf("mutant %s: find and replace are the same, so it changes nothing", name)
	case m.Check == "":
		return fmt.Errorf("mutant %s: no check, the one that should fail on it", name)
	}

	return nil
}

func sortedMutants(ms map[string]Mutant) []string {
	names := make([]string, 0, len(ms))
	for name := range ms {
		names = append(names, name)
	}

	slices.Sort(names)

	return names
}

// applyMutant edits the copy under pluginDir in place. A find that no longer
// occurs exactly once is stale: the rule it targets changed, so the mutant
// would test nothing.
func applyMutant(pluginDir, name string, m Mutant) error {
	path := filepath.Join(pluginDir, m.File)

	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("mutant %s is stale: %s does not exist", name, m.File)
	} else if err != nil {
		return fmt.Errorf("mutant %s: %w", name, err)
	}

	switch n := strings.Count(string(body), m.Find); n {
	case 1:
	case 0:
		return fmt.Errorf("mutant %s is stale: %s no longer contains its text", name, m.File)
	default:
		return fmt.Errorf("mutant %s is stale: %s contains its text %d times", name, m.File, n)
	}

	//nolint:gosec // a file in the run's own plugin copy
	return os.WriteFile(path, []byte(strings.Replace(string(body), m.Find, m.Replace, 1)), 0o644)
}

// copyPlugin copies the plugin source from root into dst.
func copyPlugin(root, dst string) error {
	for _, d := range pluginDirs {
		src := filepath.Join(root, d)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err := os.CopyFS(filepath.Join(dst, d), os.DirFS(src)); err != nil {
			return fmt.Errorf("copying the plugin's %s: %w", d, err)
		}
	}

	return nil
}

// mutantPlugin builds the plugin a mutant arm runs: a copy of root's source
// under tmp with the mutant applied, built as dist/f10 is.
func mutantPlugin(ctx context.Context, root, tmp string, s Scenario) (string, error) {
	name, _ := mutantOf(s.arm)

	m, ok := s.Mutants[name]
	if !ok {
		return "", fmt.Errorf("%s has no mutant %s", s.Name, name)
	}

	src := filepath.Join(tmp, "src")
	if err := copyPlugin(root, src); err != nil {
		return "", err
	}

	if err := applyMutant(src, name, m); err != nil {
		return "", err
	}

	dir := filepath.Join(tmp, "plugin")

	return dir, buildEdition(ctx, s.bin, src, dir)
}

// checkMutants applies every mutant of s to a scratch copy of its file, so a
// stale one is refused before anything is spent.
func checkMutants(root string, s Scenario) error {
	for _, name := range sortedMutants(s.Mutants) {
		m := s.Mutants[name]
		dir, err := os.MkdirTemp("", "f10eval-mutant-")
		if err != nil {
			return err
		}

		// a file missing from root is left for applyMutant to name as stale
		err = stageFile(root, dir, m.File)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			err = applyMutant(dir, name, m)
		}

		_ = os.RemoveAll(dir)

		if err != nil {
			return err
		}
	}

	return nil
}

// stageFile copies root/file to dir/file.
func stageFile(root, dir, file string) error {
	body, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return err
	}

	path := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	//nolint:gosec // file passed Mutant.check, so it stays inside dir
	return os.WriteFile(path, body, 0o600)
}
