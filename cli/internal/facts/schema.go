package facts

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// The schema has one entry per setting. The checks, f10 config and its
// commands read it. The rules between settings stay in the code that
// resolves them.

// A Setting is one key of project.md, or of a file of the user's.
type Setting struct {
	// Key is the setting as its file spells it. A key under it, such as
	// agents.review, is described by the same entry.
	Key   string
	Label string // a few words, for a page
	What  string // one line, {cli} standing for the command's name
	// Group is the section it is listed under in the project's part, and
	// UserGroup in the person's. Part is a title within the section.
	Group, UserGroup, Part string
	Kind                   Kind
	// Default is the value in force when nobody sets one. DefaultNote says
	// it in words, for a default that is no value.
	Default     string
	DefaultNote string

	Project bool   // project.md may set it
	User    string // the user's file that may set it, "" for none
	// ByHand is why no command writes the setting, "" when one does.
	ByHand string
	// Asks holds, for a value that acts with nobody watching, lets a device
	// in or shows in public, what to say before it is set.
	Asks map[string]string

	// Words has each value of a choice in words.
	Words map[string]Word
	Needs *Need
	// NoControl says no page offers a control for it yet, though its kind
	// would have one.
	NoControl bool

	// Shared lets another device read the value. It is off unless the value is
	// a plain word that names no command, person or path.
	Shared bool
	// NameHidden says the keys under a map are data themselves, such as a
	// group's name, so another device is told only how many there are.
	NameHidden bool

	// field is where a setting of one word is kept. The check, the layer
	// merge and the defaults read those through it.
	field func(*Declared) *string
}

// Family says the entry also describes every key under Key.
func (s Setting) Family() bool {
	_, ok := s.Kind.(mapKind)

	return ok
}

// HasControl says one control on a page can hold the setting.
func (s Setting) HasControl() bool {
	shape := s.Kind.Shape()

	return s.ByHand == "" && !s.NoControl && (shape.Single() || shape.Name == shapeCommand)
}

// Section is where the setting is listed, in the person's part or in the
// project's.
func (s Setting) Section(person bool) string {
	if person {
		return s.UserGroup
	}

	return s.Group
}

func wordsOf(names map[TrackerKind]string) map[string]Word {
	out := map[string]Word{}
	for kind, name := range names {
		out[string(kind)] = Word{Label: name}
	}

	return out
}

// The sections settings are listed under, by what a person wants to change.
// The last three are the person's own.
const (
	groupAbout    = "About"
	groupTasks    = "Tasks"
	groupFlow     = "Flow"
	groupSpeed    = "Speed"
	groupReview   = "Review and merge"
	groupAgents   = "Agents"
	groupAway     = "While you are away"
	groupDays     = "Working days"
	groupServers  = "Servers"
	groupAdvanced = "Advanced"
	groupNotify   = "Notifications"
	groupDefaults = "Your defaults"
	groupDevices  = "Other devices"
)

// The titles within a section.
const (
	partCand   = "Candidates"
	partBugs   = "Bugs"
	partLimits = "Limits"
	partShows  = "Where their work shows"
)

// A Word is a value of a choice in words. Line says more about it, where the
// label alone does not.
type Word struct{ Label, Line string }

// daysAnd is the days in words beside the words that stand for them all.
func daysAnd(more map[string]Word) map[string]Word {
	out := maps.Clone(dayWords)
	maps.Copy(out, more)

	return out
}

// A Need is another setting without which this one changes nothing: it has to
// be Is, or anything but Not. Another device is told whether it holds, so it
// names a shared setting.
type Need struct {
	Name    string
	Is, Not string
	Words   string // what to say while it does not hold
}

// Met says the need holds when its setting has value.
func (n Need) Met(value string) bool {
	if n.Is != "" {
		return value == n.Is
	}

	return value != n.Not
}

const watchNeeded = "Counts only while {cli} looks after tasks nobody runs."

var (
	devicesIn = &Need{Name: "remote.enabled", Is: "on", Words: "Counts once your other devices are let in."}

	projectDays = map[string]Word{
		CalendarOn: {Label: "Your working days"}, CalendarOff: {Label: "No working days"},
	}

	dayWords = map[string]Word{
		"mon": {Label: "Mon"}, "tue": {Label: "Tue"}, "wed": {Label: "Wed"}, "thu": {Label: "Thu"},
		"fri": {Label: "Fri"}, "sat": {Label: "Sat"}, "sun": {Label: "Sun"},
	}

	trackerWords = wordsOf(trackerNames)
)

// The user's files beside agents.md, paces.md and inbox.md, which this
// package reads. Each is a name under the user's directory.
const (
	UserBoardFile   = "board.md"
	UserStandupFile = "standup.md"
	UserAtlasFile   = "atlas.md"
	UserRemoteFile  = "remote/config.json"
)

