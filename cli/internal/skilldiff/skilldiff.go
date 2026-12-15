// Package skilldiff splits what a skill loads into sections keyed by the
// source file each came from. A built skill and a release's run-time text
// then compare file by file. It does no I/O.
package skilldiff

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// The sections that come from no source file. They differ between a release
// and a build by design, so the summary leaves them out of its changed list.
const (
	Wrapper     = "preamble-wrapper.txt"
	ProjectLoad = "project-load.txt"
	Commands    = "commands.txt"
	Task        = "task.txt"
)

// Expected reports whether a section differs between the two sides by design.
func Expected(name string) bool { return name == Wrapper || name == ProjectLoad || name == Task }

// Sections maps a section's name (a source path such as steps/plan.md) to
// its text, trimmed of blank lines at either end.
type Sections map[string]string

// Words is the whitespace-separated word count over every section, the way
// the preamble's own record counts what it handed the model.
func (s Sections) Words() int {
	n := 0
	for _, t := range s {
		n += len(strings.Fields(t))
	}

	return n
}

func (s Sections) add(name, text string) {
	text = strings.Trim(text, "\n")

	prev, ok := s[name]

	switch {
	case !ok, prev == "":
		s[name] = text
	case text != "":
		s[name] = prev + "\n" + text
	}
}

// SplitBuilt splits a built skill or brief on its label lines. The text
// before the first label is the file's own text, named preface. A step's
// overlay pointer is dropped, because only the build writes it.
func SplitBuilt(preface, text string) Sections {
	out := Sections{}
	name := preface

	var cur strings.Builder

	flush := func() {
		body := cur.String()
		if step, ok := strings.CutPrefix(name, "steps/"); ok {
			body = strings.Replace(body, edition.OverlayPointer(strings.TrimSuffix(step, ".md")), "\n", 1)
		}

		out.add(rename(name), body)
		cur.Reset()
	}

	for line := range strings.SplitAfterSeq(text, "\n") {
		if label, ok := edition.SectionLabel(strings.TrimRight(line, "\n")); ok {
			flush()

			name = label

			continue
		}

		cur.WriteString(line)
	}

	flush()

	return out
}

// HasLabels says whether text is a built file, which carries the build's
// label lines; a release from before the build carries none.
func HasLabels(text string) bool {
	for line := range strings.Lines(text) {
		if _, ok := edition.SectionLabel(strings.TrimRight(line, "\n")); ok {
			return true
		}
	}

	return false
}

// rename maps the build's label for f10 help --agent to the name the old
// preamble's command reference gets, so the two line up.
func rename(label string) string {
	if label == "commands" {
		return Commands
	}

	return label
}

var (
	conventionsOpen = regexp.MustCompile(`^=== \S+ conventions \(static\) ===$`)
	conventionsEnd  = regexp.MustCompile(`^=== end \S+ conventions ===$`)
	commandsOpen    = regexp.MustCompile(`^=== \S+ command reference .*===$`)
	modeOpen        = regexp.MustCompile(`^=== \S+ mode: ([a-z][a-z-]*) ===$`)
	taskOpen        = regexp.MustCompile(`^=== \S+ task\b.*===$`)
	projectOpen     = regexp.MustCompile(`^=== \S+ project @ .*===$`)
	projectEnd      = regexp.MustCompile(`^=== end \S+ project\b.*===$`)
	anyBlock        = regexp.MustCompile(`^=== .* ===$`)
	conventionHead  = regexp.MustCompile(`^--- ([a-z][a-z-]*) ---$`)
	stepHead        = regexp.MustCompile(`^--- step: ([a-z][a-z-]*) \(generic\) ---$`)
	anyHead         = regexp.MustCompile(`^--- .* ---$`)
)

// SplitPreamble splits what `f10 preamble` printed, its spilled parts
// already read back in (ExpandParts). A convention, a mode, the command
// reference and a generic step each get their source file's name. The rest
// of the project load is one section, and every line outside a block is the
// wrapper.
func SplitPreamble(text string) Sections {
	out := Sections{}

	const (
		outside = iota
		conventions
		project
	)

	block := outside
	name := Wrapper

	var cur strings.Builder

	flush := func() {
		out.add(name, cur.String())
		cur.Reset()
	}

	open := func(n string) {
		flush()

		name = n
	}

	for line := range strings.SplitAfterSeq(text, "\n") {
		bare := strings.TrimRight(line, "\n")

		switch {
		case conventionsOpen.MatchString(bare):
			open(Wrapper)

			block = conventions
			cur.WriteString(line)

			continue
		case conventionsEnd.MatchString(bare), projectEnd.MatchString(bare):
			open(Wrapper)

			block = outside
			cur.WriteString(line)

			continue
		case commandsOpen.MatchString(bare):
			open(Commands)

			block = outside

			continue
		case modeOpen.MatchString(bare):
			open("modes/" + modeOpen.FindStringSubmatch(bare)[1] + ".md")

			block = outside

			continue
		case taskOpen.MatchString(bare):
			open(Task)

			block = outside
			cur.WriteString(line)

			continue
		case projectOpen.MatchString(bare):
			open(ProjectLoad)

			block = project
			cur.WriteString(line)

			continue
		case anyBlock.MatchString(bare):
			// a block this splitter does not know, such as the final end line
			open(Wrapper)

			block = outside
			cur.WriteString(line)

			continue
		}

		switch block {
		case conventions:
			if m := conventionHead.FindStringSubmatch(bare); m != nil {
				open("conventions/" + m[1] + ".md")

				continue
			}
		case project:
			if m := stepHead.FindStringSubmatch(bare); m != nil {
				open("steps/" + m[1] + ".md")

				continue
			}

			// a step runs to the next header or the layering line after it
			if strings.HasPrefix(name, "steps/") &&
				(anyHead.MatchString(bare) || strings.HasPrefix(bare, "layering:")) {
				open(ProjectLoad)
			}
		}

		cur.WriteString(line)
	}

	flush()

	return out
}

