package edition

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A skill reads only its own built text, so every step it follows must be
// included in it, and every plugin path it names must be in the build. Check
// holds a build to both, in place of the load tables a run used to read.

// stepName is a step's file name without its extension. A team's own step
// may hold digits and underscores, so every reader of a step name shares it.
const stepName = `[a-z][a-z0-9_-]*`

var (
	stepRefRe  = regexp.MustCompile("`steps/(" + stepName + ")\\.md`")
	boldRe     = regexp.MustCompile(`\*\*(` + stepName + `)\*\*`)
	theStepRe  = regexp.MustCompile(`the \*\*(` + stepName + `)\*\* step`)
	pointRe    = regexp.MustCompile(`^\s*points?\b`)
	rootPathRe = regexp.MustCompile(`\$\{CLAUDE_PLUGIN_ROOT\}/([A-Za-z0-9_./-]+)`)
	sectionRe  = regexp.MustCompile(`^=== (\S+) ===$`)
	// a standalone path, so .f10/instructions/steps/x.md is not a mention
	mentionRe = regexp.MustCompile("(?:^|[\\s`(])((?:steps|conventions|modes)/" + stepName + "\\.md)")
	// hooks.json quotes the root alone, so the path follows an escaped quote
	hookPathRe = regexp.MustCompile(`\$\{CLAUDE_PLUGIN_ROOT\}(?:\\?")?/([A-Za-z0-9_./-]+)`)
)

// SectionLabel is the included file a LabelLine names, false for any other
// line. Readers of built text parse labels here, so the shape has one owner.
func SectionLabel(line string) (string, bool) {
	m := sectionRe.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}

	return m[1], true
}

// Delegations returns the steps a line defers to: a `steps/X.md` mention
// followed by "point" or "points", or preceded by "as ". A plain mention
// ("the local alternative to steps/pr.md") is not one.
func Delegations(line string) []string {
	var refs []string

	for _, m := range stepRefRe.FindAllStringSubmatchIndex(line, -1) {
		before, after := line[:m[0]], line[m[1]:]
		if pointRe.MatchString(after) || strings.HasSuffix(before, "as ") {
			refs = append(refs, line[m[2]:m[3]])
		}
	}

	return refs
}

// BoldSteps returns the step names a line sets in bold, the form a skill
// names a step to follow in ("Follow the **review** step").
func BoldSteps(line string, steps []string) []string {
	var names []string

	for _, m := range boldRe.FindAllStringSubmatch(line, -1) {
		if slices.Contains(steps, m[1]) {
			names = append(names, m[1])
		}
	}

	return names
}

// Check reads a finished build in out against its source's steps.
func Check(src, out string) error {
	steps, err := names(filepath.Join(src, "steps"))
	if err != nil {
		return err
	}

	briefs, err := names(filepath.Join(out, briefsDir))
	if err != nil {
		return err
	}

	var errs []string

	for _, pattern := range builtPatterns {
		found, err := filepath.Glob(filepath.Join(out, pattern))
		if err != nil {
			return err
		}

		for _, f := range found {
			rel, err := filepath.Rel(out, f)
			if err != nil {
				return err
			}

			data, err := os.ReadFile(f)
			if err != nil {
				return err
			}

			// a skill's entry files load on demand, so the skill carries
			// the steps of its SKILL.md and of every entry file together
			carried, err := skillCarried(out, rel)
			if err != nil {
				return err
			}

			sections, err := entrySections(out, rel)
			if err != nil {
				return err
			}

			errs = append(errs, checkFile(filepath.ToSlash(rel), string(data), out, steps, briefs, carried)...)
			errs = append(errs, checkMentions(filepath.ToSlash(rel), string(data), sections)...)
		}
	}

	hookErrs, err := checkHooks(out)
	if err != nil {
		return err
	}

	if errs = append(errs, hookErrs...); len(errs) > 0 {
		return errors.New("the build does not hold together:\n" + strings.Join(errs, "\n"))
	}

	return nil
}

// checkHooks names each hook command that runs a plugin file the build does
// not write. A build renames the files in bin/, and a hook that kept an old
// name would fail on every event with no build error.
func checkHooks(out string) ([]string, error) {
	rel := filepath.ToSlash(hooksFile)

	data, err := os.ReadFile(filepath.Join(out, hooksFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var errs []string

	for i, line := range strings.Split(string(data), "\n") {
		for _, m := range hookPathRe.FindAllStringSubmatch(line, -1) {
			// a path the build checks for, never reads
			if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(m[1]))); err != nil { //nolint:gosec // see above
				errs = append(errs,
					fmt.Sprintf("%s:%d: runs ${CLAUDE_PLUGIN_ROOT}/%s, which the build does not write", rel, i+1, m[1]))
			}
		}
	}

	return errs, nil
}

// checkFile holds one built file to its includes. A brief runs only the
// points its spawner names, so it does not owe the steps its included steps
// follow. It still owes what its own text follows.
func checkFile(rel, text, out string, steps, briefs, carried []string) []string {
	brief := strings.HasPrefix(rel, briefsDir+"/")
	carried = append(carried, CarriedSteps([]byte(text))...)
	has := func(step string) bool { return slices.Contains(carried, step) || slices.Contains(briefs, step) }

	var (
		errs    []string
		section = "" // "" is the file's own text, else the included file's name
	)

	for i, line := range strings.Split(text, "\n") {
		where := fmt.Sprintf("%s:%d", rel, i+1)

		if name, ok := SectionLabel(line); ok {
			section = name

			continue
		}

		var followed []string

		switch {
		case section == "":
			followed = BoldSteps(line, steps)
		case strings.HasPrefix(section, "steps/") && !brief:
			for _, m := range theStepRe.FindAllStringSubmatch(line, -1) {
				if slices.Contains(steps, m[1]) {
					followed = append(followed, m[1])
				}
			}
		}

		for _, s := range followed {
			if !has(s) {
				errs = append(errs, fmt.Sprintf("%s: follows the %s step, which this file does not include", where, s))
			}
		}

		for _, m := range rootPathRe.FindAllStringSubmatch(line, -1) {
			p := strings.TrimRight(m[1], ".")
			// a path the build checks for, never reads
			if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(p))); err != nil { //nolint:gosec // see above
				errs = append(errs,
					fmt.Sprintf("%s: names ${CLAUDE_PLUGIN_ROOT}/%s, which the build does not write", where, p))
			}
		}
	}

	return errs
}