// namePrefix is what a command puts before the keys of a user's file that
// would say nothing alone, such as `port`, or stand in two files.
var namePrefix = map[string]string{
	UserBoardFile: "board.", UserStandupFile: "standup.", UserAtlasFile: "atlas.", UserRemoteFile: "remote.",
}

// Name is the setting as a command takes it.
func (s Setting) Name() string {
	if s.Project || s.Key == KeyWorkdays {
		return s.Key
	}

	return namePrefix[s.User] + s.Key
}

// verify is what is wrong with a one-word setting's value.
func (s Setting) verify(value string) error {
	if k, ok := s.Kind.(wordKind); ok {
		return k.verify(value)
	}

	return nil
}

func listOf(check func(string) error, example string) Kind {
	k := listKind{example: example}
	if check != nil {
		k.check = each(check)
	}

	return k
}

func checkCount(value string) error {
	if n, err := strconv.Atoi(value); err != nil || n < 1 {
		return fmt.Errorf("%q is not a positive number", value)
	}

	return nil
}

func checkPort(value string) error {
	if n, err := strconv.Atoi(value); err != nil || n < 1 || n > maxPort {
		return fmt.Errorf("%q is not a port number", value)
	}

	return nil
}

// Settings is the schema.
var Settings = slices.Concat(projectSettings(), userSettings())

