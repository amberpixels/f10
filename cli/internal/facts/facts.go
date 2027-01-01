// Package facts merges the declared project.md layers with detection and
// the contract's defaults. Only facts with a fixed vocabulary become
// structure, so the binary is incomplete but never wrong; scaffold.go writes
// the prose here too, so its words cannot drift from the readers' vocabulary.
package facts

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/dashboard"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
)

// A Field is one effective configuration value with its provenance.
type Field struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Prose  bool   `json:"prose,omitempty"` // multi-line prose, not a scalar
	Origin Origin `json:"origin"`
	Source string `json:"source,omitempty"` // file for declared, evidence for detected
}

// Effective is the merged, attributed view of a project's configuration.
type Effective struct {
	// Baked names the frontmatter keys and the headings the edition bakes
	// in, which init leaves out of the project.md it writes
	Baked        map[string]bool `json:"-"`
	Fields       []Field         `json:"fields"`
	Unrecognized []Field         `json:"unrecognized,omitempty"`

	// The fixed-vocabulary sub-facts.
	Layering        string      `json:"layering"`
	Visibility      string      `json:"visibility"`
	Storage         string      `json:"storage"`
	TrackerKind     TrackerKind `json:"trackerKind,omitempty"`
	IDPrefix        string      `json:"idPrefix,omitempty"`        // "ABC", "F10" - the task id format's letters
	IDPrefixOrigin  Origin      `json:"idPrefixOrigin,omitzero"`   // declared, or derived from the project's name
	IDPrefixDerived bool        `json:"idPrefixDerived,omitempty"` // the prefix came from the project's name, not a declaration

	// PriorityLabels is tracker.priority inverted: a lower-cased host label
	// to the level it carries; nil when none is declared.
	PriorityLabels map[string]string `json:"priorityLabels,omitempty"`

	// SizeLabels is tracker.size inverted the same way, DefaultSizeLabels
	// where it names none and nil where SizeOff keeps sizes off the host.
	// SizeDeclared says the labels are the project's own.
	SizeLabels   map[string]string `json:"-"`
	SizeDeclared bool              `json:"-"`
	SizeOff      bool              `json:"-"`

	// TitleTemplate is tracker.title, the template a task's title is written
	// through on the tracker. Undeclared on the host's issues it is
	// tasktitle.Default. It is "" for bare titles: declared none, or a driver.
	TitleTemplate tasktitle.Template `json:"titleTemplate,omitempty"`

	// TrackerStatus is tracker.status: a moment (StatusMoments) to the
	// tracker's own word. It is nil when none is declared.
	TrackerStatus map[string]string `json:"trackerStatus,omitempty"`
	// TrackerStatusOff is `tracker.status: off`: f10 writes no status at all.
	TrackerStatusOff bool `json:"trackerStatusOff,omitempty"`

	// TrackerKinds is tracker.kinds: a kind to the labels its new tasks get,
	// which also read back as that kind. Nil when none is declared.
	TrackerKinds map[string][]string `json:"trackerKinds,omitempty"`
	// CreateStatus and CreateLabels are tracker.create: what every task f10
	// creates carries unless the call names its own status.
	CreateStatus string   `json:"createStatus,omitempty"`
	CreateLabels []string `json:"createLabels,omitempty"`
	// CreateAssignee is who holds a new task when the call names no one:
	// AssigneeMe or a name as the tracker knows it.
	CreateAssignee string `json:"createAssignee,omitempty"`

	// TasksDir is a files tracker's task directory, absolute. It is "" for
	// any other tracker.
	TasksDir string `json:"tasksDir,omitempty"`

	// The remote review's four facts (review.go); zero when Review declares
	// no remote reviewer.
	Review Review `json:"review"`

	// The rest of the typed facts (resolve.go). MergeMethod "" means none
	// declared: finish asks the repo.
	MergeMethod    string               `json:"mergeMethod,omitempty"`
	Catchup        string               `json:"catchup"`
	CatchupStacked string               `json:"catchupStacked"`        // catchup_stacked: the method for a base that is another task's branch
	Traces         bool                 `json:"traces"`                // traces: on; a step's commits carry trailers, the squash commit keeps the task, a review or judge after the PR leaves a status and a comment
	Lore           string               `json:"lore"`                  // local: lore under the storage root; committed: .lore/ at the checkout root
	LoreGate       string               `json:"loreGate"`              // lore_gate: warn or block, what f10 finish does with a failing lore check before a merge
	StaleAfter     StaleAfter           `json:"staleAfter,omitzero"`   // stale_after: a task older than this is judged before it is planned; zero is off
	DriverTimeout  time.Duration        `json:"driverTimeout"`         // driver_timeout: one driver verb's limit
	BundleMaxLines int                  `json:"bundleMaxLines"`        // bundle_max_lines: the changed lines a proposed bundle may reach
	Flows          map[string]flow.Flow `json:"flows"`                 // a flow's name to its entries, written as declared
	Untracked      []string             `json:"untracked,omitempty"`   // untracked: the flows that need no tracker task
	FlowByArea     map[string]string    `json:"flowByArea,omitempty"`  // flow_by_area: an area to the flow its tasks run
	BatchEnv       []string             `json:"batchEnv,omitempty"`    // batch_env: environment keys a batch passes on, beyond the built-in ones
	Watch          string               `json:"watch"`                 // watch: report, finish or off, for tasks no drive owns; finish unless declared
	WatchCatchup   bool                 `json:"watchCatchup"`          // watch_catchup: on; a watch pass also catches an undriven open PR up with its target and pushes it
	WatchCI        bool                 `json:"watchCI"`               // watch_ci: on; a watch pass also sends a red undriven PR to its agent to triage
	Reports        string               `json:"reports"`               // reports: status, notify or pane, how a batch's end and halts reach the user; status unless declared
	ReportBack     bool                 `json:"reportBack"`            // report_back: a ship run posts its shipment on the task; on unless declared off
	Debug          bool                 `json:"debug"`                 // debug: off skips investigate's debug pass on a bug task; on unless declared
	DebugCostly    string               `json:"debugCostly"`           // debug_costly: ask, skip or reproduce, a driven run's call on a costly reproduction; skip unless declared
	PaneCommands   string               `json:"paneCommands"`          // panes.commands: pane or background, where f10 pane runs a long command
	PaneDemoScript string               `json:"paneDemoScript"`        // panes.demo_script: pane, popup or chat, where f10 demo script shows the script
	Edition        string               `json:"edition,omitempty"`     // edition: the edition this repo is worked with, "" for none
	UpkeepPaths    []string             `json:"upkeepPaths,omitempty"` // standup.upkeep: globs on top of the defaults
	// WebFinish is web_finish: on. A person's confirmed Finish in
	// f10 web then merges where the ceiling turns finish off.
	WebFinish bool `json:"webFinish"`
	// Verify is the frontmatter's verify list, which f10 config verify
	// scopes to the diff; VerifyOrigin names its layer. Nil when undeclared,
	// and the Verify field is the whole of verify.
	Verify       []VerifyDecl `json:"verify,omitempty"`
	VerifyOrigin Origin       `json:"verifyOrigin,omitzero"`
	// VerifyCommands are the commands detection picked for the Verify field,
	// nil unless that field is detected; the field's Value is their display.
	VerifyCommands []string `json:"-"`
	// Agents is agents: a step, `default` or `step.kind` to the profile it
	// runs on, the user's file and the project's layers merged key by key;
	// AgentsOrigin names each key's layer. Nil when none is declared.
	Agents       map[string]string `json:"agents,omitempty"`
	AgentsOrigin map[string]Origin `json:"agentsOrigin,omitempty"`

	// Candidates is the candidates key: the backlog statuses, the deeper
	// ones and the pool's size. Empty lists and a zero limit take the
	// tracker's defaults where the pool is built.
	Candidates Candidates `json:"candidates,omitzero"`

	// Calendar is workdays and day_starts, as declared.
	Calendar Calendar `json:"calendar,omitzero"`

	// Services are the declared services, by name, nil when the project
	// declares none.
	Services []Service `json:"services,omitempty"`

	// Dashboard is the web key as the layers merged it. Its values
	// and files are checked where f10 web is served.
	Dashboard dashboard.Decl `json:"web,omitzero"`
	// Paces is the declared paces, the user's file under the project's
	// layers, merged per pace and key, PacesOrigin naming each <pace> and
	// <pace>.<key>'s layer; nil when none is declared. Pace is the declared
	// default, "" for none.
	Paces       map[string]Pace   `json:"paces,omitempty"`
	PacesOrigin map[string]Origin `json:"pacesOrigin,omitempty"`
	Pace        string            `json:"pace,omitempty"`
	PaceOrigin  Origin            `json:"paceOrigin,omitzero"`
	// Ceiling caps every pace but those CeilingExcept names, merged key by
	// key across the layers; empty when none is declared.
	Ceiling             Pace              `json:"ceiling,omitzero"`
	CeilingOrigin       map[string]Origin `json:"ceilingOrigin,omitempty"`
	CeilingExcept       []string          `json:"ceilingExcept,omitempty"`
	CeilingExceptOrigin Origin            `json:"ceilingExceptOrigin,omitzero"`
	// PaceSet is every pace a run can name: the built-ins, then the paces
	// above, capped by the ceiling.
	PaceSet *PaceSet `json:"-"`

	// layers is what each file declares, for Written
	layers *layered

	// Facts is every typed value with its origin; Problems what is wrong
	// with how they were declared.
	Facts    []Fact    `json:"facts"`
	Problems []Problem `json:"problems,omitempty"`
}

