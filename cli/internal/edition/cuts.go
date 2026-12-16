package edition

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// RootEnv names the plugin root the shim runs from, whose marker holds the
// edition's cuts.
const RootEnv = "F10_PLUGIN_ROOT"

// PluginRoot is the plugin root a command runs from: flag, else the shim's
// RootEnv, else the CLAUDE_PLUGIN_ROOT Claude Code sets for hooks and skills.
func PluginRoot(flag string) string {
	return cmp.Or(flag, os.Getenv(RootEnv), os.Getenv("CLAUDE_PLUGIN_ROOT"))
}

// AnyEditionFlag runs a skill or a start past another edition's claim.
const AnyEditionFlag = "--any-edition"

// CutSkillsEnv carries a batch's cut skills into the drive the daemon
// starts, which has no plugin root of its own.
const CutSkillsEnv = "F10_EDITION_CUT_SKILLS"

// CutSkillsHeader carries a caller's cut skills into the daemon beside
// Header, since the daemon reads no plugin root.
const CutSkillsHeader = "F10-Edition-Cut-Skills"

// A Marker is what a build records in its marker file: the edition's name,
// the f10 release it runs on, the skills it keeps and what it cut.
type Marker struct {
	Name string `yaml:"name"`
	// Runtime is the f10 release the shim downloads, which may differ from
	// plugin.json's version once an edition versions itself
	Runtime     string   `yaml:"runtime,omitempty"`
	Skills      []string `yaml:"skills,omitempty"`
	CutSkills   []string `yaml:"cut_skills,omitempty"`
	CutCommands []string `yaml:"cut_commands,omitempty"`
	// Baked says the build wrote an instructions layer, so a runtime can tell
	// an edition that bakes nothing from one whose plugin directory is gone
	Baked bool `yaml:"baked,omitempty"`
	// Commands is the digest of the command reference the build inlined
	// (ReferenceDigest), so doctor can tell a plugin built by another build
	// of the binary than the one running it
	Commands string `yaml:"commands,omitempty"`
}

// ReferenceDigest names a command reference by its text, the first line
// left out, since that line carries the version and a dev build has none.
func ReferenceDigest(ref []byte) string {
	if _, rest, ok := bytes.Cut(ref, []byte("\n")); ok {
		ref = rest
	}

	if len(bytes.TrimSpace(ref)) == 0 {
		return ""
	}

	sum := sha256.Sum256(ref)

	return hex.EncodeToString(sum[:8])
}

// ReadMarker reads root's marker file. A marker written before cuts holds
// the name alone, which reads as nothing cut.
func ReadMarker(root string) (Marker, error) {
	// the plugin root the shim exported, or the one an earlier run recorded
	data, err := os.ReadFile(filepath.Join(root, markerFile)) //nolint:gosec // see above
	if err != nil {
		return Marker{}, err
	}

	text := strings.TrimSpace(string(data))
	if !strings.Contains(text, ":") {
		return Marker{Name: text}, nil
	}

	var m Marker
	if err := yaml.Unmarshal(data, &m); err != nil {
		return Marker{}, fmt.Errorf("%s: %w", filepath.Join(root, markerFile), err)
	}

	return m, nil
}

func (m Marker) encode() ([]byte, error) { return yaml.Marshal(m) }

// Load is the edition name names, with the cuts root's marker records. A
// root that names another edition is ignored, because a root inherited
// from another edition's process must never lend it its cuts. With no root
// or no marker, the cut skills come from CutSkillsEnv, else none.
func Load(name, root, cutSkillsEnv string) (Edition, error) {
	e, err := Parse(name)
	if err != nil {
		return Edition{}, err
	}

	if root != "" {
		m, err := ReadMarker(root)

		switch {
		case err == nil && m.Name == e.Name():
			return e.WithCuts(m.CutSkills, m.CutCommands), nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return Edition{}, err
		}
	}

	return e.WithCuts(SplitList(cutSkillsEnv), nil), nil
}

// WithCuts is e cutting skills and commands, in place of what it cut.
func (e Edition) WithCuts(skills, commands []string) Edition {
	e.cutSkills, e.cutCommands = joinList(skills), joinList(commands)

	return e
}

// CutSkills are the skills e's plugin leaves out, sorted.
func (e Edition) CutSkills() []string { return SplitList(e.cutSkills) }

// CutCommands are the top-level commands e's runtime refuses, sorted.
func (e Edition) CutCommands() []string { return SplitList(e.cutCommands) }

// CutsSkill reports whether e's plugin leaves skill out.
func (e Edition) CutsSkill(skill string) bool { return slices.Contains(e.CutSkills(), skill) }

// CutsCommand reports whether e's runtime refuses the top-level command.
func (e Edition) CutsCommand(name string) bool { return slices.Contains(e.CutCommands(), name) }

// SplitList reads a comma list, blanks dropped.
func SplitList(s string) []string {
	var out []string

	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}

	return out
}

// joinList keeps a list as a sorted comma string, so an Edition stays
// comparable with ==.
func joinList(list []string) string {
	l := slices.Clone(list)
	slices.Sort(l)

	return strings.Join(slices.Compact(l), ",")
}
