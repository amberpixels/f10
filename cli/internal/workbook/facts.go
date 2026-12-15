package workbook

import (
	"regexp"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
)

// Facts are what a procedure reads about the repo, resolved once.
type Facts struct {
	Edition     edition.Edition `json:"-"`
	StorageRoot string          `json:"storageRoot"`
	Public      bool            `json:"public"` // visibility: public, else stealth keeps .f10/ off what leaves
	TrackerKind string          `json:"trackerKind,omitempty"`
	// HostIssues is a tracker f10 creates and edits tasks on itself, through
	// the host's issues. Any other tracker's task create may exit 3.
	HostIssues bool   `json:"hostIssues"`
	FetchCmd   string `json:"fetchAdapter,omitempty"`  // the Tracker section's Fetch, as declared
	CreateCmd  string `json:"createAdapter,omitempty"` // the Tracker section's Create, as declared
	Verify     string `json:"verify,omitempty"`        // the declared one-line verify, "" when it needs settling
	// VerifyScoped is a frontmatter verify: list, whose commands depend on
	// the diff at the time verify runs, so the procedure reads them then.
	VerifyScoped bool `json:"verifyScoped,omitempty"`
	// FlowByArea is flow_by_area: an area to the flow its tasks run.
	FlowByArea map[string]string `json:"flowByArea,omitempty"`
	Traces     bool              `json:"traces"`
	ReportBack bool              `json:"reportBack"`
	// Shipped is the tracker's word for a shipped task (tracker.status.shipped),
	// "" when none is declared.
	Shipped     string `json:"shipped,omitempty"`
	StaleAfter  bool   `json:"staleAfter"`
	Debug       bool   `json:"debug"`
	DebugCostly string `json:"debugCostly"`
	Catchup     string `json:"catchup"`
	// Flows are the declared flows by name, as written.
	Flows map[string]flow.Flow `json:"flows,omitempty"`
}

// FromEffective reads the facts from a project's effective configuration.
func FromEffective(e edition.Edition, eff *facts.Effective, storageRoot string) Facts {
	f := Facts{
		Edition:     e,
		StorageRoot: storageRoot,
		Public:      eff.Visibility == "public",
		TrackerKind: string(eff.TrackerKind),
		HostIssues:  eff.TrackerKind.HostIssues() || eff.TrackerKind == facts.TrackerFiles,
		Traces:      eff.Traces,
		ReportBack:  eff.ReportBack,
		Shipped:     eff.TrackerStatus["shipped"],
		StaleAfter:  eff.StaleAfter.Duration > 0,
		Debug:       eff.Debug,
		DebugCostly: eff.DebugCostly,
		Catchup:     eff.Catchup,
		Flows:       eff.Flows,
		FlowByArea:  eff.FlowByArea,
	}

	for _, fd := range eff.Fields {
		if fd.Name == "Tracker" {
			f.FetchCmd, f.CreateCmd = adapter(fd.Value, "Fetch"), adapter(fd.Value, "Create")
		}
	}

	// a declared list wins over the Verify heading, as the project load reads it
	if len(eff.Verify) > 0 {
		f.VerifyScoped = true
	} else if v := facts.VerifyFieldIn(eff.Fields); v.Origin.Declared() &&
		!strings.Contains(strings.TrimSpace(v.Value), "\n") {
		f.Verify = strings.TrimSpace(v.Value)
	}

	return f
}

var adapterLine = regexp.MustCompile(`(?m)^\s*-\s*\*\*(\w+)\*\*\s*-\s*(.+)$`)

// adapter is a Tracker bullet's text: `- **Fetch** - <how>`.
func adapter(body, name string) string {
	for _, m := range adapterLine.FindAllStringSubmatch(body, -1) {
		if strings.EqualFold(m[1], name) {
			return strings.TrimSpace(m[2])
		}
	}

	return ""
}

// line is the facts the output names under its title, so a reader sees what
// the procedure was filled in from.
func (f Facts) line() string {
	var parts []string

	if f.TrackerKind != "" {
		parts = append(parts, "tracker "+f.TrackerKind)
	}

	if f.Public {
		parts = append(parts, "public")
	} else {
		parts = append(parts, "stealth")
	}

	if f.Verify != "" {
		parts = append(parts, "verify "+f.Verify)
	} else {
		parts = append(parts, "verify to settle")
	}

	if f.Traces {
		parts = append(parts, "traces on")
	}

	if f.StorageRoot != "" {
		parts = append(parts, "storage "+f.StorageRoot)
	}

	return strings.Join(parts, ", ")
}

// Args are what the run passes: the task, its kind and the mode.
type Args struct {
	Task   string `json:"task,omitempty"`
	Kind   string `json:"kind,omitempty"` // feature, bug, refactor or spike
	Driven bool   `json:"driven,omitempty"`
	Flow   string `json:"flow,omitempty"`
	Pace   string `json:"pace,omitempty"`
	// Entry is the flow entry a ship run renders the procedure for, as the
	// flow writes it. A badge names it, so a stop keeps the place in the walk.
	Entry string `json:"entry,omitempty"`
}

// The task kinds a plan's Kind line names.
const (
	KindFeature  = "feature"
	KindBug      = "bug"
	KindRefactor = "refactor"
	KindSpike    = "spike"
)

// Kinds are the task kinds --kind takes.
var Kinds = []string{KindFeature, KindBug, KindRefactor, KindSpike}

// root is a path under the storage root, or its placeholder.
func (f Facts) root(rel string) string {
	r := f.StorageRoot
	if r == "" {
		r = "<storage root>"
	}

	return r + "/" + rel
}