// contractFields is the project.md contract, in presentation order: the
// short identity facts lead, the prose fields follow.
func contractFields() []string {
	return []string{
		"Project", "Visibility", "Storage", "Layering", "Roles", "Tracker",
		"Hosting & PR", "Verify", "Review", "Guardrails",
	}
}

// canonicalName maps a declared section name to its contract field, or ""
// when it matches none.
func canonicalName(declared string) string {
	norm := strings.ToLower(declared)
	norm = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r
		}

		return -1
	}, norm)

	aliases := map[string]string{
		"project":    "Project",
		"layering":   "Layering",
		"roles":      "Roles",
		"tracker":    "Tracker",
		"hosting":    "Hosting & PR",
		"hostingpr":  "Hosting & PR",
		"verify":     "Verify",
		"review":     "Review",
		"guardrails": "Guardrails",
		"visibility": "Visibility",
		"storage":    "Storage",
	}

	return aliases[norm]
}

// A section is one declared block of a project.md: a contract field or an
// unrecognized heading, with the layer and file it came from.
type section struct {
	name  string // as written
	body  string
	layer string
	file  string
}

// Build merges the declared layers with detection and the contract's
// defaults into one attributed view.
// userDir holds the user's own files, the first layer; "" is none.
func Build(lay *layout.Layout, pb *probe.Probes, userDir string) *Effective {
	return BuildWith(lay, pb, userDir, nil)
}

