// Package layers holds the module's import rule: every package has a rank,
// and a package imports only packages of a lower rank, so feature groups
// cannot depend on each other in cycles. The table is the architecture; a
// change to it is a design change. Its tests also hold the package comment
// rule: the comment lives in <pkg>.go or doc.go, a binary's in main.go.
package layers

import (
	"fmt"
	"sort"
	"strings"
)

// A Rule ranks every package at or below Prefix, a path relative to the
// module root. Peers lets packages of that rank import each other, which the
// domain packages need and Go's own cycle check keeps acyclic. Exact ranks
// Prefix alone, and every package below it then needs a rule of its own, so
// a new one is never ranked by a broader rule by accident.
type Rule struct {
	Prefix string
	Rank   int
	Peers  bool
	Exact  bool
}

// Table ranks the module, inner to outer; the longest matching prefix wins.
var Table = []Rule{
	// the API's generated messages and stubs, which import only each other
	{Prefix: "gen", Rank: -4, Peers: true},
	// leaves: text, files, git, the shell and the terminal, which read no
	// project state, so nothing of the domain may reach into them
	{Prefix: "internal/textx", Rank: -2},
	{Prefix: "internal/fsx", Rank: -3},      // stdlib only, so gitx and the edition build share its file tests
	{Prefix: "internal/taskid", Rank: -3},   // the id's grammar, which the notation builds its patterns from
	{Prefix: "internal/notation", Rank: -2}, // how start's command line spells an entry, no I/O
	{Prefix: "internal/shell", Rank: -2},
	{Prefix: "internal/gitx", Rank: -2},
	{Prefix: "internal/flock", Rank: -2},
	{Prefix: "internal/seam", Rank: -3},          // the test swap, which every package's tests may import
	{Prefix: "internal/gitx/gitxtest", Rank: -3}, // test repos, gitx's own tests included
	{Prefix: "internal/testenv", Rank: -3},       // the hermetic test environment, for every package's tests
	{Prefix: "internal/buildinfo", Rank: -2},
	{Prefix: "internal/calendar", Rank: -2},
	{Prefix: "internal/mdline", Rank: -2},
	{Prefix: "internal/auditreport", Rank: -2}, // an audit report cut into findings, no I/O
	{Prefix: "internal/callout", Rank: -2},     // a rewritten task's original text, no I/O
	{Prefix: "internal/reflink", Rank: -2},     // first-mention task links, no I/O
	{Prefix: "internal/tasktitle", Rank: -2},
	{Prefix: "internal/flow", Rank: -2},
	{Prefix: "internal/trace", Rank: -2},
	{Prefix: "internal/agentctl", Rank: -2},
	{Prefix: "internal/images", Rank: -2},
	{Prefix: "internal/projects", Rank: -2},
	{Prefix: "internal/edition", Rank: -2},   // the build and the name a process runs under, no project state
	{Prefix: "internal/driveplan", Rank: -1}, // the drive proposal's rules, no I/O, spelt through notation
	{Prefix: "internal/skillargs", Rank: -1}, // a skill's argument as typed, which the preamble and the seed share
	{Prefix: "internal/ui", Rank: -1},
	{Prefix: "internal/tasktree", Rank: -1},
	{Prefix: "internal/trackerdriver", Rank: -1}, // imports shell
	{
		Prefix: "internal/mcp",
		Rank:   -1,
	}, // the generated MCP tools served over any HTTP client; knows no tokens

	// the domain packages, which Go's own cycle check keeps acyclic
	{Prefix: "internal", Rank: 0, Peers: true},
	{Prefix: "internal/layers", Rank: 0, Peers: true},
	{Prefix: "internal/target", Rank: 1},
	{Prefix: "internal/render", Rank: 2, Peers: true},
	{Prefix: "internal/hostops", Rank: 2, Peers: true},
	{Prefix: "internal/tasksource", Rank: 2, Peers: true},
	{Prefix: "internal/stack", Rank: 2, Peers: true},
	{Prefix: "internal/worktree", Rank: 2, Peers: true},
	{Prefix: "internal/archive", Rank: 2, Peers: true},
	// the registry of the files kept for a task
	{Prefix: "internal/taskfiles", Rank: 2, Peers: true},
	{Prefix: "internal/explain", Rank: 2, Peers: true},  // the file an explain is saved in
	{Prefix: "internal/records", Rank: 2, Peers: true},  // the saved explains and audits, listed and opened
	{Prefix: "internal/auditmap", Rank: 2, Peers: true}, // an audit's window and what it holds
	{Prefix: "internal/skillrun", Rank: 2, Peers: true}, // a skill started with no task: its record and where it stands
	{Prefix: "internal/runplan", Rank: 2, Peers: true},
	{Prefix: "internal/reviews", Rank: 2, Peers: true},
	{Prefix: "internal/scope", Rank: 2, Peers: true},
	{Prefix: "internal/settings", Rank: 2, Peers: true}, // the config view, which the command and the API share
	{Prefix: "internal/launch", Rank: 2, Peers: true},
	{Prefix: "internal/drivectl", Rank: 2, Peers: true},
	{Prefix: "internal/asknotify", Rank: 2, Peers: true},
	// the daemon's delivery router: ledger events to agent panes
	{Prefix: "internal/deliver", Rank: 2, Peers: true},
	// the agents core and its agents.v1 handlers: the only door to Herdr
	{Prefix: "internal/agents", Rank: 2, Peers: true},
	{Prefix: "internal/statusview", Rank: 2, Peers: true},
	// what a command printed, carried across the API, and the client every
	// control-plane command calls it through
	{Prefix: "internal/preamble", Rank: 2},
	// the project load, which the preamble verb, `agents` and `config verify` share
	{Prefix: "internal/projectload", Rank: 2, Peers: true},
	{Prefix: "internal/printed", Rank: 2, Peers: true},
	{Prefix: "internal/apiclient", Rank: 2, Peers: true},
	{Prefix: "internal/testkit", Rank: 2, Peers: true}, // the fakes, which swap seams in the services above
	{Prefix: "internal/command", Rank: 2, Peers: true, Exact: true},
	{Prefix: "internal/command/records", Rank: 2, Peers: true}, // list and show, which explain and audit both offer

	// leaf commands: nothing but services below them
	{Prefix: "internal/command/trace", Rank: 3},
	{Prefix: "internal/command/lore", Rank: 3},
	{Prefix: "internal/command/edition", Rank: 3},
	{Prefix: "internal/command/ledger", Rank: 3},
	{Prefix: "internal/command/preamble", Rank: 3},
	{Prefix: "internal/command/state", Rank: 3},
	{Prefix: "internal/command/hook", Rank: 3},
	{Prefix: "internal/command/inbox", Rank: 3},
	{Prefix: "internal/command/stats", Rank: 3},
	{Prefix: "internal/command/history", Rank: 3},
	{Prefix: "internal/command/pane", Rank: 3},
	{Prefix: "internal/command/service", Rank: 3},
	{Prefix: "internal/command/skill", Rank: 3},
	{Prefix: "internal/command/lab", Rank: 3},
	{Prefix: "internal/command/workbook", Rank: 3},
	{Prefix: "internal/command/explain", Rank: 3},
	{Prefix: "internal/command/audit", Rank: 3},
	{Prefix: "internal/command/atlas", Rank: 3},
	{Prefix: "internal/command/remote", Rank: 3},
	{Prefix: "internal/command/web", Rank: 3},
	{Prefix: "internal/command/now", Rank: 3},
	{Prefix: "internal/command/bundle", Rank: 4}, // prints a member's sign-off as the Day's text does
	{Prefix: "internal/command/mcp", Rank: 3},

	// the commands that read a task, its request, the config and the board
	{Prefix: "internal/command/task", Rank: 4},
	{Prefix: "internal/command/pr", Rank: 4},
	{Prefix: "internal/command/refs", Rank: 4},
	{Prefix: "internal/command/review", Rank: 4},
	// ship's flow one unit at a time, whose flags config's flow next parses.
	// It writes the badge through command/state, so it ranks as a command
	{Prefix: "internal/command/flownext", Rank: 4},
	{Prefix: "internal/command/config", Rank: 5},
	{Prefix: "internal/command/standup", Rank: 4},
	{Prefix: "internal/command/board", Rank: 4},

	// a project's board and its task writes, which the board and task
	// commands and the API share
	{Prefix: "internal/board", Rank: 3},
	{Prefix: "internal/taskwrite", Rank: 3},
	{Prefix: "internal/explainrun", Rank: 4}, // the explains the daemon runs a model for
	// the status moments f10 writes onto a tracker, through tasksource
	{Prefix: "internal/taskstatus", Rank: 3},

	// finish, start (which sweeps finished tasks), then the drive over both;
	// each command sits just above the core it parses flags for
	{Prefix: "internal/finish", Rank: 5},
	{Prefix: "internal/finish/finishtest", Rank: 6}, // the janitor fixture, for finish's and the drive's tests
	{Prefix: "internal/command/finish", Rank: 6},
	{Prefix: "internal/start", Rank: 7},
	{Prefix: "internal/command/start", Rank: 8},
	{Prefix: "internal/drive", Rank: 9},
	{Prefix: "internal/api", Rank: 10}, // the f10.v1 handlers, over start, finish, the board and the drive records
	{Prefix: "internal/command/drive", Rank: 10},
	// status --follow follows running batches as a start does, over the drive
	{Prefix: "internal/command/status", Rank: 10},
	{Prefix: "internal/command/daemon", Rank: 11},

	{Prefix: "cmd/f10", Rank: 12},
	{Prefix: "cmd/f10eval", Rank: 12},
	{Prefix: "cmd/protoc-gen-f10-mcp", Rank: 12}, // the buf plugin that writes gen/mcptools
}