func projectSettings() []Setting {
	kindWords := make([]string, len(TrackerKinds))
	for i, k := range TrackerKinds {
		kindWords[i] = string(k)
	}

	statusWords := mapOf(text("In progress", anyText), nil)
	statusWords.keys, statusWords.word = StatusMoments, "off"

	sizeLabels := mapOf(listKind{example: "size: small"}, nil)
	sizeLabels.keys, sizeLabels.word = trackerdriver.Sizes, "off"

	list := []Setting{
		{
			Key:   "visibility",
			Group: groupAbout,
			Words: map[string]Word{
				"stealth": {Label: "Keep it out"},
				"public":  {Label: "Mention it"},
			},

			Shared:  true,
			Label:   "Name {cli} in public",
			What:    "Whether text that leaves this machine may name {cli}",
			Kind:    oneOf("stealth", "public"),
			Default: "stealth",
			Asks: map[string]string{
				"public": "Commits, PRs and tasks from here on may name {cli}, and others can read them.",
			},
			field: func(d *Declared) *string { return &d.Visibility },
		},
		{
			Key: "storage", Group: groupAdvanced,
			Words: map[string]Word{
				"in-repo":     {Label: "In the repo"},
				"out-of-tree": {Label: "Outside it"},
			},
			Shared: true, Label: "Where plans are kept",
			What:    "Where plans, reviews and verdicts are kept: in the repo or outside it",
			Kind:    oneOf("in-repo", "out-of-tree"),
			Default: "in-repo",
			field:   func(d *Declared) *string { return &d.Storage },
		},
		{
			Key: "layering", Group: groupAdvanced,
			Words: map[string]Word{
				layout.LayeringExtends:  {Label: "Extend them"},
				layout.LayeringReplaces: {Label: "Replace them"},
			},
			Shared: true, Label: "A worktree's own instructions",
			What:    "Whether a worktree's own instructions extend the main checkout's or replace them",
			Kind:    oneOf(layout.LayeringExtends, layout.LayeringReplaces),
			Default: layout.LayeringExtends,
			ByHand:  "only a worktree's own project.md may set it",
			field:   func(d *Declared) *string { return &d.Layering },
		},
		{
			Key: KeyWorkdays, Group: groupDays,
			Words:  daysAnd(projectDays),
			Shared: true, Label: "Working days",
			What:    "The days the project is worked on, which put a date on Now",
			Kind:    daysKind(CalendarOn, CalendarOff),
			Default: CalendarOff,
		},
		{
			Key: KeyDayStarts, Group: groupDays,
			Needs:  &Need{Name: KeyWorkdays, Not: CalendarOff, Words: "Counts once the project has working days."},
			Shared: true, Label: "When a day starts",
			What:    "When a working day starts: work before it is the day before's",
			Kind:    wordKind{name: shapeTime, check: discard(calendar.ParseDayStart), example: "06:00"},
			Default: Calendar{Starts: calendar.DefaultDayStart}.StartsText(),
			field:   func(d *Declared) *string { return &d.DayStarts },
		},
		{
			Key: "edition", Group: groupAdvanced, Shared: true, Label: "Edition",
			What:        "The edition this repo is worked with",
			Kind:        text("acme", checkEdition),
			DefaultNote: "none: no edition claims the repo",
			ByHand:      "it decides what every other setting is checked against",
			field:       func(d *Declared) *string { return &d.Edition },
		},
		{
			Key: "standup.upkeep", Group: groupAdvanced,
			NoControl:   true,
			Label:       "Upkeep paths",
			What:        "Paths that make a commit upkeep when nothing else is in it",
			Kind:        listOf(checkUpkeep, "db/schema.rb"),
			DefaultNote: "lockfiles and generated files only",
		},

		{
			Key: "tracker.kind", Group: groupTasks,
			Words:  trackerWords,
			Shared: true, Label: "Tracker",
			What:        "Where the tasks live",
			Kind:        oneOf(kindWords...),
			DefaultNote: "the code host's issues, or local files with no host",
		},
		{
			Key: "tracker.id", Group: groupTasks, Shared: true, Label: "Task ids",
			What:        "The letters a task's id starts with",
			Kind:        text("ABC-###", checkID),
			DefaultNote: "letters taken from the project's name",
		},
		{
			Key: "tracker.title", Group: groupAdvanced,
			NoControl: true,
			Shared:    true, Label: "Title pattern",
			What:        "How a task's title is written on the tracker",
			Kind:        text("{id}: {title}", checkTitle),
			DefaultNote: "{id}: {title} on GitHub and GitLab, the bare title elsewhere",
		},
		{
			Key: "tracker.priority", Group: groupAdvanced, Shared: true, Label: "Priority labels",
			What:        "The labels that carry each priority",
			Kind:        labelsByKind(trackerdriver.Priorities),
			DefaultNote: "none",
		},
		{
			Key: "tracker.size", Group: groupAdvanced, Shared: true, Label: "Size labels",
			What:        "The labels that carry each size on GitHub or GitLab, or off to keep sizes on this machine",
			Kind:        sizeLabels,
			DefaultNote: "size: small, size: medium, size: large and size: very large",
		},
		{
			Key: "tracker.status", Group: groupTasks, Shared: true, Label: "Statuses",
			What:        "The tracker's own word for each moment of a task",
			Kind:        statusWords,
			DefaultNote: "none: no status is written",
		},
		{
			Key: "tracker.kinds", Group: groupAdvanced, Shared: true, Label: "Kind labels",
			What:        "The labels a new task of each kind gets",
			Kind:        labelsByKind(TaskKinds),
			DefaultNote: "bug, refactor and spike, each its own name",
		},
		{
			Key: "tracker.create", Group: groupTasks, Shared: true, Label: "New tasks",
			What: "The status and labels every new task gets",
			Kind: fields(map[string]Kind{
				"status": text("Todo", anyText), "labels": listOf(nil, "new"), "assignee": assigneeKind(),
			}),
			DefaultNote: "none",
		},
		{
			Key: "tracker.create.assignee", Group: groupTasks, Label: "Who gets a new task",
			What:        "Who every new task goes to when the call names no one",
			Kind:        assigneeKind(),
			DefaultNote: "nobody",
		},
		{
			Key: "tracker.dir", Group: groupAdvanced,
			NoControl:   true,
			Label:       "Task folder",
			What:        "The directory the task files are in",
			Kind:        text("tasks", anyText),
			DefaultNote: "a folder beside the plans",
		},
		{
			Key: "candidates.backlog", Group: groupTasks, Part: partCand, Shared: true, Label: "Backlog statuses",
			What:        "The statuses whose open tasks are the candidates",
			Kind:        listOf(nil, "Todo"),
			DefaultNote: "the tracker's own backlog statuses",
		},
		{
			Key: "candidates.deeper", Group: groupTasks, Part: partCand, Shared: true, Label: "Deeper statuses",
			What:        "The statuses whose tasks are candidates only when tied to open work",
			Kind:        listOf(nil, "Someday"),
			DefaultNote: "the tracker's own later statuses",
		},
		{
			Key: "candidates.limit", Group: groupTasks, Part: partCand, Shared: true, Label: "Candidates listed",
			What:    "How many candidates are listed",
			Kind:    wordKind{name: shapeNumber, check: checkCount, example: "20"},
			Default: "50",
		},
		{
			Key: "stale_after", Group: groupTasks, Part: partCand, Shared: true, Label: "Check an old task first",
			What: "A task older than this is judged before it is planned",
			Kind: wordKind{
				name: shapeDuration, words: []string{"off"}, check: discard(ParseStaleAfter), example: "14d",
			},
			Default: "off",
			field:   func(d *Declared) *string { return &d.StaleAfter },
		},
		{
			Key: "driver_timeout", Group: groupAdvanced, Shared: true, Label: "Tracker driver's limit",
			What:    "How long one call to the project's tracker driver may take",
			Kind:    wordKind{name: shapeDuration, check: discard(ParseDriverTimeout), example: "45s"},
			Default: trackerdriver.DefaultTimeout.String(),
			field:   func(d *Declared) *string { return &d.DriverTimeout },
		},
		{
			Key: "report_back", Group: groupTasks, Shared: true, Label: "Report on the task",
			What:    "Whether a finished ship is reported on the task",
			Kind:    onOff(),
			Default: "on",
			field:   func(d *Declared) *string { return &d.ReportBack },
		},

		{
			Key:    "flows",
			Group:  groupFlow,
			Shared: true,
			Label:  "Flows",
			What:   "The steps a task runs through",
			Kind: mapOf(
				newFlowKind(),
				func(name string) error { return flowNameMistakes(name).orNil() },
			),
			DefaultNote: "default: " + DefaultFlow,
		},
		{
			Key: "flow_by_area", Group: groupFlow, Shared: true, Label: "Flow by area",
			What:        "The flow a task takes for the area it touches",
			Kind:        mapOf(text("default", anyText), nil),
			DefaultNote: "the default flow for every task",
		},
		{
			Key: "untracked", Group: groupFlow,
			NoControl: true,
			Shared:    true, Label: "Flows with no task",
			What:        "The flows that need no task on the tracker",
			Kind:        listOf(nil, "local"),
			DefaultNote: "none",
		},
		{
			Key: "pace", User: UserPacesFile, Group: groupSpeed, UserGroup: groupDefaults, Shared: true, Label: "Speed",
			What:    "The pace a run takes when it names none",
			Kind:    text("fast", checkPaceName),
			Default: DefaultPaceName,
			field:   func(d *Declared) *string { return &d.Pace },
		},
		{
			Key:         "paces",
			User:        UserPacesFile,
			Group:       groupSpeed,
			UserGroup:   groupDefaults,
			Shared:      true,
			Label:       "Speeds",
			What:        "How a pace changes a step of the flow",
			Kind:        mapOf(paceKind(), checkPaceName),
			DefaultNote: "the built-in ones",
		},
		{
			Key: "ceiling", Group: groupSpeed, Part: partLimits, Shared: true, Label: "The most a speed may do",
			What:        "The most any pace may do, and the paces it leaves out",
			Kind:        ceilingKind(),
			DefaultNote: "none",
		},
		{
			Key:         "agents",
			User:        UserAgentsFile,
			Group:       groupAgents,
			UserGroup:   groupDefaults,
			Shared:      true,
			Label:       "Models",
			What:        "The agent, model and effort a step runs on",
			Kind:        agentsKind(),
			DefaultNote: "the agent's own default",
		},
		{
			Key: "debug", Group: groupFlow, Part: partBugs, Shared: true, Label: "Investigate a bug first",
			What:    "Whether a bug is investigated before it is planned",
			Kind:    onOff(),
			Default: "on",
			field:   func(d *Declared) *string { return &d.Debug },
		},
		// skip unless declared: a driven question about cost would stall the drive
		{
			Key: "debug_costly", Group: groupFlow, Part: partBugs,
			Needs: &Need{Name: "debug", Is: "on", Words: "Counts only while a bug is investigated first."},
			Words: map[string]Word{
				"skip":      {Label: "Plan from the code", Line: "It is diagnosed by reading, and the plan says so"},
				"reproduce": {Label: "Reproduce it", Line: "Whatever it takes"},
				"ask":       {Label: "Ask me", Line: "The run waits for your answer"},
			},
			Shared: true, Label: "A bug costly to reproduce",
			What:    "What an unattended run does with a bug that is costly to reproduce",
			Kind:    oneOf("ask", "skip", "reproduce"),
			Default: "skip",
			field:   func(d *Declared) *string { return &d.DebugCostly },
		},
		{
			Key: "bundle_max_lines", Group: groupAdvanced, Shared: true, Label: "Largest bundle",
			What:    "The most changed lines a proposed bundle may hold",
			Kind:    wordKind{name: shapeNumber, check: discard(ParseBundleMaxLines), example: "300"},
			Default: strconv.Itoa(DefaultBundleMaxLines),
			field:   func(d *Declared) *string { return &d.BundleMaxLines },
		},

		{
			Key: "verify", Group: groupReview, Label: "Checks",
			What:        "The commands that check a change, each with the paths it covers",
			Kind:        checksKind(),
			DefaultNote: "the Verify section, run whole",
		},
		{
			Key: "review", Group: groupReview, Label: "Remote reviewer",
			What: "The remote reviewer: who it is, how it is asked and how it answers",
			Kind: fields(map[string]Kind{
				"reviewer": text("bot `claude[bot]`", anyText), "arrives": text("issue comment", anyText),
				"trigger": text("automatic", anyText), "done": text("posted", anyText),
				"settled": text("reaction `rocket`", anyText),
			}),
			DefaultNote: "from a review workflow, else none",
		},
		{
			Key: "merge_method", Group: groupReview,
			Words: map[string]Word{
				"squash": {Label: "Squash"},
				"merge":  {Label: "Merge"},
				"rebase": {Label: "Rebase"},
			},
			Shared: true, Label: "How a PR is merged",
			What:        "How a finished task's PR is merged",
			Kind:        oneOf("squash", "merge", "rebase"),
			DefaultNote: "the method the repo allows, else squash",
			field:       func(d *Declared) *string { return &d.MergeMethod },
		},
		{
			Key: "catchup", Group: groupReview,
			Words: map[string]Word{
				"rebase": {Label: "Rebase"},
				"merge":  {Label: "Merge"},
				"off":    {Label: "Never"},
			},
			Shared: true, Label: "How a branch catches up",
			What:    "How a branch is brought up to date with its base",
			Kind:    oneOf("rebase", "merge", "off"),
			Default: "rebase",
			field:   func(d *Declared) *string { return &d.Catchup },
		},
		// a stacked base is merged unless the project takes the replay a rebase risks
		{
			Key: "catchup_stacked", Group: groupReview,
			Words: map[string]Word{
				"merge":  {Label: "Merge"},
				"rebase": {Label: "Rebase"},
			},
			Shared: true, Label: "How a stacked branch catches up",
			What:    "The same, when the base is another task's branch",
			Kind:    oneOf("merge", "rebase"),
			Default: "merge",
			field:   func(d *Declared) *string { return &d.CatchupStacked },
		},

		{
			Key: "traces", Group: groupReview, Shared: true, Label: "Marks on commits and PRs",
			What:    "Whether commits and PRs carry each step's mark",
			Kind:    onOff(),
			Default: "off",
			field:   func(d *Declared) *string { return &d.Traces },
		},
		{
			Key: "lore", Group: groupAdvanced,
			Words: map[string]Word{
				"local":     {Label: "On this machine"},
				"committed": {Label: "Committed"},
			},
			Shared: true, Label: "Where lore is kept",
			What:    "Where decisions and lessons are kept: on this machine or in the repo",
			Kind:    oneOf("local", "committed"),
			Default: "local",
			field:   func(d *Declared) *string { return &d.Lore },
		},
		{
			Key: "lore_gate", Group: groupReview,
			Words: map[string]Word{
				"warn":  {Label: "Warn"},
				"block": {Label: "Block"},
			},
			Shared: true, Label: "A failing lore check",
			What:    "What finish does when the lore check fails before a merge",
			Kind:    oneOf("warn", "block"),
			Default: "warn",
			field:   func(d *Declared) *string { return &d.LoreGate },
		},

		{
			Key:   "watch",
			Group: groupAway,
			Words: map[string]Word{
				"finish": {
					Label: "Finish the task",
					Line:  "Once its PR is merged. Closes it and removes its worktree, when nothing is unsaved",
				},
				"report": {Label: "Tell me", Line: "You finish it"},
				"off":    {Label: "Nothing", Line: "{cli} does not look"},
			},

			Shared:  true,
			Label:   "Tasks nobody runs",
			What:    "What the daemon does for tasks no batch owns",
			Kind:    oneOf("report", "finish", "off"),
			Default: "finish",
			Asks: map[string]string{
				"finish": "The daemon will finish a task by itself once its PR is merged, and remove its worktree.",
			},
			field: func(d *Declared) *string { return &d.Watch },
		},
		// off unless declared: an unattended catchup pushed with a lease is the
		// riskiest thing the watcher does
		{
			Key: "watch_catchup", Group: groupAway,
			Needs:  &Need{Name: "watch", Not: "off", Words: watchNeeded},
			Shared: true, Label: "Keep open PRs up to date",
			What:    "Whether the daemon also brings an open PR up to date",
			Kind:    onOff(),
			Default: "off",
			Asks:    map[string]string{"on": "The daemon will merge or rebase open PRs by itself, and push them."},
			field:   func(d *Declared) *string { return &d.WatchCatchup },
		},
		// off by default, since an unattended agent would commit and push a fix
		{
			Key: "watch_ci", Group: groupAway,
			Needs:  &Need{Name: "watch", Not: "off", Words: watchNeeded},
			Shared: true, Label: "Fix failed checks",
			What:    "Whether the daemon also sends a red PR to its agent",
			Kind:    onOff(),
			Default: "off",
			Asks:    map[string]string{"on": "An agent will fix a red PR by itself, and push the fix."},
			field:   func(d *Declared) *string { return &d.WatchCI },
		},
		// status unless declared: a prompt typed into a pane starts a turn there
		{
			Key: "reports", User: UserInboxFile, Group: groupAway, UserGroup: groupNotify,
			Words: map[string]Word{
				ReportsStatus: {Label: "Show it on the status line", Line: "And notify only when something stopped"},
				ReportsNotify: {Label: "Always notify"},
				ReportsPane:   {Label: "Write it into the conversation that started it"},
			},
			Shared: true, Label: "When a run ends or stops",
			What:    "How a batch's end and halts reach you",
			Kind:    oneOf(ReportModes...),
			Default: ReportsStatus,
			field:   func(d *Declared) *string { return &d.Reports },
		},
		{
			Key: "batch_env", Group: groupAdvanced,
			NoControl:   true,
			Label:       "Extra variables",
			What:        "Environment variables a batch passes on besides the usual ones",
			Kind:        listOf(checkEnvKey, "MY_KEY"),
			DefaultNote: "the usual ones only",
		},

		// a device under `read` already gets these commands from ListServices
		{
			Key: "services", Group: groupServers, Shared: true, Label: "Servers",
			What:        "A command the project runs while a task is worked on",
			Kind:        mapOf(serviceKind(), checkServiceName),
			DefaultNote: "none",
		},
		// background and chat answer exit 3, the same as a host with no panes
		{
			Key: "panes.commands", Group: groupAgents, Part: partShows,
			Words: map[string]Word{
				PanePane:       {Label: "Beside the agent"},
				PaneBackground: {Label: "Out of sight"},
			},
			Shared: true, Label: "Where a long command runs",
			What:    "Where a long command runs",
			Kind:    oneOf(PanePane, PaneBackground),
			Default: PanePane,
			field:   func(d *Declared) *string { return &d.Panes.Commands },
		},
		{
			Key: "panes.demo_script", Group: groupAgents, Part: partShows,
			Words: map[string]Word{
				PanePane:  {Label: "Beside the agent"},
				PanePopup: {Label: "In a popup"},
				PaneChat:  {Label: "In the chat"},
			},
			Shared: true, Label: "Where a demo's script shows",
			What:    "Where a demo's script is shown",
			Kind:    oneOf(PanePane, PanePopup, PaneChat),
			Default: PanePane,
			field:   func(d *Declared) *string { return &d.Panes.DemoScript },
		},

		{
			Key: "web.theme.colors", Group: groupAdvanced, Shared: true, Label: "Colours",
			What:        "The colours of {cli} web in this project",
			Kind:        mapOf(text("#336699", anyText), nil),
			DefaultNote: "the usual look",
		},
		{
			Key: "web.theme.dark", Group: groupAdvanced, Shared: true, Label: "Colours in the dark",
			What:        "The colours of {cli} web in this project when it is dark",
			Kind:        mapOf(text("#336699", anyText), nil),
			DefaultNote: "the usual look",
		},
		{
			Key: "web.theme.fonts", Group: groupAdvanced, Shared: true, Label: "Fonts",
			What:        "The fonts of {cli} web in this project",
			Kind:        mapOf(text("body.woff2", anyText), nil),
			DefaultNote: "the usual look",
		},
		// any value loads: a logo that is missing or of the wrong kind is a
		// problem f10 web reports, never a refused project.md
		{
			Key: "web.theme.logo", Group: groupAdvanced,
			NoControl: true,
			Shared:    true, Label: "Logo",
			What:        "The logo {cli} web shows in this project",
			Kind:        text("logo.svg", anyText),
			DefaultNote: "none",
			field:       func(d *Declared) *string { return &d.Dashboard.Theme.Logo },
		},
		{
			Key: "web.pages", Group: groupAdvanced, Shared: true, Label: "What the pages show",
			What:        "The blocks a page of {cli} web shows in this project, and its own template",
			Kind:        pagesKind(),
			DefaultNote: "every page as it comes",
		},
		// off unless declared: under a ceiling with finish off only a person
		// merges, and the project says whether a click in f10 web is that person
		{
			Key:   "web_finish",
			Group: groupSpeed,
			Part:  partLimits,
			Needs: &Need{
				Name:  "ceiling.finish",
				Is:    "off",
				Words: "Counts only while no speed may finish a task by itself (ceiling.finish is off).",
			},
			Shared:  true,
			Label:   "Finish from the page",
			What:    "Whether Finish in {cli} web may merge where the ceiling turns finish off",
			Kind:    onOff(),
			Default: "off",
			field:   func(d *Declared) *string { return &d.WebFinish },
		},
	}

	for i := range list {
		list[i].Project = true
	}

	return list
}