// BuildWith is Build with some files read as the text given instead of what
// is on disk, so a change is checked before it is written.
func BuildWith(lay *layout.Layout, pb *probe.Probes, userDir string, files Files) *Effective {
	declared := map[string]section{}

	var (
		unknown  []section
		fm       layered
		problems []Problem
		// what the edition bakes in, kept apart from the merge: a key's
		// origin moves to every layer that restates it
		baked         *Declared
		bakedSections map[string]section
	)

	if lay.EditionProblem != "" {
		problems = append(problems, Problem{Error: true, Edition: true, Message: lay.EditionProblem})
	}

	problems = append(problems, fm.mergeUser(userDir, files)...)

	// a field a later layer mentions wins outright, silence keeps the earlier
	// layer's (docs/concepts.md); the frontmatter follows the same rule
	for _, layer := range lay.Layers {
		file := filepath.Join(layer.Dir, projectFile)

		data, err := files.read(file)
		if err != nil {
			continue
		}

		fm.keep(layer.Label, data)

		block, body, ok := layout.SplitFrontmatter(data)
		if ok {
			d, err := decodeDeclared(block)
			if err != nil {
				problems = append(
					problems,
					Problem{Error: true, Project: file, Message: file + " frontmatter: " + err.Error()},
				)
			}

			for _, bad := range d.check() {
				problems = append(problems, Problem{Error: true, Project: file, Message: file + " frontmatter: " + bad})
			}

			switch {
			case layer.Label == edition.BakedLayer:
				baked = &d
			case baked != nil:
				for _, bad := range contradictions(*baked, d) {
					problems = append(problems, Problem{
						Error: true, Project: file, Message: file + " frontmatter: " + bad + contradictionRemedy,
					})
				}
			}

			fm.merge(d, layer.Label)
		}

		fields, unrec := parseFile(body, file, layer.Label)

		if layer.Label == edition.BakedLayer {
			bakedSections = fields
		} else {
			for _, name := range slices.Sorted(maps.Keys(fields)) {
				if b, ok := bakedSections[name]; ok && b.body != fields[name].body {
					problems = append(problems, Problem{Error: true, Project: file, Message: fmt.Sprintf(
						"%s: the %s heading differs from the one the edition bakes (%s)%s",
						file, name, b.file, contradictionRemedy)})
				}
			}
		}

		maps.Copy(declared, fields)

		unknown = append(unknown, unrec...)
	}

	// The watcher runs as no edition, so it finds the baked layer only through
	// the repo's own mark. A repo without it would be read one way by its
	// sessions and another by the watcher.
	if lay.Edition != "" && fm.Edition == "" {
		problems = append(problems, Problem{Error: true, Edition: true, Message: fmt.Sprintf(
			"this repo does not name its edition, so the daemon's watcher would read it without what the %[1]s edition "+
				"bakes in; run `%[1]s init`, or add `edition: %[1]s` to project.md's frontmatter",
			lay.Edition,
		)})
	}

	eff := &Effective{
		Layering:   lay.Layering,
		Visibility: wordNamed("visibility").Default,
		Storage:    wordNamed("storage").Default,
		Problems:   problems,
		Baked:      bakedNames(baked, bakedSections),
	}

	for _, sec := range unknown {
		eff.Unrecognized = append(eff.Unrecognized, Field{
			Name:   sec.name,
			Value:  sec.body,
			Prose:  isProse(sec.body),
			Origin: DeclaredIn(sec.layer),
			Source: sec.file,
		})
	}

	for _, name := range contractFields() {
		var field Field
		if sec, ok := declared[name]; ok {
			value := sec.body
			if name == "Roles" {
				value = rolesLines(value)
			}

			field = Field{
				Name:   name,
				Value:  value,
				Prose:  isProse(value),
				Origin: DeclaredIn(sec.layer),
				Source: sec.file,
			}
		} else {
			field = fallbackFor(name, lay, pb)
		}

		if field.Name == "" {
			continue // a field with nothing to say for this checkout
		}

		if name == "Verify" && field.Origin.Kind == OriginDetected {
			eff.VerifyCommands = detectedCommands(pb.Verify)
		}

		eff.Fields = append(eff.Fields, field)
	}

	eff.resolve(&fm, declared, lay, pb)
	eff.layers = &fm

	return eff
}

