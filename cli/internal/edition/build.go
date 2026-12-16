package edition

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

// The plugin's parts under the source root. Skills are listed apart, because
// only the kept ones are written. Steps, conventions and modes are not
// written at all: the skills and briefs that include them carry their text.
var (
	briefsDir  = "subagents"
	copiedDirs = []string{"bin"}
	hooksFile  = filepath.Join("hooks", "hooks.json")
	pluginFile = filepath.Join(".claude-plugin", "plugin.json")
	// markerFile marks a directory as a build, so a rebuild may replace it
	// whole. Any other non-empty directory is refused. It records the
	// edition's cuts, which the runtime reads (Load).
	markerFile = ".edition"
	// instructionsDir holds the project.md an edition bakes in. It is an
	// output only: the source has no such directory.
	instructionsDir = "instructions"
	readTopDirs     = []string{
		"skills",
		"subagents",
		"steps",
		"conventions",
		"modes",
		"bin",
		"hooks",
		".claude-plugin",
		docsDir,
	}
	// docsDir holds the reference pages. A build carries only the ones its
	// prose cites, since the installed plugin has no other copy of them.
	docsDir = "docs"
)

// docCitation is a reference page as built prose names it: docs/<file>.md.
var docCitation = regexp.MustCompile(`\bdocs/([a-z0-9][a-z0-9-]*\.md)\b`)

// versionRe is a "version" string in plugin.json. The first one is the
// top-level one, as the shim reads it, since the author object has none.
var versionRe = regexp.MustCompile(`("version"\s*:\s*")[^"]*(")`)

// Summary is what one build wrote.
type Summary struct {
	Out      string
	Edition  Spec
	Rendered int
	Copied   int
	Cut      []string // skills the source has and the edition left out
}

// SourceDirs are the top-level dirs of the plugin source a build reads, so a
// copy that holds these alone builds the same plugin.
func SourceDirs() []string { return slices.Clone(readTopDirs) }

// Build writes the edition's plugin into out, replacing a previous build
// there whole. A failed build leaves the previous one as it was.
func Build(src, out string, e Spec) (Summary, error) {
	src, out, err := checkOut(src, out)
	if err != nil {
		return Summary{}, err
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
		return Summary{}, err
	}

	tmp, err := os.MkdirTemp(filepath.Dir(out), "."+filepath.Base(out)+".build-")
	if err != nil {
		return Summary{}, err
	}

	defer os.RemoveAll(tmp)

	sum := Summary{Out: out, Edition: e}

	for _, s := range e.known {
		if !e.Keeps(s) {
			sum.Cut = append(sum.Cut, s)

			continue
		}

		if err := writeTree(src, tmp, filepath.Join("skills", s), e, modeExpand, &sum); err != nil {
			return Summary{}, err
		}
	}

	if err := writeTree(src, tmp, briefsDir, e, modeExpand, &sum); err != nil {
		return Summary{}, err
	}

	for _, d := range copiedDirs {
		if err := writeTree(src, tmp, d, e, modeCopy, &sum); err != nil {
			return Summary{}, err
		}
	}

	if err := renameBin(tmp, e); err != nil {
		return Summary{}, err
	}

	if err := writeCitedDocs(src, tmp, e, &sum); err != nil {
		return Summary{}, err
	}

	if err := writeJSON(src, tmp, hooksFile, e, &sum, nil); err != nil {
		return Summary{}, err
	}

	if err := writeJSON(src, tmp, pluginFile, e, &sum, func(v map[string]any) error {
		if v["name"] != e.Name {
			return fmt.Errorf("%s: name renders as %v, want %q", pluginFile, v["name"], e.Name)
		}

		if e.PluginVersion != "" && v["version"] != e.PluginVersion {
			return fmt.Errorf("%s: version renders as %v, want %q", pluginFile, v["version"], e.PluginVersion)
		}

		return nil
	}); err != nil {
		return Summary{}, err
	}

	if err := checkOverlays(src, tmp, e); err != nil {
		return Summary{}, err
	}

	if e.Project != nil {
		if err := writeFile(filepath.Join(tmp, instructionsDir, "project.md"), e.Project, 0o644); err != nil {
			return Summary{}, err
		}

		sum.Copied++
	}

	if err := Check(src, tmp); err != nil {
		return Summary{}, err
	}

	if err := CheckCommands(tmp, e); err != nil {
		return Summary{}, err
	}

	if err := CheckSizes(tmp, e); err != nil {
		return Summary{}, err
	}

	marker, err := Marker{
		Name:        e.Name,
		Runtime:     e.Runtime,
		Skills:      e.Skills,
		CutSkills:   sum.Cut,
		CutCommands: e.CutCommands,
		Baked:       e.Project != nil,
		Commands:    ReferenceDigest(e.Commands),
	}.encode()
	if err != nil {
		return Summary{}, err
	}

	if err := os.WriteFile(filepath.Join(tmp, markerFile), marker, 0o600); err != nil {
		return Summary{}, err
	}

	if err := swap(tmp, out); err != nil {
		return Summary{}, err
	}

	return sum, nil
}