// assigneeKind leaves what one tracker alone refuses to the resolved check.
func assigneeKind() Kind {
	return text(AssigneeMe, func(who string) error {
		return joined(TrackerDecl{Create: CreateDecl{Assignee: who}}.checkCreate(), assigneeKey)
	})
}

// userSettings are the keys only a file of the user's holds.
func userSettings() []Setting {
	groups := func(file, what string) Setting {
		return Setting{
			Key: "groups", User: file, UserGroup: groupAdvanced, NameHidden: true, Label: "Groups", What: what,
			Kind:        mapOf(listOf(nil, "~/code/acme/*"), nil),
			DefaultNote: "none",
		}
	}

	return []Setting{
		{
			Key: "notify", User: UserInboxFile, UserGroup: groupNotify, Label: "Notification command",
			What:        "The command that tells you of an ask, a halt or an end",
			Kind:        command(),
			DefaultNote: "a desktop notification",
		},
		groups(UserBoardFile, "Checkouts and repositories the board reads together"),
		{
			Key: "repos", User: UserBoardFile, UserGroup: groupAdvanced, Label: "Watched repositories",
			What:        "Repositories watched with no checkout here",
			Kind:        yamlOf("repositories", "[github.com/acme/widgets]"),
			DefaultNote: "none",
		},
		{
			Key: "people", User: UserBoardFile, UserGroup: groupAdvanced, Label: "Who is who",
			What:        "Who is who on the tracker, the host and in git",
			Kind:        yamlOf("people", "[{name: ann, host: annl}]"),
			DefaultNote: "none",
		},
		{
			Key: KeyWorkdays, User: UserStandupFile, UserGroup: groupDefaults,
			Words:  dayWords,
			Shared: true, Label: "Your working days",
			What:    "The days you work",
			Kind:    daysKind(),
			Default: calendar.DefaultWorkdays().String(),
		},
		groups(UserStandupFile, "Checkouts a standup reads together"),
		{
			Key: "projects", User: UserAtlasFile, UserGroup: groupAdvanced, NameHidden: true, Label: "Projects",
			What:        "What you say about a project: its role, status and links",
			Kind:        mapOf(yamlOf("project", "{role: the API, status: active}"), nil),
			DefaultNote: "nothing said",
		},
		{
			Key:       "enabled",
			User:      UserRemoteFile,
			UserGroup: groupDevices,
			Shared:    true,
			Label:     "Let your other devices in",
			What:      "Whether your other devices can reach this machine's daemon",
			Kind:      onOff(),
			Default:   "off",
			Asks:      map[string]string{"on": "Your other devices will reach this machine's daemon with a token."},
		},
		{
			Key: "port", User: UserRemoteFile, UserGroup: groupDevices,
			Needs:  devicesIn,
			Shared: true, Label: "Port for your devices",
			What:    "The port they reach it on",
			Kind:    wordKind{name: shapeNumber, check: checkPort, example: "7410"},
			Default: "7410",
		},
		{
			Key: "mcp", User: UserRemoteFile, UserGroup: groupDevices,
			Needs:  devicesIn,
			Shared: true, Label: "Tools over MCP",
			What:    "Whether it also serves MCP tools there",
			Kind:    onOff(),
			Default: "off",
			Asks:    map[string]string{"on": "A device with a token will also be able to use {cli} as MCP tools."},
		},
		{
			Key: "local_port", User: UserRemoteFile, UserGroup: groupDevices, Shared: true, Label: "Port of {cli} web",
			What:    "The port {cli} web opens on this machine",
			Kind:    wordKind{name: shapeNumber, check: checkPort, example: "7411"},
			Default: "7411",
		},
	}
}

