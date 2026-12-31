package facts

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
)

// The write half of the contract: Scaffold renders detection as a declared
// project.md, so a value `detected` this run reads `declared` the next, in
// the vocabulary the readers key on so it never parses back weaker.

// A Draft is one rendered project.md, with what it carries and the sections
// nothing detected.
type Draft struct {
	Markdown string
	Keys     []string
	Sections []string
	Omitted  []string
}

// Scaffold renders a project.md for a checkout that declares none. Pure:
// the caller owns the filesystem, this owns the contract.
func Scaffold(lay *layout.Layout, pb *probe.Probes, eff *Effective) (*Draft, error) {
	d := &Draft{}

	// a key or a heading the edition bakes in is left out: restated here, it
	// would turn into a contradiction the day the edition changes it
	decl := Declared{}

	if !eff.Baked["visibility"] {
		decl.Visibility = eff.Visibility
		d.Keys = append(d.Keys, "visibility")
	}

	if !eff.Baked["storage"] {
		decl.Storage = eff.Storage
		d.Keys = append(d.Keys, "storage")
	}

	// no CLI settled: which tracker this repo uses is a human's answer. A
	// files kind stays derived, so the checkout moves to the host's issues
	// once it gains a remote.
	if !eff.Baked["tracker"] && eff.TrackerKind != "" && eff.TrackerKind != TrackerFiles && eff.IDPrefix != "" {
		decl.Tracker = TrackerDecl{Kind: string(eff.TrackerKind), ID: eff.IDPrefix + "-###"}

		// written out so the default is visible and edited in place
		if eff.TrackerKind.HostIssues() && eff.TitleTemplate != "" {
			decl.Tracker.Title = string(eff.TitleTemplate)
		}
		d.Keys = append(d.Keys, "tracker")
	}

	// init under a team's edition claims the repo for it. Raw f10's init never does.
	if ed := edition.Process(); !ed.IsDefault() {
		decl.Edition = ed.Name()
		d.Keys = append(d.Keys, "edition")
	}

	if review := detectedReview(pb); review != (ReviewDecl{}) && !eff.Baked["review"] {
		decl.Review = review
		d.Keys = append(d.Keys, "review")
	}

	block, err := renderDeclared(decl)
	if err != nil {
		return nil, err
	}

	bodies := map[string]string{}

	for name, body := range map[string]string{
		"Project":      stackBody(pb),
		"Tracker":      trackerBody(eff, pb),
		"Hosting & PR": hostingBody(pb),
		"Verify":       verifyBody(pb),
	} {
		if body != "" && !eff.Baked[name] {
			bodies[name] = body
		}
	}

	// the title heading carries no body: prose under it would open a section
	// the contract does not know, kept as unrecognized
	b := &strings.Builder{}
	b.WriteString(block)
	b.WriteString("# " + lay.Project + " · " + edition.CLI() + " project instructions\n")

	for _, name := range contractFields() {
		body, ok := bodies[name]
		if !ok {
			// Layering is a linked worktree's line, and init refuses to be
			// one; Visibility, Storage and Review went into the frontmatter
			if !slices.Contains([]string{"Layering", "Visibility", "Storage"}, name) &&
				(name != "Review" || decl.Review == (ReviewDecl{})) && !eff.Baked[name] {
				d.Omitted = append(d.Omitted, name)
			}

			continue
		}

		d.Sections = append(d.Sections, name)
		b.WriteString("\n## " + name + "\n\n" + body + "\n")
	}

	d.Markdown = b.String()

	return d, nil
}

// stackBody is the stack the markers named and not a word more: what the
// project *is* is the one fact no probe reaches, so init leaves it to a human.
func stackBody(pb *probe.Probes) string {
	if len(pb.Stack) == 0 {
		return ""
	}

	values := make([]string, 0, len(pb.Stack))
	for _, s := range pb.Stack {
		values = append(values, s.Value)
	}

	return strings.Join(values, ", ") + "."
}

// trackerBody is the Tracker section's prose half. The kind and the id format
// are frontmatter; the host's issues need no adapter, since f10 reads and
// creates them, and a declared CLI command would steer agents past it.
func trackerBody(eff *Effective, pb *probe.Probes) string {
	if eff.TrackerKind == "" || eff.TrackerKind == TrackerFiles || eff.IDPrefix == "" {
		return ""
	}

	return "Issues on " + pb.Host + ", read and created by `" + edition.CLI() + " task read` and `" + edition.CLI() + " task create`; no adapter needed."
}

func hostingBody(pb *probe.Probes) string {
	switch pb.CLI.Value {
	case "gh":
		return pb.Host + ". Open PRs with `" + edition.CLI() + " pr create`."
	case "glab":
		return pb.Host + ". Open MRs with `" + edition.CLI() + " pr create`."
	default:
		return ""
	}
}

// verifyBody writes the commands without the evidence that found them: a
// marker file is provenance, `f10 config`'s column, not a declared fact.
func verifyBody(pb *probe.Probes) string {
	var commands []string

	for _, s := range pb.Verify {
		if s.Judgment {
			continue
		}

		for _, c := range s.Commands {
			commands = append(commands, "`"+c+"`")
		}
	}

	return strings.Join(commands, " / ")
}

// renderDeclared writes a frontmatter block, fences included, or "" when
// nothing is declared.
func renderDeclared(d Declared) (string, error) {
	if isEmpty(d) {
		return "", nil
	}

	var b bytes.Buffer

	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)

	if err := enc.Encode(d); err != nil {
		return "", fmt.Errorf("rendering frontmatter: %w", err)
	}

	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("rendering frontmatter: %w", err)
	}

	return "---\n" + b.String() + "---\n", nil
}

func isEmpty(d Declared) bool {
	for _, k := range wordSettings() {
		if *k.field(&d) != "" {
			return false
		}
	}

	return d.Tracker.empty() && d.Flows == nil && d.FlowByArea == nil && d.Untracked == nil &&
		d.BatchEnv == nil && d.Workdays == nil &&
		d.Review == (ReviewDecl{}) && d.Standup.Upkeep == nil && d.Verify == nil &&
		d.Agents == nil && d.Paces == nil && d.Ceiling == nil
}
