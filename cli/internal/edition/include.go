package edition

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// CommandsInclude names the command reference in an include fence. It is
// the text `f10 help --agent` prints, which Edition.Commands carries.
const CommandsInclude = "commands"

// includeDirs are the source directories an include fence may name a file in.
var includeDirs = []string{"conventions", "modes", "steps"}

// includer expands the include fences of one output file: a skill or a brief.
type includer struct {
	src  string
	e    Spec
	seen []string // the names this output already carries
}

// include returns what one name of an include fence puts in its place. That
// is a label line naming the source, then the file's text. A step also ends
// with a pointer to its overlay in the facts block.
func (in *includer) include(at, name string) ([]byte, error) {
	if slices.Contains(in.seen, name) {
		return nil, fmt.Errorf("%s: %s is included twice", at, name)
	}

	in.seen = append(in.seen, name)

	var b bytes.Buffer

	if len(in.seen) == 1 {
		b.WriteString("\n" + LabelNote + "\n")
	}

	if name == CommandsInclude {
		if len(in.e.Commands) == 0 {
			return nil, fmt.Errorf("%s: includes %s, but the build was given no command reference", at, name)
		}

		b.WriteString(LabelLine(CommandsInclude))
		b.Write(in.e.Commands)
		ensureNewline(&b)

		return b.Bytes(), nil
	}

	dir, _, ok := strings.Cut(name, "/")
	if !ok || !slices.Contains(includeDirs, dir) || filepath.Ext(name) != ".md" || strings.Contains(name, "..") {
		return nil, fmt.Errorf("%s: cannot include %q: name a .md file under %s, or %s",
			at, name, strings.Join(includeDirs, "/, ")+"/", CommandsInclude)
	}

	// name is checked above to sit under one of includeDirs, with no ".."
	raw, err := os.ReadFile(filepath.Join(in.src, filepath.FromSlash(name))) //nolint:gosec // see above
	if err != nil {
		return nil, fmt.Errorf("%s: include %s: %w", at, name, err)
	}

	text, err := applyFences(name, raw, in.e, nil)
	if err != nil {
		return nil, err
	}

	b.WriteString(LabelLine(name))
	b.Write(text)
	ensureNewline(&b)

	if step, ok := strings.CutPrefix(name, "steps/"); ok {
		step = strings.TrimSuffix(step, ".md")

		raw, baked := in.e.Overlays[step]
		if !baked {
			b.WriteString(OverlayPointer(step))

			return b.Bytes(), nil
		}

		overlay, err := applyFences("overlays."+step, raw, in.e, nil)
		if err != nil {
			return nil, err
		}

		b.WriteString(BakedOverlayLabel(step, in.e.Name))
		b.Write(overlay)
		ensureNewline(&b)
		b.WriteString(BakedOverlayPointer(step, in.e.Name))
	}

	return b.Bytes(), nil
}

// LabelNote goes once before an output's first label line, so the reader
// does not go looking on disk for a path a label names.
const LabelNote = "Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk."

// LabelLine opens an included file. It keeps a mention such as
// `steps/debug.md` pointing at a section the reader can find. The facts
// preamble reads the steps a skill carries from these lines.
func LabelLine(name string) string { return "\n=== " + name + " ===\n\n" }

// BakedOverlayLabel opens an overlay the edition bakes in after its step. It
// holds spaces on purpose: neither labelRe nor Check's sectionRe matches it,
// so the overlay stays part of the step's section.
func BakedOverlayLabel(step, name string) string {
	return "\n=== overlay: steps/" + step + ".md (" + name + " edition) ===\n\n"
}

// BakedOverlayPointer closes a step that carries a baked overlay. A repo's
// own overlay may add to both, and the edition's stands where they differ,
// because what an edition shares is not a repo's to override.
func BakedOverlayPointer(step, name string) string {
	return "\nOverlay: a `--- overlay: " + step + ".md ---` section, printed apart from this text, adds to this step " +
		"and to the " + name + " edition's overlay above. Where it differs from the step, it wins. " +
		"Where it differs from the edition's overlay, the edition's stands: say so in the report, and never pick the repo's.\n"
}

// OverlayPointer closes an included step. The overlays print apart from it,
// in the facts block or beside a unit `flow next` prints, so each step names
// the section that extends it.
func OverlayPointer(step string) string {
	return "\nOverlay: a `--- overlay: " + step + ".md ---` section, printed apart from this text, extends this step " +
		"and wins where the two differ.\n"
}

var labelRe = regexp.MustCompile(`(?m)^=== steps/(` + stepName + `)\.md ===$`)

// CarriedSections lists every file a built text carries, by its label.
func CarriedSections(text []byte) []string {
	var out []string

	for line := range strings.SplitSeq(string(text), "\n") {
		if name, ok := SectionLabel(line); ok {
			out = append(out, name)
		}
	}

	return out
}

// CarriedSteps lists the steps a built skill or brief carries, in order.
func CarriedSteps(text []byte) []string {
	var out []string
	for _, m := range labelRe.FindAllSubmatch(text, -1) {
		out = append(out, string(m[1]))
	}

	return out
}

func ensureNewline(b *bytes.Buffer) {
	if b.Len() > 0 && b.Bytes()[b.Len()-1] != '\n' {
		b.WriteByte('\n')
	}
}

// renderExpanded renders a skill or a brief: fences, includes, then the name.
func renderExpanded(src, rel string, text []byte, e Spec) ([]byte, error) {
	in := &includer{src: src, e: e}

	out, err := applyFences(rel, text, e, in)
	if err != nil {
		return nil, err
	}

	return RenameWord(out, e.Name), nil
}

var errNoInclude = errors.New("an include fence works only in a skill or a subagent brief")