// Describe is what is known of key in the user's file named, or in
// project.md when file is "". A key two files share, such as reports, is
// described once, with project.md's. It answers false for a key nobody
// described, which no other device may then read.
func Describe(file, key string) (Setting, bool) {
	s, _, ok := nearest(key, func(s Setting) bool { return file != "" && !s.Project && s.User == file })
	if !ok {
		s, _, ok = nearest(key, func(s Setting) bool { return s.Project })
	}

	return s.named(), ok
}

// named is the setting with the command's name in its texts.
func (s Setting) named() Setting {
	name := func(text string) string { return strings.ReplaceAll(text, "{cli}", edition.CLI()) }
	s.Label, s.What = name(s.Label), name(s.What)

	if s.Asks != nil {
		asks := map[string]string{}
		for value, words := range s.Asks {
			asks[value] = name(words)
		}

		s.Asks = asks
	}

	if s.Words != nil {
		words := map[string]Word{}
		for value, w := range s.Words {
			words[value] = Word{Label: name(w.Label), Line: name(w.Line)}
		}

		s.Words = words
	}

	if s.Needs != nil {
		needs := *s.Needs
		needs.Words = name(needs.Words)
		s.Needs = &needs
	}

	return s
}

// nearest is the entry closest to key among those that pass: its own, else
// the map it is in, with the rest of the key.
func nearest(key string, pass func(Setting) bool) (Setting, string, bool) {
	var (
		best  Setting
		found bool
	)

	for _, s := range Settings {
		if !pass(s) || key != s.Key && (!s.Family() || !strings.HasPrefix(key, s.Key+".")) {
			continue
		}

		if !found || len(s.Key) > len(best.Key) {
			best, found = s, true
		}
	}

	return best, strings.TrimPrefix(strings.TrimPrefix(key, best.Key), "."), found
}