// checkMentions names each steps/, conventions/ or modes/ path a built file
// mentions but carries no section for. Nothing is read from disk at run time,
// so such a mention sends the reader after a file that does not exist. A
// fenced block is skipped: its examples cite repo paths, not sections.
func checkMentions(rel, text string, carried []string) []string {
	carried = append(carried, CarriedSections([]byte(text))...)

	var (
		errs  []string
		fence bool
	)

	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence

			continue
		}

		// a label, the baked overlay's included, opens a section and cites none
		if fence || strings.HasPrefix(line, "=== ") && strings.HasSuffix(line, " ===") {
			continue
		}

		for _, m := range mentionRe.FindAllStringSubmatch(line, -1) {
			if !slices.Contains(carried, m[1]) {
				errs = append(errs, fmt.Sprintf("%s:%d: names %s, which this file does not carry", rel, i+1, m[1]))
			}
		}
	}

	return errs
}

// entrySections is what an entry file is read beside: the sections of its
// skill's SKILL.md. Another entry loads apart from it, so it lends none.
func entrySections(out, rel string) ([]string, error) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 4 || parts[0] != "skills" || parts[2] != EntriesDir {
		return nil, nil
	}

	data, err := os.ReadFile(filepath.Join(out, "skills", parts[1], "SKILL.md"))
	if err != nil {
		return nil, err
	}

	return CarriedSections(data), nil
}

// EntriesDir is the folder of a skill's entry files. They hold the steps a
// skill loads one at a time at run time, as ship's flow entries through
// `flow next`. They are built as SKILL.md is, but never load with it.
const EntriesDir = "entries"

// builtPatterns are the built files the checks read: each skill's SKILL.md
// and entry files, and the briefs.
var builtPatterns = []string{
	filepath.Join("skills", "*", "SKILL.md"),
	filepath.Join("skills", "*", EntriesDir, "*.md"),
	filepath.Join(briefsDir, "*.md"),
}

// skillCarried is every step the skill a built file belongs to carries.
// A brief belongs to no skill, so it gets none.
func skillCarried(out, rel string) ([]string, error) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 3 || parts[0] != "skills" {
		return nil, nil
	}

	return SkillSteps(filepath.Join(out, "skills", parts[1]))
}

// SkillSteps is every step a built skill carries: its SKILL.md's, then its
// entry files', which load on demand but belong to the same skill.
func SkillSteps(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, EntriesDir, "*.md"))
	if err != nil {
		return nil, err
	}

	var carried []string

	for _, f := range append([]string{filepath.Join(dir, "SKILL.md")}, files...) {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}

		for _, s := range CarriedSteps(data) {
			if !slices.Contains(carried, s) {
				carried = append(carried, s)
			}
		}
	}

	return carried, nil
}

// names lists the .md files in dir without their extension. A missing dir
// has none.
func names(dir string) ([]string, error) {
	found, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(found))
	for _, f := range found {
		out = append(out, strings.TrimSuffix(filepath.Base(f), ".md"))
	}

	return out, nil
}

// CheckCommands fails a build whose skills or briefs run a command the
// edition cuts. Only an invocation counts: a code span, or a line of a fenced
// or indented block. A skill's description ("acme board skill") is prose that
// names the product, not the command.
func CheckCommands(out string, e Spec) error {
	if len(e.CutCommands) == 0 {
		return nil
	}

	var errs []string

	for _, pattern := range builtPatterns {
		found, err := filepath.Glob(filepath.Join(out, pattern))
		if err != nil {
			return err
		}

		for _, f := range found {
			rel, err := filepath.Rel(out, f)
			if err != nil {
				return err
			}

			data, err := os.ReadFile(f)
			if err != nil {
				return err
			}

			errs = append(errs, cutCommandRuns(filepath.ToSlash(rel), string(data), e.Name, e.CutCommands)...)
		}
	}

	if len(errs) > 0 {
		return errors.New("the build runs commands the edition cuts:\n" + strings.Join(errs, "\n"))
	}

	return nil
}

var codeSpanRe = regexp.MustCompile("`[^`]+`")

// cutCommandRuns lists each line of text that runs name's cut commands.
func cutCommandRuns(rel, text, name string, cut []string) []string {
	run := regexp.MustCompile(`(?:^|[\s;&|(])` + regexp.QuoteMeta(name) + ` (` +
		strings.Join(quoteAll(cut), "|") + `)(?:\s|$|[;&|)])`)

	var (
		errs  []string
		fence bool
	)

	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			fence = !fence

			continue
		}

		code := []string{}
		if fence || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			code = append(code, line)
		} else {
			for _, span := range codeSpanRe.FindAllString(line, -1) {
				code = append(code, strings.Trim(span, "`"))
			}
		}

		for _, c := range code {
			if m := run.FindStringSubmatch(c); m != nil {
				errs = append(errs, fmt.Sprintf("%s:%d: runs %s %s, which the edition cuts", rel, i+1, name, m[1]))

				break
			}
		}
	}

	return errs
}

func quoteAll(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = regexp.QuoteMeta(s)
	}

	return out
}