// The placeholder form (`ABC-####`) is tried before a literal sample, whose
// shape also fits UTF-8 or ISO-8601. Neither ends on \b: `#` is not a word
// character, so a placeholder inside markup would never match.
var (
	idPlaceholderRE = regexp.MustCompile(`\b(` + taskid.Declared + `)-#+`)
	idSampleRE      = regexp.MustCompile(`\b(` + taskid.Declared + `)-\d+\b`)
)

// idPrefix is the letters of the declared task id format (tracker.id, as
// `FT-###`), "" when none: the half a branch search and a plan filename need.
func idPrefix(declared string) string {
	for _, re := range []*regexp.Regexp{idPlaceholderRE, idSampleRE} {
		if m := re.FindStringSubmatch(declared); m != nil {
			return m[1]
		}
	}

	return ""
}

// A one-word name this short with a digit is already an abbreviation; a
// longer word gives up its first letters.
const (
	shortName  = 4
	wordPrefix = 3
)

// ProjectPrefix derives a task id prefix from the project's name, since the
// host's letters would name every GitLab project GL. A name yielding nothing
// usable derives none, so f10 init leaves the Tracker section to a human.
func ProjectPrefix(name string) string {
	segments := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == ' '
	})

	for i, seg := range segments {
		segments[i] = strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}

			return -1
		}, seg)
	}

	segments = slices.DeleteFunc(segments, func(s string) bool { return s == "" })

	var derived strings.Builder

	switch {
	case len(segments) == 0:
		return ""
	case len(segments) == 1:
		word := segments[0]
		if len(word) <= shortName && strings.ContainsAny(word, "0123456789") {
			derived.WriteString(word)
		} else {
			derived.WriteString(word[:min(wordPrefix, len(word))])
		}
	default:
		for _, seg := range segments {
			derived.WriteByte(seg[0])
		}
	}

	prefix := strings.ToUpper(derived.String())

	// Two digits run into the task number (P44-49), so derive again with the
	// digits read as words: p44 is p-forty-four. A leading digit stays invalid.
	if countDigits(prefix) >= 2 && !isDigit(rune(prefix[0])) {
		return ProjectPrefix(spellDigits(name))
	}

	if !taskid.ValidPrefix(prefix) {
		return ""
	}

	return prefix
}