// A Place is one setting as a command names it: agents.review is the key
// review of agents.
type Place struct {
	Setting

	Named string   // as it was typed
	Path  []string // the keys down to the value, in its file
	Kind  Kind     // what the value there holds
	// File is the user's file it is in, "" for project.md
	File string
}

// Dotted is the path as f10 config prints it.
func (p Place) Dotted() string { return strings.Join(p.Path, ".") }

// Find is the setting a command names, in the user's file when user is set
// and in project.md when it is not. A setting only one of them holds is
// found there, unless user asks for the other.
func Find(name string, user bool) (Place, error) {
	name = strings.TrimSpace(name)
	inProject := func(s Setting) bool { return s.Project }

	if top, _, _ := strings.Cut(name, "."); retiredKeys[top] != "" {
		return Place{}, errors.New(top + " is retired: " + retiredKeys[top])
	}

	s, rest, ok := nearest(name, inProject)

	switch {
	case ok && !user:
		return s.place(name, rest, "")
	case ok && s.User != "":
		return s.place(name, rest, s.User)
	}

	if !ok || s.Key == KeyWorkdays {
		for file, prefix := range namePrefix {
			key, cut := strings.CutPrefix(name, prefix)
			if !cut && name != KeyWorkdays {
				continue
			}

			if u, rest, ok := nearest(key, func(s Setting) bool { return !s.Project && s.User == file }); ok {
				return u.place(name, rest, file)
			}
		}

		if u, rest, ok := nearest(name, func(s Setting) bool { return !s.Project && namePrefix[s.User] == "" }); ok {
			return u.place(name, rest, u.User)
		}
	}

	if ok {
		return Place{}, fmt.Errorf("%s is the project's to set: leave out --global", name)
	}

	return Place{}, unknownName(name)
}

