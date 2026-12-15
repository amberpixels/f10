package edition

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// DefaultName is the name the source is written in.
const DefaultName = "f10"

// A Spec is what a build renders: an edition's name and the skills it keeps.
type Spec struct {
	Name   string
	Skills []string // kept, sorted
	// Commands is the command reference an include of `commands` puts in a
	// skill: what `f10 help --agent` prints. The build fails on such an
	// include when it is empty.
	Commands []byte
	// CutCommands are the top-level CLI commands the edition's runtime
	// refuses, sorted (see the function CutCommands)
	CutCommands []string
	// Runtime is the f10 release the built plugin runs on, which the marker
	// records for the shim. Empty records none.
	Runtime string
	// PluginVersion replaces plugin.json's version when set, so an edition
	// can version its prose apart from the runtime
	PluginVersion string
	// Overlays maps a step to the overlay the edition's repos share, written
	// after that step wherever a skill, a brief or a ship entry carries it
	Overlays map[string][]byte
	// Project is the project.md the built plugin carries as its own layer,
	// under every repo's. Nil carries none.
	Project []byte
	// BakesDefaultFlow says the baked facts declare flows.default, so no
	// repo of the edition falls back to the built-in flow
	BakesDefaultFlow bool

	known []string // every skill the source has, for checking fence conditions
}

// New checks name and skills against the source's skills. Nil skills keeps
// every one.
func New(src, name string, skills []string) (Spec, error) {
	// the runtime's rule, so no build makes a name the binary then refuses
	if !shape.MatchString(name) {
		return Spec{}, fmt.Errorf(
			"edition name %q: use up to 32 lowercase letters, digits and hyphens, starting with a letter, "+
				"because it becomes the plugin name and the skill prefix",
			name,
		)
	}

	known, err := SourceSkills(src)
	if err != nil {
		return Spec{}, err
	}

	if skills == nil {
		skills = known
	}

	kept := slices.Clone(skills)
	slices.Sort(kept)
	kept = slices.Compact(kept)

	for _, s := range kept {
		if !slices.Contains(known, s) {
			return Spec{}, fmt.Errorf("unknown skill %q; the source has: %s", s, strings.Join(known, ", "))
		}
	}

	return Spec{Name: name, Skills: kept, known: known}, nil
}

// CutCommands is every command in cuttable that keep leaves out, sorted.
// Nil keep keeps them all. core is kept whatever keep says, because the
// plugin's own scripts and the other commands run it, so keep need not name
// it.
func CutCommands(keep, cuttable, core []string) ([]string, error) {
	if keep == nil {
		return nil, nil
	}

	for _, c := range keep {
		if !slices.Contains(cuttable, c) && !slices.Contains(core, c) {
			return nil, fmt.Errorf("unknown command %q; an edition may cut: %s", c, strings.Join(cuttable, ", "))
		}
	}

	var cut []string

	for _, c := range cuttable {
		if !slices.Contains(keep, c) && !slices.Contains(core, c) {
			cut = append(cut, c)
		}
	}

	slices.Sort(cut)

	return cut, nil
}

// Cut is the skills the source has and the edition leaves out, sorted.
func (e Spec) Cut() []string {
	var out []string

	for _, s := range e.known {
		if !e.Keeps(s) {
			out = append(out, s)
		}
	}

	return out
}

// DefaultSpec is the f10 edition with every skill.
func DefaultSpec(src string) (Spec, error) { return New(src, DefaultName, nil) }

// SourceSkills lists the skill directories under src/skills, sorted.
func SourceSkills(src string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(src, "skills"))
	if err != nil {
		return nil, fmt.Errorf("read the source's skills: %w", err)
	}

	var out []string

	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}

	return out, nil
}

// Keeps reports whether the edition keeps skill.
func (e Spec) Keeps(skill string) bool {
	_, ok := slices.BinarySearch(e.Skills, skill)
	return ok
}

// Render applies the fences, then the name rule. path appears only in errors.
// An include fence fails here: only a skill or a brief expands one.
func Render(path string, text []byte, e Spec) ([]byte, error) {
	kept, err := applyFences(path, text, e, nil)
	if err != nil {
		return nil, err
	}

	return RenameWord(kept, e.Name), nil
}

// RenameWord rewrites the reserved word to name where it names the edition.
// Inside an identifier such as `.f10/` or `~/.claude/f10` it stays.
// `/f10:` is the skill prefix, so it is rewritten despite its slash. So is a
// file of the plugin's bin/, which a build names after its edition: the shim
// as `bin/f10`, and a script such as `f10-state.sh`.
func RenameWord(text []byte, name string) []byte {
	if name == DefaultName {
		return text
	}

	word := []byte(DefaultName)

	var b bytes.Buffer

	b.Grow(len(text))

	for rest, at := text, 0; ; {
		i := bytes.Index(rest, word)
		if i < 0 {
			b.Write(rest)
			return b.Bytes()
		}

		start, end := at+i, at+i+len(word)

		b.Write(rest[:i])

		if isName(text, start, end) {
			b.WriteString(name)
		} else {
			b.Write(word)
		}

		rest, at = text[end:], end
	}
}