var partLine = regexp.MustCompile(`^- (/\S+\.preamble\.\d+\.md)$`)

// ExpandParts replaces the list of part files a long preamble wrote with
// the parts' text, in order, so the split sees what the model was told to
// read. Parts concatenate to the original text.
func ExpandParts(out string, read func(path string) ([]byte, error)) (string, error) {
	if !strings.Contains(out, "the loaded text is in ") {
		return out, nil
	}

	var b strings.Builder

	for line := range strings.SplitAfterSeq(out, "\n") {
		m := partLine.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m == nil {
			b.WriteString(line)

			continue
		}

		body, err := read(m[1])
		if err != nil {
			return "", fmt.Errorf("reading the preamble's part %s: %w", m[1], err)
		}

		b.Write(body)

		if len(body) > 0 && body[len(body)-1] != '\n' {
			b.WriteByte('\n')
		}
	}

	return b.String(), nil
}

var preambleLine = regexp.MustCompile("(?m)^!`.*\\bpreamble\\b")

// RunsPreamble reports whether a SKILL.md runs `f10 preamble` from its `!`
// line. A skill that only runs the binary has none, so nothing of the
// preamble's reached its model.
func RunsPreamble(skillMD string) bool { return preambleLine.MatchString(skillMD) }

var (
	pathRef = regexp.MustCompile(`\b((?:steps|modes)/[a-z][a-z-]*\.md)\b`)
	// a release from before the binary printed the load names the script
	loaderRef = regexp.MustCompile(`(?:f10-load-project\.sh|f10 project load)((?: +[a-z][a-z-]*)+)`)
)

// OnDemand is the step and mode files a release's SKILL.md named for the
// model to load as it went, by path or as the project load's arguments,
// sorted. The preamble's own text is never scanned, because its conventions
// name steps only as cross-references.
func OnDemand(skillMD string) []string {
	set := map[string]bool{}

	for _, m := range pathRef.FindAllStringSubmatch(skillMD, -1) {
		set[m[1]] = true
	}

	for _, m := range loaderRef.FindAllStringSubmatch(skillMD, -1) {
		for s := range strings.FieldsSeq(m[1]) {
			set["steps/"+s+".md"] = true
		}
	}

	return slices.Sorted(maps.Keys(set))
}

// FlowSteps is the steps a flow listing (`f10 flow <name>`, one entry per
// line) runs after its first pr entry, which an old ship loaded one entry at
// a time. A review entry loads resolve with it, and finish belongs to the
// daemon.
func FlowSteps(listing string) []string {
	var (
		steps []string
		seen  = map[string]bool{}
		past  bool
	)

	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			steps = append(steps, "steps/"+s+".md")
		}
	}

	for line := range strings.SplitSeq(listing, "\n") {
		entry := strings.TrimSpace(line)
		if entry == "" || strings.HasPrefix(entry, "pace:") {
			continue
		}

		step, _, _ := strings.Cut(strings.Fields(entry)[0], ":")
		step, _, _ = strings.Cut(step, "[")

		if !past {
			past = step == "pr"

			continue
		}

		switch step {
		case "finish", "plan":
		case "review":
			add("review")
			add("resolve")
		default:
			add(step)
		}
	}

	return steps
}

// A Row is one skill's comparison. It holds the words loaded on each side,
// the sections one side lacks, the ones whose text differs, and the ones the
// release loaded on demand.
type Row struct {
	Skill    string   `json:"skill"`
	OldWords int      `json:"old_words"`
	NewWords int      `json:"new_words"`
	OnlyOld  []string `json:"only_old,omitempty"`
	OnlyNew  []string `json:"only_new,omitempty"`
	Changed  []string `json:"changed,omitempty"`
	OnDemand []string `json:"on_demand,omitempty"`
	// Retired are sections the release loaded that the build removed on
	// purpose (Retire), so they do not fail the row.
	Retired []string `json:"retired,omitempty"`
	Errors  []string `json:"errors,omitempty"`
	// Built and Cap are the build's own count of a skill's SKILL.md and its
	// cap, from edition.SkillSize and edition.SkillCap. A brief has neither.
	Built int `json:"built_words,omitempty"`
	Cap   int `json:"cap,omitempty"`
	// Workbook is the built side's words a workbook procedure produces,
	// which a skill can drop for a pointer to the workbook.
	Workbook int `json:"workbook_words,omitempty"`
}

