package edition

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A Marketplace is the manifest's `marketplace:` block: how a publish names
// the marketplace its users add. Both default to the edition's name.
type Marketplace struct {
	// Name is what users type after @ in /plugin install
	Name string `yaml:"name"`
	// Owner is marketplace.json's owner.name, which Claude Code requires
	Owner string `yaml:"owner"`
}

// MarketplaceFile is the marketplace file under a marketplace's root, where
// Claude Code looks for it.
var MarketplaceFile = filepath.Join(".claude-plugin", "marketplace.json")

var marketplaceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// reservedMarketplaces are the names Claude Code refuses to add, from its
// marketplace reference. Its rule against names that imitate an official one
// is no fixed list, so only these are checked.
var reservedMarketplaces = []string{
	"claude-code-marketplace", "claude-code-plugins", "claude-plugins-official", "anthropic-marketplace",
	"anthropic-plugins", "agent-skills", "anthropic-agent-skills", "life-sciences", "knowledge-work-plugins",
	"claude-for-legal", "claude-for-financial-services", "financial-services-plugins", "first-party-plugins",
	"claude-tag-plugins", "claude-community", "claude-plugins-community", "healthcare",
	"anthropic-plugin-directory", "claude-plugin-directory", "inline", "builtin", "skills-dir", "synced",
	"claude-plugin-test", "constructor", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable",
	"toLocaleString", "toString", "valueOf",
}

// MarketplaceName is the declared marketplace name, else the edition's.
func (m Manifest) MarketplaceName() string {
	if m.Marketplace.Name != "" {
		return m.Marketplace.Name
	}

	return m.Name
}

// MarketplaceOwner is the declared owner, else the edition's name.
func (m Manifest) MarketplaceOwner() string {
	if m.Marketplace.Owner != "" {
		return m.Marketplace.Owner
	}

	return m.Name
}

// CheckMarketplace checks the name a publish would use. ReadManifest checks
// only a declared one, because an edition that is never published may carry
// any name a build takes.
func (m Manifest) CheckMarketplace() error {
	if err := checkMarketplaceName(m.MarketplaceName()); err != nil {
		return fmt.Errorf("%s: the marketplace name: %w; set `marketplace.name` in the manifest", m.Path, err)
	}

	return nil
}

func checkMarketplaceName(name string) error {
	if !marketplaceNameRe.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("%q: use letters, digits, `.`, `_` and `-`, a letter or a digit first, and no `..`", name)
	}

	// Claude Code reads a trailing dot, or a dot for a hyphen, as the same name
	spelled := strings.ReplaceAll(strings.TrimRight(name, "."), ".", "-")
	if slices.Contains(reservedMarketplaces, spelled) || strings.HasPrefix(spelled, "claudeai-") {
		return fmt.Errorf("%q is a name Claude Code reserves", name)
	}

	return nil
}

// A Published is the marketplace file a publish wrote or found.
type Published struct {
	Path    string
	Name    string // the marketplace's name, as the file holds it
	Created bool
}

type marketplaceDoc struct {
	Name  string `json:"name"`
	Owner struct {
		Name string `json:"name"`
	} `json:"owner"`
	Plugins []marketplaceEntry `json:"plugins"`
}

type marketplaceEntry struct {
	Name        string          `json:"name"`
	Source      json.RawMessage `json:"source"`
	Description string          `json:"description,omitempty"`
}

// WriteMarketplace makes root a marketplace that installs the edition built
// at out. It creates the marketplace file, and leaves an existing one as it
// is once that file lists the edition at out: a team may list other plugins
// there by hand, and a rewrite would reorder them.
func WriteMarketplace(root string, m Manifest, out string) (Published, error) {
	rel, err := filepath.Rel(realPath(root), realPath(out))
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return Published{}, fmt.Errorf(
			"the build at %s is not inside the marketplace at %s, and a marketplace installs only what it holds",
			out, root,
		)
	}

	source := "./" + filepath.ToSlash(rel)
	path := filepath.Join(root, MarketplaceFile)

	data, err := os.ReadFile(path)
	if err == nil {
		return checkMarketplace(path, data, m, source)
	}

	if !errors.Is(err, fs.ErrNotExist) {
		return Published{}, err
	}

	raw, err := json.Marshal(source)
	if err != nil {
		return Published{}, err
	}

	doc := marketplaceDoc{Name: m.MarketplaceName()}
	doc.Owner.Name = m.MarketplaceOwner()
	doc.Plugins = []marketplaceEntry{{Name: m.Name, Source: raw, Description: pluginDescription(out)}}

	text, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return Published{}, err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return Published{}, err
	}

	if err := os.WriteFile(path, append(text, '\n'), 0o644); err != nil { //nolint:gosec // a file the repo commits
		return Published{}, err
	}

	return Published{Path: path, Name: doc.Name, Created: true}, nil
}