// The first letters of the English words for digits, teens and tens: only
// initials reach a prefix, so the words themselves are not needed.
const (
	digitInitials = "zottffssen" // zero one two ... nine
	teenInitials  = "tettffssen" // ten eleven twelve ... nineteen
	tensInitials  = "  ttffssen" // _ _ twenty thirty ... ninety
)

func countDigits(s string) int {
	n := 0

	for _, r := range s {
		if isDigit(r) {
			n++
		}
	}

	return n
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// spellDigits replaces each run of digits with its words' initials, one segment
// each. A two-digit run from 10 reads as a number (44 is f-f). Any other run
// reads digit by digit (07 is z-s).
func spellDigits(name string) string {
	var out strings.Builder

	for i := 0; i < len(name); {
		if !isDigit(rune(name[i])) {
			out.WriteByte(name[i])
			i++

			continue
		}

		j := i
		for j < len(name) && isDigit(rune(name[j])) {
			j++
		}

		run := name[i:j]

		var initials []byte

		switch {
		case len(run) == 2 && run[0] == '1':
			initials = []byte{teenInitials[run[1]-'0']}
		case len(run) == 2 && run[0] != '0':
			initials = []byte{tensInitials[run[0]-'0']}
			if run[1] != '0' {
				initials = append(initials, digitInitials[run[1]-'0'])
			}
		default:
			for k := range len(run) {
				initials = append(initials, digitInitials[run[k]-'0'])
			}
		}

		for _, c := range initials {
			out.WriteByte('-')
			out.WriteByte(c)
		}

		out.WriteByte('-')

		i = j
	}

	return out.String()
}

// fallbackFor answers for a contract field no layer declared: detection,
// else the contract's default, else absent. A zero Field has nothing to say.
func fallbackFor(name string, lay *layout.Layout, pb *probe.Probes) Field {
	switch name {
	case "Project":
		return detectedList(name, pb.Stack)
	case "Layering":
		// meaningful only in a linked worktree; elsewhere there is
		// nothing to layer onto
		if lay.MainRoot == "" || lay.CheckoutRoot == lay.MainRoot {
			return Field{}
		}

		return Field{Name: name, Value: lay.Layering, Origin: OriginOf(OriginDefault)}
	case "Tracker":
		return detectedTracker(name, pb)
	case "Hosting & PR":
		if pb.Host == "" {
			return Field{Name: name, Origin: OriginOf(OriginAbsent)}
		}

		return Field{
			Name:   name,
			Value:  pb.Host + " (" + pb.CLI.Value + ")",
			Origin: OriginOf(OriginDetected),
			Source: pb.CLI.Evidence,
		}
	case "Verify":
		return verifyField(name, pb.Verify)
	case "Visibility":
		return Field{Name: name, Value: "stealth", Origin: OriginOf(OriginDefault)}
	case "Storage":
		return storageField(name, lay)
	case "Review":
		// the local half has nothing to infer; the remote one a workflow may name
		if body := reviewBody(pb); body != "" {
			return Field{
				Name:   name,
				Value:  body,
				Prose:  true,
				Origin: OriginOf(OriginDetected),
				Source: pb.Review.Workflow,
			}
		}

		return Field{Name: name, Origin: OriginOf(OriginAbsent)}
	default: // Roles, Guardrails: nothing infers them
		return Field{Name: name, Origin: OriginOf(OriginAbsent)}
	}
}

// verifyField is verify resolved once, for `f10 config` and the project load
// alike: the commands as Value, the files that named them as Source.
func verifyField(name string, signals []probe.Signal) Field {
	values, judgment := detectedVerify(signals)
	if len(values) == 0 {
		return Field{Name: name, Origin: OriginOf(OriginAbsent)}
	}

	picked, _ := probe.VerifyPicked(signals)

	evidence := make([]string, 0, len(picked))
	for _, s := range picked {
		evidence = append(evidence, s.Evidence)
	}

	f := Field{
		Name:   name,
		Value:  strings.Join(values, " / "),
		Origin: OriginOf(OriginDetected),
		Source: strings.Join(evidence, ", "),
	}
	if judgment {
		f.Value, f.Origin = strings.Join(values, "; "), OriginOf(OriginJudgment)
	}

	return f
}

// detectedVerify is the commands detection picked, and whether they are
// only guidance left to judgment.
func detectedVerify(signals []probe.Signal) ([]string, bool) {
	picked, judgment := probe.VerifyPicked(signals)

	values := make([]string, 0, len(picked))
	for _, s := range picked {
		values = append(values, s.Value)
	}

	return values, judgment
}

// detectedCommands is the commands of the signals verify runs from, one per
// element, as the drive runs them.
func detectedCommands(signals []probe.Signal) []string {
	picked, _ := probe.VerifyPicked(signals)

	var cmds []string
	for _, s := range picked {
		cmds = append(cmds, s.Commands...)
	}

	return cmds
}

func detectedList(name string, signals []probe.Signal) Field {
	if len(signals) == 0 {
		return Field{Name: name, Origin: OriginOf(OriginAbsent)}
	}

	values := make([]string, 0, len(signals))
	evidence := make([]string, 0, len(signals))

	for _, s := range signals {
		values = append(values, s.Value+" ("+s.Evidence+")")
		evidence = append(evidence, s.Evidence)
	}

	return Field{
		Name:   name,
		Value:  strings.Join(values, ", "),
		Origin: OriginOf(OriginDetected),
		Source: strings.Join(evidence, ", "),
	}
}

func detectedTracker(name string, pb *probe.Probes) Field {
	switch pb.CLI.Value {
	case "gh":
		return Field{
			Name:   name,
			Value:  "GitHub Issues (via gh)",
			Origin: OriginOf(OriginDetected),
			Source: pb.CLI.Evidence,
		}
	case "glab":
		return Field{
			Name:   name,
			Value:  "GitLab work items (via glab)",
			Origin: OriginOf(OriginDetected),
			Source: pb.CLI.Evidence,
		}
	case "none":
		return Field{
			Name:   name,
			Value:  "local files (no host CLI)",
			Origin: OriginOf(OriginDetected),
			Source: pb.CLI.Evidence,
		}
	case "unknown":
		return Field{
			Name:   name,
			Value:  "unknown - " + pb.CLI.Evidence,
			Origin: OriginOf(OriginDetected),
			Source: pb.CLI.Evidence,
		}
	default:
		return Field{Name: name, Origin: OriginOf(OriginAbsent)}
	}
}

// storageField reports where storage landed. Out-of-tree declares itself by
// location, so finding it there is detection, not a default.
func storageField(name string, lay *layout.Layout) Field {
	for _, l := range lay.Layers {
		if l.Label == "out-of-tree" {
			return Field{
				Name:   name,
				Value:  "out-of-tree (" + string(lay.StorageRoot) + ")",
				Origin: OriginOf(OriginDetected),
				Source: l.Dir,
			}
		}
	}

	return Field{Name: name, Value: "in-repo (" + string(lay.StorageRoot) + ")", Origin: OriginOf(OriginDefault)}
}

// parseFile splits one project.md into contract sections, opened by a
// heading, a bold item or a plain label naming a field. An unknown bold item
// continues the open section; an unknown heading is kept apart, not dropped.
func parseFile(data []byte, path, layer string) (map[string]section, []section) {
	boldItem := regexp.MustCompile(`^[-*]\s+\*\*([^*]+)\*\*\s*[-:]?\s*(.*)$`)
	heading := regexp.MustCompile(`^#{1,6}\s+(.+?)\s*$`)
	plainLabel := regexp.MustCompile(`^\s{0,3}([A-Za-z][A-Za-z &()/]{0,30}):\s*(.*)$`)

	fields := map[string]section{}

	var (
		unknown []section
		current *section
	)

	flush := func() {
		if current == nil {
			return
		}

		current.body = normalizeBody(current.body)
		if canonical := canonicalName(current.name); canonical != "" {
			fields[canonical] = *current
		} else if current.body != "" {
			unknown = append(unknown, *current)
		}

		current = nil
	}

	open := func(name, rest string) {
		flush()

		current = &section{name: strings.TrimSpace(name), body: rest, layer: layer, file: path}
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		switch {
		case matchOpener(boldItem, line, func(m []string) bool {
			if canonicalName(m[1]) != "" || current == nil {
				open(m[1], m[2])
				return true
			}
			return false // an unknown bold item continues the open section
		}):
		case matchOpener(heading, line, func(m []string) bool {
			open(m[1], "")
			return true
		}):
		case matchOpener(plainLabel, line, func(m []string) bool {
			if canonicalName(m[1]) == "" {
				return false // an unknown label is ordinary prose
			}
			open(m[1], m[2])
			return true
		}):
		default:
			if current != nil {
				current.body += "\n" + line
			}
		}
	}

	flush()

	return fields, unknown
}

func matchOpener(re *regexp.Regexp, line string, handle func([]string) bool) bool {
	m := re.FindStringSubmatch(line)

	return m != nil && handle(m)
}

func isProse(value string) bool {
	return strings.Contains(strings.TrimSpace(value), "\n")
}

// normalizeBody rejoins hard-wrapped continuations into logical lines, so
// renderers wrap to the reader's width instead of double-wrapping; a bullet
// or a blank line starts a new one.
func normalizeBody(body string) string {
	var logical []string

	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)

		switch {
		case trimmed == "":
			if n := len(logical); n > 0 && logical[n-1] != "" {
				logical = append(logical, "")
			}
		case isBullet(trimmed) || len(logical) == 0 || logical[len(logical)-1] == "":
			logical = append(logical, trimmed)
		default:
			logical[len(logical)-1] += " " + trimmed
		}
	}

	return strings.TrimSpace(strings.Join(logical, "\n"))
}

