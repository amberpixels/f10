package facts

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// An About is what a setting is for, the subject it is listed under, and
// what of it leaves this machine.
type About struct {
	Key    string // the setting, or the family a key like `paces.fast.review` is in
	Family bool   // it also describes every key under Key
	Group  string
	What   string // one line, {cli} standing for the command's name
	// Shared lets another device read the value. It is off unless the value is
	// a plain word that names no command, person or path.
	Shared bool
	// NameHidden says the keys under a family are data themselves, such as a
	// group's name, so another device is told only how many there are.
	NameHidden bool
}

// The subjects settings are listed under.
const (
	groupProject = "Project"
	groupTracker = "Tracker"
	groupFlow    = "Flows and paces"
	groupReview  = "Review and merge"
	groupTraces  = "Traces and lore"
	groupDaemon  = "The daemon"
	groupRunning = "What runs beside a task"
	groupWeb     = "The web pages"
)

// projectSettings describes every key of project.md's frontmatter.
var projectSettings = []About{
	{
		Key:    "visibility",
		Group:  groupProject,
		Shared: true,
		What:   "Whether text that leaves this machine may name {cli}",
	},
	{
		Key:    "storage",
		Group:  groupProject,
		Shared: true,
		What:   "Where plans, reviews and verdicts are kept: in the repo or outside it",
	},
	{
		Key:    "layering",
		Group:  groupProject,
		Shared: true,
		What:   "Whether a worktree's own instructions extend the main checkout's or replace them",
	},
	{
		Key:    KeyWorkdays,
		Group:  groupProject,
		Shared: true,
		What:   "The days the project is worked on, which put a date on Now",
	},
	{
		Key:    KeyDayStarts,
		Group:  groupProject,
		Shared: true,
		What:   "When a working day starts: work before it is the day before's",
	},
	{Key: "edition", Group: groupProject, Shared: true, What: "The edition this repo is worked with"},
	{Key: "standup.upkeep", Group: groupProject, What: "Paths that make a commit upkeep when nothing else is in it"},

	{Key: "tracker.kind", Group: groupTracker, Shared: true, What: "Where the tasks live"},
	{Key: "tracker.id", Group: groupTracker, Shared: true, What: "The letters a task's id starts with"},
	{Key: "tracker.title", Group: groupTracker, Shared: true, What: "How a task's title is written on the tracker"},
	{Key: "tracker.priority", Group: groupTracker, Shared: true, What: "The labels that carry each priority"},
	{
		Key:    "tracker.status",
		Family: true,
		Group:  groupTracker,
		Shared: true,
		What:   "The tracker's own word for each moment of a task",
	},
	{Key: "tracker.kinds", Group: groupTracker, Shared: true, What: "The labels a new task of each kind gets"},
	{Key: "tracker.create", Group: groupTracker, Shared: true, What: "The status and labels every new task gets"},
	{
		Key:   "tracker.create.assignee",
		Group: groupTracker,
		What:  "Who every new task goes to when the call names no one",
	},
	{Key: "tracker.dir", Group: groupTracker, What: "The directory the task files are in"},
	{
		Key:    "candidates",
		Family: true,
		Group:  groupTracker,
		Shared: true,
		What:   "Which open tasks the candidates come from, and how many are listed",
	},
	{
		Key:    "stale_after",
		Group:  groupTracker,
		Shared: true,
		What:   "A task older than this is judged before it is planned",
	},
	{
		Key:    "driver_timeout",
		Group:  groupTracker,
		Shared: true,
		What:   "How long one call to the project's tracker driver may take",
	},
	{Key: "report_back", Group: groupTracker, Shared: true, What: "Whether a finished ship is reported on the task"},

	{Key: "flows", Group: groupFlow, Shared: true, What: "The steps a task runs through"},
	{Key: "flow_by_area", Group: groupFlow, Shared: true, What: "The flow a task takes for the area it touches"},
	{Key: "untracked", Group: groupFlow, Shared: true, What: "The flows that need no task on the tracker"},
	{Key: "pace", Group: groupFlow, Shared: true, What: "The pace a run takes when it names none"},
	{Key: "paces", Family: true, Group: groupFlow, Shared: true, What: "How a pace changes a step of the flow"},
	{
		Key:    "ceiling",
		Family: true,
		Group:  groupFlow,
		Shared: true,
		What:   "The most any pace may do, and the paces it leaves out",
	},
	{Key: "agents", Family: true, Group: groupFlow, Shared: true, What: "The agent, model and effort a step runs on"},
	{Key: "debug", Group: groupFlow, Shared: true, What: "Whether a bug is investigated before it is planned"},
	{
		Key:    "debug_costly",
		Group:  groupFlow,
		Shared: true,
		What:   "What an unattended run does with a bug that is costly to reproduce",
	},
	{
		Key:    "bundle_max_lines",
		Group:  groupFlow,
		Shared: true,
		What:   "The most changed lines a proposed bundle may hold",
	},

	{Key: "verify", Group: groupReview, What: "The commands that check a change, each with the paths it covers"},
	{
		Key:    "review",
		Family: true,
		Group:  groupReview,
		What:   "The remote reviewer: who it is, how it is asked and how it answers",
	},
	{Key: "merge_method", Group: groupReview, Shared: true, What: "How a finished task's PR is merged"},
	{Key: "catchup", Group: groupReview, Shared: true, What: "How a branch is brought up to date with its base"},
	{
		Key:    "catchup_stacked",
		Group:  groupReview,
		Shared: true,
		What:   "The same, when the base is another task's branch",
	},

	{Key: "traces", Group: groupTraces, Shared: true, What: "Whether commits and PRs carry each step's mark"},
	{
		Key:    "lore",
		Group:  groupTraces,
		Shared: true,
		What:   "Where decisions and lessons are kept: on this machine or in the repo",
	},
	{
		Key:    "lore_gate",
		Group:  groupTraces,
		Shared: true,
		What:   "What finish does when the lore check fails before a merge",
	},

	{Key: "watch", Group: groupDaemon, Shared: true, What: "What the daemon does for tasks no batch owns"},
	{
		Key:    "watch_catchup",
		Group:  groupDaemon,
		Shared: true,
		What:   "Whether the daemon also brings an open PR up to date",
	},
	{Key: "watch_ci", Group: groupDaemon, Shared: true, What: "Whether the daemon also sends a red PR to its agent"},
	{Key: "reports", Group: groupDaemon, Shared: true, What: "How a batch's end and halts reach you"},
	{Key: "batch_env", Group: groupDaemon, What: "Environment variables a batch passes on besides the usual ones"},

	// a device under `read` already gets these commands from ListServices
	{
		Key:    "services",
		Family: true,
		Group:  groupRunning,
		Shared: true,
		What:   "A command the project runs while a task is worked on",
	},
	{Key: "panes.commands", Group: groupRunning, Shared: true, What: "Where a long command runs"},
	{Key: "panes.demo_script", Group: groupRunning, Shared: true, What: "Where a demo's script is shown"},

	{Key: "web", Family: true, Group: groupWeb, Shared: true, What: "How {cli} web looks in this project"},
	{
		Key:    "web_finish",
		Group:  groupWeb,
		Shared: true,
		What:   "Whether Finish in {cli} web may merge where the ceiling turns finish off",
	},
}

