// Package settings is what a project and this machine are set to, each value
// with where it is written: the one view f10 config prints and f10 web draws.
package settings

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/dashboard"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/projects"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A View is the one model both outputs render - the human table and --json
// marshal the same struct, so they cannot disagree.
type View struct {
	CheckoutRoot    string               `json:"checkoutRoot"`
	StorageRoot     string               `json:"storageRoot"`
	Instructions    string               `json:"instructions"` // source description, as the project load words it
	NestedIgnored   string               `json:"nestedIgnored,omitempty"`
	Remote          string               `json:"remote,omitempty"`
	PlansDir        string               `json:"plansDir"`
	Plans           []string             `json:"plans,omitempty"`
	Fields          []facts.Field        `json:"fields"`
	Unrecognized    []facts.Field        `json:"unrecognized,omitempty"`
	Layering        string               `json:"layering"`
	Visibility      string               `json:"visibility"`
	Storage         string               `json:"storage"`
	TrackerKind     facts.TrackerKind    `json:"trackerKind,omitempty"`
	IDPrefix        string               `json:"idPrefix,omitempty"`
	IDPrefixOrigin  facts.Origin         `json:"idPrefixOrigin,omitzero"`
	IDPrefixDerived bool                 `json:"idPrefixDerived,omitempty"`
	PriorityLabels  map[string]string    `json:"priorityLabels,omitempty"`   // host label to priority level, from tracker.priority
	TrackerStatus   map[string]string    `json:"trackerStatus,omitempty"`    // each status moment to the tracker's word, from tracker.status
	StatusOff       bool                 `json:"trackerStatusOff,omitempty"` // tracker.status: off, so f10 writes no status
	TrackerKinds    map[string][]string  `json:"trackerKinds,omitempty"`     // each kind to the labels its new tasks get, from tracker.kinds
	Candidates      facts.Candidates     `json:"candidates,omitzero"`        // the statuses the day's candidates come from, from candidates
	Services        []facts.Service      `json:"services,omitempty"`         // the declared services, settled, from services
	Calendar        *Calendar            `json:"calendar,omitempty"`         // the working days, from workdays and day_starts; none with no calendar
	CreateStatus    string               `json:"createStatus,omitempty"`     // tracker.create's status for every new task
	CreateLabels    []string             `json:"createLabels,omitempty"`     // tracker.create's labels for every new task
	CreateAssignee  string               `json:"createAssignee,omitempty"`   // tracker.create's assignee for every new task
	TitleTemplate   string               `json:"titleTemplate,omitempty"`    // tracker.title, the template task titles are written through
	TasksDir        string               `json:"tasksDir,omitempty"`         // a files tracker's task directory
	Review          facts.Review         `json:"review,omitzero"`            // the remote review's four facts, zero when none is declared
	MergeMethod     string               `json:"mergeMethod,omitempty"`
	Catchup         string               `json:"catchup"`
	CatchupStacked  string               `json:"catchupStacked"`
	Traces          bool                 `json:"traces"`
	Lore            string               `json:"lore"`
	LoreGate        string               `json:"loreGate"`
	StaleAfter      facts.StaleAfter     `json:"staleAfter,omitzero"`
	DriverTimeout   string               `json:"driverTimeout"` // driver_timeout, as a Go duration
	BundleMaxLines  int                  `json:"bundleMaxLines"`
	Flows           map[string]flow.Flow `json:"flows"`
	Untracked       []string             `json:"untracked,omitempty"` // the flows that need no tracker task
	FlowByArea      map[string]string    `json:"flowByArea,omitempty"`
	BatchEnv        []string             `json:"batchEnv,omitempty"`
	Watch           string               `json:"watch"`
	WatchCatchup    bool                 `json:"watchCatchup"`
	WatchCI         bool                 `json:"watchCI"`
	WebFinish       bool                 `json:"webFinish"`
	ReportBack      bool                 `json:"reportBack"`
	Reports         string               `json:"reports"`
	Debug           bool                 `json:"debug"`
	DebugCostly     string               `json:"debugCostly"`
	PaneCommands    string               `json:"paneCommands"`   // panes.commands
	PaneDemoScript  string               `json:"paneDemoScript"` // panes.demo_script
	Edition         string               `json:"edition,omitempty"`
	UpkeepPaths     []string             `json:"upkeepPaths,omitempty"`
	Verify          []facts.VerifyDecl   `json:"verify,omitempty"`
	// Dashboard is the web key as the layers merged it
	Dashboard    dashboard.Decl       `json:"web,omitzero"`
	VerifyOrigin facts.Origin         `json:"verifyOrigin,omitzero"`
	Agents       []runplan.AgentEntry `json:"agents,omitempty"`  // the merged agents map, the user's file under the project's, each key with its origin
	Paces        []PaceEntry          `json:"paces,omitempty"`   // every pace's keys, built-ins under the user's under the project's, each with its origin
	Pace         *PaceEntry           `json:"pace,omitempty"`    // the default pace, when any layer names one
	Ceiling      []PaceEntry          `json:"ceiling,omitempty"` // the project's cap on every pace, a key per entry, except last
	Facts        []Setting            `json:"facts"`             // every typed value with its origin
	Problems     []facts.Problem      `json:"problems,omitempty"`
	Roots        []string             `json:"roots,omitempty"`   // F10_ROOTS; empty means -C takes paths only
	Layers       []Layer              `json:"layers,omitempty"`  // the project.md files, later wins
	Machine      []MachineFile        `json:"machine,omitempty"` // the user's own files, which every project shares
	// Whole is false for a view ForDevice cut
	Whole bool `json:"-"`
	// Entries is every setting of the schema and Marks the files' marks. ForAPI
	// alone fills them, so the command prints neither
	Entries []Entry    `json:"-"`
	Marks   []FileMark `json:"-"`
}