// isName reports whether text[start:end] names the edition, judged by the
// bytes on either side.
func isName(text []byte, start, end int) bool {
	var prev, next, after byte
	if start > 0 {
		prev = text[start-1]
	}

	if end < len(text) {
		next = text[end]
	}

	if end+1 < len(text) {
		after = text[end+1]
	}

	if prev == '/' && next == ':' {
		return true
	}

	if isBinScript(text, end) {
		return !isWordByte(prev) && strings.IndexByte(".-_", prev) < 0
	}

	if isPluginBin(text, start) {
		return !isWordByte(next) && strings.IndexByte("-_/@", next) < 0 && (next != '.' || !isWordByte(after))
	}

	if isWordByte(prev) || strings.IndexByte("./-_", prev) >= 0 {
		return false
	}

	if isWordByte(next) || strings.IndexByte("-_/@", next) >= 0 {
		return false
	}

	// `f10.FT-1` or `f10.md` is an identifier, but a sentence's full stop is not
	return next != '.' || !isWordByte(after)
}

// binScriptRe is the rest of a bin/ script's name after the reserved word.
var binScriptRe = regexp.MustCompile(`^-[a-z0-9-]+\.sh\b`)

// isBinScript reports whether the word ending at end opens a bin/ script's
// name, such as `f10-state.sh`.
func isBinScript(text []byte, end int) bool { return binScriptRe.Match(text[end:]) }

// isPluginBin reports whether the word at start is the shim in the plugin's
// own bin/: `bin/f10` bare, or after the plugin root. Any other directory's
// bin/, such as `~/.local/bin/f10`, holds the release binary under f10's name.
func isPluginBin(text []byte, start int) bool {
	before, ok := bytes.CutSuffix(text[:start], []byte("bin/"))
	if !ok {
		return false
	}

	if before, ok = bytes.CutSuffix(before, []byte("/")); !ok {
		return len(before) == 0 || !isWordByte(before[len(before)-1]) && before[len(before)-1] != '.'
	}

	before = bytes.TrimSuffix(bytes.TrimSuffix(before, []byte(`"`)), []byte(`\`))

	return bytes.HasSuffix(before, []byte("${CLAUDE_PLUGIN_ROOT}"))
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

var (
	fenceStart = []byte("<!-- edition:")
	fenceRe    = regexp.MustCompile(`^\s*<!-- edition:\s*(.*?)\s*-->\s*$`)
)

type frame struct {
	line    int
	keep    bool // this branch's body is kept
	parent  bool // the enclosing frames all keep
	hasElse bool
}

// applyFences keeps or drops the lines between edition fences and drops the
// fence lines themselves. A kept include fence becomes what in returns, and
// fails with a nil in.
func applyFences(path string, text []byte, e Spec, in *includer) ([]byte, error) {
	if !bytes.Contains(text, fenceStart) {
		return text, nil
	}

	var (
		b     bytes.Buffer
		stack []frame
	)

	keeping := func() bool { return len(stack) == 0 || stack[len(stack)-1].keep && stack[len(stack)-1].parent }

	lines := bytes.SplitAfter(text, []byte("\n"))

	for i, line := range lines {
		n := i + 1

		if !bytes.HasPrefix(bytes.TrimLeft(line, " \t"), fenceStart) {
			if bytes.Contains(line, fenceStart) {
				return nil, fmt.Errorf("%s:%d: an edition fence must be alone on its line", path, n)
			}

			if keeping() {
				b.Write(line)
			}

			continue
		}

		m := fenceRe.FindSubmatch(bytes.TrimRight(line, "\r\n"))
		if m == nil {
			return nil, fmt.Errorf(
				"%s:%d: malformed edition fence: want <!-- edition: if|if not|else|end|include ... -->",
				path,
				n,
			)
		}

		words := strings.Fields(string(m[1]))

		switch {
		case len(words) == 1 && words[0] == "end":
			if len(stack) == 0 {
				return nil, fmt.Errorf("%s:%d: edition end with no open if", path, n)
			}

			stack = stack[:len(stack)-1]
		case len(words) == 1 && words[0] == "else":
			if len(stack) == 0 {
				return nil, fmt.Errorf("%s:%d: edition else with no open if", path, n)
			}

			top := &stack[len(stack)-1]
			if top.hasElse {
				return nil, fmt.Errorf("%s:%d: a second edition else for the if at line %d", path, n, top.line)
			}

			top.keep, top.hasElse = !top.keep, true
		case len(words) >= 2 && words[0] == "include":
			if in == nil {
				return nil, fmt.Errorf("%s:%d: %w", path, n, errNoInclude)
			}

			if !keeping() {
				continue
			}

			for _, name := range words[1:] {
				text, err := in.include(fmt.Sprintf("%s:%d", path, n), name)
				if err != nil {
					return nil, err
				}

				b.Write(text)
			}
		case len(words) >= 2 && words[0] == "if":
			skills, negate := words[1:], false
			if skills[0] == "not" {
				skills, negate = skills[1:], true
			}

			if len(skills) == 0 || negate && len(skills) != 1 {
				return nil, fmt.Errorf("%s:%d: edition if names one or more skills, if not names exactly one", path, n)
			}

			keep := true

			for _, s := range skills {
				if !slices.Contains(e.known, s) {
					return nil, fmt.Errorf("%s:%d: edition fence names unknown skill %q", path, n, s)
				}

				keep = keep && e.Keeps(s)
			}

			stack = append(stack, frame{line: n, keep: keep != negate, parent: keeping()})
		default:
			return nil, fmt.Errorf(
				"%s:%d: malformed edition fence %q: want if <skill>, if not <skill>, else, end or include <file>",
				path, n, string(m[1]))
		}
	}

	if len(stack) > 0 {
		return nil, fmt.Errorf("%s:%d: edition if never ended", path, stack[len(stack)-1].line)
	}

	return b.Bytes(), nil
}