// writeCitedDocs copies each reference page the built prose cites into the
// build, so a citation leads to a file the installed plugin holds. A cited
// page the source lacks fails the build, naming who cites it.
func writeCitedDocs(src, built string, e Spec, sum *Summary) error {
	cited := map[string]string{} // the page, to the first built file citing it

	var pending []string

	err := filepath.WalkDir(built, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		data, err := os.ReadFile(path) //nolint:gosec // the build this process just wrote, read to find its citations
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(built, path)
		if err != nil {
			return err
		}

		for _, m := range docCitation.FindAllSubmatch(data, -1) {
			if _, seen := cited[string(m[1])]; !seen {
				cited[string(m[1])] = filepath.ToSlash(rel)
				pending = append(pending, string(m[1]))
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	var missing []string

	// One level only: a carried page's own citations are for a reader of the
	// repository, and following them would carry most of docs/.
	slices.Sort(pending)

	for _, name := range pending {
		data, err := os.ReadFile(filepath.Join(src, docsDir, name))
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(
				missing,
				fmt.Sprintf("  %s cites %s/%s, which the source does not hold", cited[name], docsDir, name),
			)

			continue
		}

		if err != nil {
			return err
		}

		// a page names the edition as the prose that cites it does
		data = RenameWord(data, e.Name)
		if err := writeFile(filepath.Join(built, docsDir, name), data, 0o644); err != nil {
			return err
		}

		sum.Copied++
	}

	if len(missing) > 0 {
		return errors.New("the build cites reference pages it cannot carry:\n" + strings.Join(missing, "\n"))
	}

	return nil
}

// checkOverlays refuses an overlay for a step the source lacks, and one no
// built file carries, since nothing would ever show it.
func checkOverlays(src, built string, e Spec) error {
	if len(e.Overlays) == 0 {
		return nil
	}

	carried := map[string]bool{}

	err := filepath.WalkDir(built, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return err
		}

		data, err := os.ReadFile(path) //nolint:gosec // a file this build just wrote
		if err != nil {
			return err
		}

		for _, step := range CarriedSteps(data) {
			carried[step] = true
		}

		return nil
	})
	if err != nil {
		return err
	}

	var bad []string

	for _, step := range slices.Sorted(maps.Keys(e.Overlays)) {
		switch {
		case !fsx.IsFile(filepath.Join(src, "steps", step+".md")):
			bad = append(bad, fmt.Sprintf("overlays.%s: the edition has no step named %s", step, step))
		case !carried[step]:
			bad = append(
				bad,
				fmt.Sprintf("overlays.%s: no skill, brief or ship entry the edition keeps carries %s", step, step),
			)
		}
	}

	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "\n"))
	}

	return nil
}

// BinName is what a build of edition name calls the source's bin/ file. The
// shim f10 and each f10-<x> script carry the edition's name instead. Every
// plugin's bin/ is on the session's PATH, so a shared name would be answered
// by whichever plugin comes first.
func BinName(file, name string) string {
	if rest, ok := strings.CutPrefix(file, DefaultName); ok && (rest == "" || rest[0] == '-') {
		return name + rest
	}

	return file
}

// LauncherPath is the shim in a build of a custom edition, which its skills
// type by the edition's name. It is "" for the default edition.
func LauncherPath(root, name string) string {
	if name == DefaultName {
		return ""
	}

	return filepath.Join(root, "bin", name)
}

// renameBin gives each bin/ file of a custom edition's build its BinName.
func renameBin(tmp string, e Spec) error {
	if e.Name == DefaultName {
		return nil
	}

	dir := filepath.Join(tmp, "bin")

	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	for _, entry := range entries {
		to := BinName(entry.Name(), e.Name)
		if to == entry.Name() {
			continue
		}

		if _, err := os.Lstat(filepath.Join(dir, to)); err == nil {
			return fmt.Errorf("edition name %q: the plugin's bin/ already holds a file named %s", e.Name, to)
		}

		if err := os.Rename(filepath.Join(dir, entry.Name()), filepath.Join(dir, to)); err != nil {
			return err
		}
	}

	return nil
}