func isBullet(line string) bool {
	return strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")
}

// rolesLines puts each role on its own line, splitting the unwrapped
// paragraph at semicolons and sentence breaks; a value already in the
// contract's bullet shape keeps its lines.
func rolesLines(value string) string {
	for line := range strings.SplitSeq(value, "\n") {
		if isBullet(strings.TrimSpace(line)) {
			return value
		}
	}

	unwrapped := strings.Join(strings.Fields(value), " ")
	unwrapped = regexp.MustCompile(`;\s*`).ReplaceAllString(unwrapped, "\n")

	return regexp.MustCompile(`\.\s+([A-Z])`).ReplaceAllString(unwrapped, ".\n$1")
}

// Candidates is what the project declared about the day's candidates. A nil
// list is one it does not name, which keeps the tracker's default, and an
// empty one is off, so the JSON keeps the two apart.
type Candidates struct {
	Backlog []string `json:"backlog,omitzero"`
	Deeper  []string `json:"deeper,omitzero"`
	Limit   int      `json:"limit,omitempty"`
}

// Filled gives each list the project does not name its default, without the
// statuses the project put in the other list. The backlog comes first.
func (c Candidates) Filled(backlog, deeper []string) ([]string, []string) {
	without := func(list, taken []string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(s string) bool {
			return slices.ContainsFunc(taken, func(t string) bool {
				return strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(t))
			})
		})
	}

	backlog, deeper = without(backlog, c.Deeper), without(deeper, c.Backlog)

	if c.Backlog != nil {
		backlog = c.Backlog
	}

	if c.Deeper != nil {
		deeper = c.Deeper
	}

	return backlog, deeper
}

// The status words a tracker with statuses of its own is read by for a
// candidates list the project does not name.
var (
	DefaultBacklog = []string{"Todo", "To do", "Ready", "Up next", "Next"}
	DefaultDeeper  = []string{"Backlog", "Later", "Icebox"}
)