// A Layer is one project.md the project's settings were merged from. File is
// "" for what the edition bakes in, which nobody edits.
type Layer struct {
	Label string `json:"label"`
	File  string `json:"file,omitempty"`
}

// A Setting is a fact with what it is for and the file it is written in.
type Setting struct {
	facts.Fact

	Group string `json:"group,omitempty"` // the subject it is listed under
	About string `json:"about,omitempty"`
	File  string `json:"file,omitempty"` // where it is written, "" for a value no file sets
	// Overridden says the project sets the same key, so a machine file's
	// value is not the one in force there
	Overridden bool `json:"overridden,omitempty"`
	// Withheld says the value stays on this machine. Count is then how many
	// settings of the family were folded into this one, 0 for a single one
	Withheld bool `json:"withheld,omitempty"`
	Count    int  `json:"count,omitempty"`
}

// setting is fact, written in the user's file named or, with file "", in
// one of the project's layers.
func setting(file string, fact facts.Fact, layers []Layer) Setting {
	about, _ := facts.Describe(file, fact.Key)

	return Setting{Fact: fact, Group: about.Section(file != ""), About: about.What, File: fileOf(fact.Origin, layers)}
}

// fileOf is the file an origin's layer is written in.
func fileOf(o facts.Origin, layers []Layer) string {
	if !o.Declared() {
		return ""
	}

	if o.ByUser() {
		return o.Detail
	}

	for _, l := range layers {
		if l.Label == o.Layer {
			return l.File
		}
	}

	return ""
}

// layersOf is the project.md of each layer that has one.
func layersOf(lay *layout.Layout) []Layer {
	var out []Layer

	for _, l := range lay.Layers {
		file := filepath.Join(l.Dir, "project.md")
		if _, err := os.Stat(file); err != nil {
			continue
		}

		if l.Label == edition.BakedLayer {
			file = ""
		}

		out = append(out, Layer{Label: l.Label, File: file})
	}

	return out
}

// withAgents and withPaces list the merged agents map and every pace key,
// the user's file and the built-ins included; facts already holds each as a
// fact and each problem.
func (v *View) withAgents(eff *facts.Effective) {
	for _, key := range slices.Sorted(maps.Keys(eff.Agents)) {
		o := eff.AgentsOrigin[key]
		v.Agents = append(v.Agents, runplan.AgentEntry{Key: key, Value: eff.Agents[key], Origin: o.String()})
	}
}