// A Violation is one import the table forbids, or a package it does not rank.
type Violation struct {
	From, To string
	Why      string
}

func (v Violation) String() string {
	if v.To == "" {
		return v.From + ": " + v.Why
	}

	return v.From + " imports " + v.To + ": " + v.Why
}

// commandRoot holds the commands, which parse flags and print: only another
// command or a binary may import one, so a service never depends on a flag.
const commandRoot = "internal/command"

// Check returns every violation in imports, a map from each module package,
// relative to the module root, to the module packages it imports.
func Check(imports map[string][]string, table []Rule) []Violation {
	var out []Violation

	for from, tos := range imports {
		fr, ok := RankOf(from, table)
		if !ok || underExact(from, fr, table) {
			out = append(out, Violation{From: from, Why: "no rank in the layers table"})

			continue
		}

		for _, to := range tos {
			tr, ok := RankOf(to, table)
			if !ok || to == from {
				continue
			}

			switch {
			case strings.HasPrefix(to, commandRoot+"/") && strings.HasPrefix(from, "internal/") &&
				from != commandRoot && !strings.HasPrefix(from, commandRoot+"/"):
				out = append(out, Violation{
					From: from, To: to, Why: "a service imports a command; move the helper down to a service",
				})
			case tr.Rank > fr.Rank:
				out = append(out, Violation{
					From: from, To: to,
					Why: fmt.Sprintf("rank %d imports rank %d; move the shared piece down instead", fr.Rank, tr.Rank),
				})
			case tr.Rank == fr.Rank && (!fr.Peers || !tr.Peers):
				out = append(out, Violation{
					From: from, To: to,
					Why: fmt.Sprintf("peers of rank %d import each other; move the shared piece down instead", fr.Rank),
				})
			}
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })

	return out
}

// RankOf is the rule that ranks pkg, a path relative to the module root.
func RankOf(pkg string, table []Rule) (Rule, bool) {
	var (
		best  Rule
		found bool
	)

	for _, r := range table {
		under := !r.Exact && strings.HasPrefix(pkg, r.Prefix+"/")
		if (pkg == r.Prefix || under) && (!found || len(r.Prefix) > len(best.Prefix)) {
			best, found = r, true
		}
	}

	return best, found
}

// underExact says pkg lies below an Exact rule while a broader rule ranked it.
func underExact(pkg string, ranked Rule, table []Rule) bool {
	for _, r := range table {
		if r.Exact && strings.HasPrefix(pkg, r.Prefix+"/") && len(ranked.Prefix) < len(r.Prefix) {
			return true
		}
	}

	return false
}