// place goes down from the setting to the key under it that rest names.
func (s Setting) place(name, rest, file string) (Place, error) {
	s = s.named()
	p := Place{Setting: s, Named: name, Kind: s.Kind, File: file, Path: strings.Split(s.Key, ".")}

	for rest != "" {
		m, ok := p.Kind.(mapKind)
		if !ok {
			return Place{}, fmt.Errorf("%s: %s holds one value, with no %s under it", name, p.Dotted(), rest)
		}

		key := rest
		rest = ""

		// a map of maps takes one key at a time. The last map takes all that
		// is left, since a key such as plan.bug has a dot of its own
		if first, after, more := strings.Cut(key, "."); more {
			if _, deeper := m.each(first).(mapKind); deeper {
				key, rest = first, after
			}
		}

		kind, err := m.entry(key)
		if err != nil {
			return Place{}, fmt.Errorf("%s: %w", p.Dotted(), err)
		}

		p.Kind, p.Path = kind, append(p.Path, key)
	}

	return p, nil
}

// PathIn is the path as root spells it. A step under a pace or the ceiling
// reads in any case, and every other key only as it is written.
func (p Place) PathIn(root *yaml.Node) []string {
	last := len(p.Path) - 1
	step := p.Path[0] == "paces" && last == 2 || p.Path[0] == "ceiling" && last == 1

	if !step || yamledit.Lookup(root, p.Path) != nil {
		return p.Path
	}

	above := yamledit.Lookup(root, p.Path[:last])
	if above == nil || above.Kind != yaml.MappingNode {
		return p.Path
	}

	for i := 0; i < len(above.Content); i += 2 {
		if key := above.Content[i].Value; strings.EqualFold(strings.TrimSpace(key), p.Path[last]) {
			return append(slices.Clone(p.Path[:last]), key)
		}
	}

	return p.Path
}