// checkOut refuses an out that would hold the source, sit inside a part the
// build reads, or replace a directory that is not a previous build. Paths are
// compared by file identity too, so a symlink or a case-insensitive
// filesystem cannot slip the source past the string checks.
func checkOut(src, out string) (string, string, error) {
	src, err := filepath.Abs(src)
	if err != nil {
		return "", "", err
	}

	out, err = filepath.Abs(out)
	if err != nil {
		return "", "", err
	}

	if within(src, out) || sameAsAncestor(out, src) {
		return "", "", fmt.Errorf("out %s holds the source %s; pick a directory outside it or under it", out, src)
	}

	for _, d := range readTopDirs {
		if dir := filepath.Join(src, d); within(out, dir) || sameAsAncestor(dir, out) {
			return "", "", fmt.Errorf("out %s is inside the source's %s/, which the build reads", out, d)
		}
	}

	entries, err := os.ReadDir(out)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}

	if len(entries) > 0 {
		if _, err := os.Stat(filepath.Join(out, markerFile)); err != nil {
			return "", "", fmt.Errorf(
				"out %s is not empty and holds no %s, so it is not a previous build; not replacing it",
				out,
				markerFile,
			)
		}
	}

	return src, out, nil
}

// within reports whether path is dir or lies under it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// sameAsAncestor reports whether target is the same directory as path or one
// of the existing directories above it.
func sameAsAncestor(target, path string) bool {
	t, err := os.Stat(target)
	if err != nil {
		return false
	}

	for p := path; ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(t, info) {
			return true
		}

		if filepath.Dir(p) == p {
			return false
		}
	}
}

type treeMode int

const (
	modeCopy   treeMode = iota // every file as it is
	modeExpand                 // markdown rendered, its include fences expanded
)

// writeTree writes src/dir into dst/dir, rendering markdown under modeExpand
// and copying every other file as it is, mode bits kept. A missing dir
// writes nothing.
func writeTree(src, dst, dir string, e Spec, mode treeMode, sum *Summary) error {
	if _, err := os.Stat(filepath.Join(src, dir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return filepath.WalkDir(filepath.Join(src, dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		data, err := os.ReadFile(path) //nolint:gosec // the plugin source the caller named, read to be copied
		if err != nil {
			return err
		}

		if mode == modeExpand && filepath.Ext(path) == ".md" {
			if data, err = renderExpanded(src, filepath.ToSlash(rel), data, e); err != nil {
				return err
			}

			sum.Rendered++
		} else {
			sum.Copied++
		}

		return writeFile(filepath.Join(dst, rel), data, info.Mode().Perm())
	})
}

// writeJSON renders a JSON file as text, then parses it, so a render that
// breaks it fails the build. check sees the parsed object.
func writeJSON(src, dst, rel string, e Spec, sum *Summary, check func(map[string]any) error) error {
	data, err := os.ReadFile(filepath.Join(src, rel))
	if err != nil {
		return err
	}

	if data, err = Render(rel, data, e); err != nil {
		return err
	}

	if rel == pluginFile && e.PluginVersion != "" {
		data = setVersion(data, e.PluginVersion)
	}

	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("%s does not parse once rendered: %w", rel, err)
	}

	if check != nil {
		if err := check(v); err != nil {
			return err
		}
	}

	sum.Rendered++

	return writeFile(filepath.Join(dst, rel), data, 0o644)
}

// setVersion rewrites the first version string as text, so the file keeps
// its key order and indentation (see writeJSON).
func setVersion(data []byte, version string) []byte {
	m := versionRe.FindSubmatchIndex(data)
	if m == nil {
		return data
	}

	return slices.Concat(data[:m[3]], []byte(version), data[m[4]:])
}

func writeFile(path string, data []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	// under the build's own temporary directory, with the source file's mode
	return os.WriteFile(path, data, perm) //nolint:gosec // see above
}

// swap moves the finished build into out, then drops the previous one.
func swap(tmp, out string) error {
	old := tmp + ".old"

	if err := os.Rename(out, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.Rename(tmp, out); err != nil {
		_ = os.Rename(old, out)
		return err
	}

	return os.RemoveAll(old)
}