// The user's files beside agents.md, paces.md and inbox.md, which this
// package reads. Each is a name under the user's directory.
const (
	UserBoardFile   = "board.md"
	UserStandupFile = "standup.md"
	UserAtlasFile   = "atlas.md"
	UserRemoteFile  = "remote/config.json"
)

// userSettings describes the keys only a file of the user's holds.
var userSettings = map[string][]About{
	UserInboxFile: {
		{Key: "notify", What: "The command that tells you of an ask, a halt or an end"},
	},
	UserBoardFile: {
		{Key: "groups", Family: true, NameHidden: true, What: "Checkouts and repositories the board reads together"},
		{Key: "repos", What: "Repositories watched with no checkout here"},
		{Key: "people", What: "Who is who on the tracker, the host and in git"},
	},
	UserStandupFile: {
		{Key: "workdays", Shared: true, What: "The days you work"},
		{Key: "groups", Family: true, NameHidden: true, What: "Checkouts a standup reads together"},
	},
	UserAtlasFile: {
		{
			Key:        "projects",
			Family:     true,
			NameHidden: true,
			What:       "What you say about a project: its role, status and links",
		},
	},
	UserRemoteFile: {
		{Key: "enabled", Shared: true, What: "Whether your other devices can reach this machine's daemon"},
		{Key: "port", Shared: true, What: "The port they reach it on"},
		{Key: "mcp", Shared: true, What: "Whether it also serves MCP tools there"},
		{Key: "local_port", Shared: true, What: "The port {cli} web opens on this machine"},
	},
}

// Describe is what is known of key in the user's file named, or in
// project.md when file is "". A key two files share, such as reports, is
// described once, with project.md's. It answers false for a key nobody
// described, which no other device may then read.
func Describe(file, key string) (About, bool) {
	a, ok := describedIn(userSettings[file], key)
	if !ok {
		a, ok = describedIn(projectSettings, key)
	}

	a.What = strings.ReplaceAll(a.What, "{cli}", edition.CLI())

	return a, ok
}

// describedIn is the entry nearest to key: its own, else its family's.
func describedIn(list []About, key string) (About, bool) {
	var (
		best  About
		found bool
	)

	for _, a := range list {
		under := a.Family && strings.HasPrefix(key, a.Key+".")
		if (key == a.Key || under) && len(a.Key) >= len(best.Key) {
			best, found = a, true
		}
	}

	return best, found
}