// Failing reports a row a release check stops on: a source file the build
// dropped, or a side that could not be read. A file only the build has is
// expected, because a built skill carries every step it may run.
func (r Row) Failing() bool { return len(r.OnlyOld) > 0 || len(r.Errors) > 0 || r.OverCap() }

// Narrowed are sections a release carried in every skill that now load only
// where a step judges against them, each with the reason.
var Narrowed = map[string]string{
	"conventions/voice.md": "only cleanup judges prose against it in full; conventions/core.md carries its run-time rules",
}

// Handed are steps a skill carried in a release and now leaves to another
// skill, which it reaches by a command the preamble or the step prints. The
// binary prepares a skill's input, so plan and ship no longer debug a bug or
// capture a raw idea themselves, and debug no longer makes or plans the task.
var Handed = map[string][]string{
	"plan":  {"steps/capture.md", "steps/debug.md"},
	"ship":  {"steps/capture.md", "steps/debug.md"},
	"debug": {"steps/capture.md", "steps/investigate.md", "steps/plan.md"},
}

// Retire moves a section the build dropped into Retired when it was removed
// on purpose. That is one Narrowed names, one Handed names for this skill,
// or one no built skill or brief carries and whose source file is gone.
// inSource reports a file the checkout still holds.
// Any other drop stays, because that is an include list that forgot it.
func (r Row) Retire(carried map[string]bool, inSource func(name string) bool) Row {
	var kept []string

	for _, name := range r.OnlyOld {
		_, narrowed := Narrowed[name]
		narrowed = narrowed || slices.Contains(Handed[r.Skill], name)

		if narrowed || (!carried[name] && !inSource(name)) {
			r.Retired = append(r.Retired, name)
		} else {
			kept = append(kept, name)
		}
	}

	r.OnlyOld = kept

	return r
}

// OverCap reports a skill the build would refuse for its size.
func (r Row) OverCap() bool { return r.Cap > 0 && r.Built > r.Cap }

// Compare builds a skill's row from its two sides.
func Compare(skill string, old, built Sections, onDemand []string) Row {
	r := Row{Skill: skill, OldWords: old.Words(), NewWords: built.Words(), OnDemand: onDemand}

	for _, name := range slices.Sorted(maps.Keys(old)) {
		text, ok := built[name]

		switch {
		case !ok && !Expected(name):
			r.OnlyOld = append(r.OnlyOld, name)
		case ok && text != old[name] && !Expected(name):
			r.Changed = append(r.Changed, name)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(built)) {
		if _, ok := old[name]; !ok && !Expected(name) {
			r.OnlyNew = append(r.OnlyNew, name)
		}
	}

	return r
}

// Render prints the rows for a terminal, one block per skill, and a closing
// count line.
func Render(rows []Row) string {
	var b strings.Builder

	for _, r := range rows {
		mark := "ok"
		if r.Failing() {
			mark = "FAIL"
		}

		fmt.Fprintf(
			&b,
			"%-4s  %-12s  words %d -> %d (%+d)",
			mark,
			r.Skill,
			r.OldWords,
			r.NewWords,
			r.NewWords-r.OldWords,
		)

		if r.Cap > 0 {
			fmt.Fprintf(&b, "  built %d/%d", r.Built, r.Cap)
		}

		b.WriteByte('\n')

		if r.OverCap() {
			fmt.Fprintf(&b, "      %-9s %d/%d words\n", "over cap:", r.Built, r.Cap)
		}

		for _, l := range []struct {
			label string
			names []string
		}{
			{"only old", r.OnlyOld},
			{"changed", r.Changed},
			{"only new", r.OnlyNew},
			{"retired", r.Retired},
			{"error", r.Errors},
		} {
			if len(l.names) > 0 {
				fmt.Fprintf(&b, "      %-9s %s\n", l.label+":", strings.Join(l.names, ", "))
			}
		}

		if r.Workbook > 0 {
			fmt.Fprintf(&b, "      %-9s %d of %d words\n", "workbook:", r.Workbook, r.NewWords)
		}
	}

	b.WriteString(Note(rows))
	b.WriteByte('\n')

	return b.String()
}

// Note is the one-line count the lab page shows beside the run.
func Note(rows []Row) string {
	failing := 0

	for _, r := range rows {
		if r.Failing() {
			failing++
		}
	}

	return fmt.Sprintf("%d skills, %d with a file the build dropped, a side that failed to load or a size over its cap",
		len(rows), failing)
}