func (v *View) withPaces(eff *facts.Effective) {
	set := eff.PaceSet

	for _, name := range set.Names() {
		p := set.Paces[name]
		if p.Empty() {
			v.Paces = append(v.Paces, PaceEntry{
				Key: "paces." + name, Value: "(no dials: flows run as declared)", Origin: set.Origins[name],
			})

			continue
		}

		for _, key := range p.Keys() {
			v.Paces = append(v.Paces, PaceEntry{
				Key: "paces." + name + "." + key, Value: p.Shown(key), Origin: set.Origins[name+"."+key],
			})
		}
	}

	if set.Default != "" {
		v.Pace = &PaceEntry{Key: "pace", Value: set.Default, Origin: set.DefaultOrigin}
	}

	for _, key := range set.Ceiling.Keys() {
		v.Ceiling = append(v.Ceiling, PaceEntry{
			Key: "ceiling." + key, Value: set.Ceiling.Shown(key), Origin: set.CeilingOrigins[key],
		})
	}

	if len(set.Except) > 0 {
		v.Ceiling = append(v.Ceiling, PaceEntry{
			Key: "ceiling.except", Value: strings.Join(set.Except, ", "), Origin: set.ExceptOrigin,
		})
	}
}

// A PaceEntry is one pace key with its dials and the layer that set it.
type PaceEntry struct {
	Key    string       `json:"key"` // <pace>.<step>, or pace for the default
	Value  string       `json:"value"`
	Origin facts.Origin `json:"origin"`
}

// Of is the view of the project t names and of this machine, read now.
func Of(ctx context.Context, t *target.Target) *View {
	lay, pb, eff := t.Layout, t.Probes, t.Effective

	v := &View{
		CheckoutRoot:    lay.CheckoutRoot,
		StorageRoot:     lay.StorageRoot.Path(),
		Instructions:    lay.Source,
		NestedIgnored:   lay.NestedIgnored,
		Remote:          pb.RemoteURL,
		PlansDir:        pb.PlansDir,
		Plans:           pb.Plans,
		Fields:          eff.Fields,
		Unrecognized:    eff.Unrecognized,
		Layering:        eff.Layering,
		Visibility:      eff.Visibility,
		Storage:         eff.Storage,
		TrackerKind:     eff.TrackerKind,
		IDPrefix:        eff.IDPrefix,
		IDPrefixOrigin:  eff.IDPrefixOrigin,
		IDPrefixDerived: eff.IDPrefixDerived,
		PriorityLabels:  eff.PriorityLabels,
		TrackerStatus:   eff.TrackerStatus,
		StatusOff:       eff.TrackerStatusOff,
		TrackerKinds:    eff.TrackerKinds,
		Candidates:      eff.Candidates,
		Services:        eff.Services,
		CreateStatus:    eff.CreateStatus,
		CreateLabels:    eff.CreateLabels,
		CreateAssignee:  eff.CreateAssignee,
		TasksDir:        eff.TasksDir,
		TitleTemplate:   string(eff.TitleTemplate),
		Review:          eff.Review,
		MergeMethod:     eff.MergeMethod,
		Catchup:         eff.Catchup,
		CatchupStacked:  eff.CatchupStacked,
		Traces:          eff.Traces,
		Lore:            eff.Lore,
		LoreGate:        eff.LoreGate,
		StaleAfter:      eff.StaleAfter,
		DriverTimeout:   eff.DriverTimeout.String(),
		BundleMaxLines:  eff.BundleMaxLines,
		Flows:           eff.Flows,
		Untracked:       eff.Untracked,
		FlowByArea:      eff.FlowByArea,
		BatchEnv:        eff.BatchEnv,
		Watch:           eff.Watch,
		WatchCatchup:    eff.WatchCatchup,
		WatchCI:         eff.WatchCI,
		WebFinish:       eff.WebFinish,
		ReportBack:      eff.ReportBack,
		Reports:         eff.Reports,
		Debug:           eff.Debug,
		DebugCostly:     eff.DebugCostly,
		PaneCommands:    eff.PaneCommands,
		PaneDemoScript:  eff.PaneDemoScript,
		Edition:         eff.Edition,
		UpkeepPaths:     eff.UpkeepPaths,
		Verify:          eff.Verify,
		Dashboard:       eff.Dashboard,
		VerifyOrigin:    eff.VerifyOrigin,
		Problems:        eff.Problems,
		Roots:           projects.Roots(),
	}

	v.Whole = true
	v.Layers = layersOf(lay)

	for _, f := range eff.Facts {
		v.Facts = append(v.Facts, setting("", f, v.Layers))
	}

	v.Machine = machineFiles(v.Facts, eff.Problems)
	v.withAgents(eff)
	v.withPaces(eff)
	v.withCalendar(ctx, t)

	return v
}