func checkMarketplace(path string, data []byte, m Manifest, source string) (Published, error) {
	var doc marketplaceDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return Published{}, fmt.Errorf("%s: %w", path, err)
	}

	if m.Marketplace.Name != "" && doc.Name != m.Marketplace.Name {
		return Published{}, fmt.Errorf("%s names the marketplace %q and the manifest %q; make them the same",
			path, doc.Name, m.Marketplace.Name)
	}

	entry := fmt.Sprintf(`{"name": %q, "source": %q}`, m.Name, source)

	for _, p := range doc.Plugins {
		if p.Name != m.Name {
			continue
		}

		var have string
		if err := json.Unmarshal(p.Source, &have); err != nil || filepath.ToSlash(filepath.Clean(have)) !=
			filepath.ToSlash(filepath.Clean(source)) {
			return Published{}, fmt.Errorf("%s: the %s entry's source is %s, and the build is at %s; write %s",
				path, m.Name, p.Source, source, entry)
		}

		return Published{Path: path, Name: doc.Name}, nil
	}

	return Published{}, fmt.Errorf("%s lists no plugin named %s; add %s to its plugins", path, m.Name, entry)
}

// pluginDescription is the built plugin.json's description, "" when it has
// none: users see it in the marketplace's listing.
func pluginDescription(out string) string {
	data, err := os.ReadFile(filepath.Join(out, pluginFile))
	if err != nil {
		return ""
	}

	var v struct {
		Description string `json:"description"`
	}

	_ = json.Unmarshal(data, &v)

	return v.Description
}

// PluginVersion is the first version string in a plugin.json's text, as
// SourceVersion reads it from a file.
func PluginVersion(data []byte) (string, bool) {
	m := versionRe.FindSubmatchIndex(data)
	if m == nil {
		return "", false
	}

	return string(data[m[3]:m[4]]), true
}

var (
	manifestVersionRe = regexp.MustCompile(`(?m)^(version:[ \t]*)("[^"\n]*"|'[^'\n]*'|[^\s#]+)`)
	manifestPinRe     = regexp.MustCompile(`(?m)^f10:.*\n`)
)

// BumpVersion writes version into the manifest at path as text, so the
// file's comments and key order stay, and adds the line under the pin when
// the manifest has none. It fails unless the result reads back as version.
func BumpVersion(path, version string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	var next []byte

	if loc := manifestVersionRe.FindSubmatchIndex(data); loc != nil {
		next = slices.Concat(data[:loc[4]], []byte(version), data[loc[5]:])
	} else if loc := manifestPinRe.FindIndex(data); loc != nil {
		next = slices.Concat(data[:loc[1]], []byte("version: "+version+"\n"), data[loc[1]:])
	} else {
		return fmt.Errorf("%s: no `version:` or `f10:` line to write the version at", path)
	}

	// the manifest the caller named, rewritten in place
	if err := os.WriteFile(path, next, info.Mode().Perm()); err != nil { //nolint:gosec // see above
		return err
	}

	m, err := ReadManifest(path)
	if err == nil && m.Version != version {
		err = fmt.Errorf("%s: version reads as %q after writing %s", path, m.Version, version)
	}

	if err != nil {
		// the manifest is the team's own file, so a bad write never stays
		_ = os.WriteFile(path, data, info.Mode().Perm()) //nolint:gosec // the same file

		return err
	}

	return nil
}

// NextVersion is release current with part (patch, minor or major) raised.
func NextVersion(current, part string) (string, error) {
	v, ok := releaseParts(current)
	if !ok {
		return "", fmt.Errorf("version %q is not X.Y.Z", current)
	}

	switch part {
	case "patch":
		v[2]++
	case "minor":
		v[1], v[2] = v[1]+1, 0
	case "major":
		v[0], v[1], v[2] = v[0]+1, 0, 0
	default:
		return "", fmt.Errorf("bump %q: use patch, minor or major", part)
	}

	return strconv.Itoa(v[0]) + "." + strconv.Itoa(v[1]) + "." + strconv.Itoa(v[2]), nil
}

// realPath is path with its symlinks resolved, or path when it cannot be.
func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}

	return path
}