func unknownName(name string) error {
	top, _, _ := strings.Cut(name, ".")

	// the closest sort of likeness that finds one
	for _, like := range []func(have string) bool{
		func(have string) bool {
			return strings.HasSuffix(have, "."+name) || strings.HasSuffix(have, "."+top) || strings.HasPrefix(have, name+".")
		},
		func(have string) bool { return distance(have, name) <= 2 },
		func(have string) bool { return strings.Contains(have, name) || strings.HasPrefix(have, top+".") },
	} {
		var near []string

		for _, s := range Settings {
			if like(s.Name()) {
				near = append(near, s.Name())
			}
		}

		if len(near) > 0 {
			return fmt.Errorf("no setting is named %q; near it: %s", name, strings.Join(near, ", "))
		}
	}

	return fmt.Errorf("no setting is named %q; `%s config` lists them", name, edition.CLI())
}

// distance is how many letters to change, add or drop to make a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}

	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1

		for j := range len(b) {
			cost := diagonal
			if a[i] != b[j] {
				cost = 1 + min(diagonal, row[j], row[j+1])
			}

			diagonal, row[j+1] = row[j+1], cost
		}
	}

	return row[len(b)]
}

// wordSettings are the settings of one word, which are kept in a field.
func wordSettings() []Setting { return words }

var words = slices.DeleteFunc(slices.Clone(Settings), func(s Setting) bool { return s.field == nil })

// wordNamed is the one-word setting called key. A key the schema lacks is
// a programming error.
func wordNamed(key string) Setting {
	for _, s := range words {
		if s.Key == key {
			return s
		}
	}

	panic("facts: no one-word setting " + key)
}
