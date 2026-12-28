// Package nextaction is the one table of next commands. The board, a driven
// report, a drive line and a command's own output all name what to run next
// from it, under the edition.
package nextaction

import (
	"fmt"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A Command is a format with one %s for the task id, as a CLI or a skill
// command under the edition.
type Command func(edition.Edition) string

// CLI is a binary command: "finish %s" becomes `f10 finish <id>`.
func CLI(format string) Command {
	return func(e edition.Edition) string { return e.CLI() + " " + format }
}

// Skill is a skill command: "plan %s" becomes `/f10:plan <id>`.
func Skill(format string) Command {
	return func(e edition.Edition) string { return e.SkillPrefix() + format }
}

// For is the command for a task under the edition. A command that takes no
// id, such as Catchup, ignores it.
func (c Command) For(e edition.Edition, id string) string {
	f := c(e)
	if !strings.Contains(f, "%s") {
		return f
	}

	return fmt.Sprintf(f, id)
}

// The commands the table names.
var (
	Finish      = CLI("finish %s")
	Land        = Skill("finish %s") // the finish skill, which asks before it merges
	Start       = CLI("start %s")
	Resume      = CLI("resume %s")
	Status      = Skill("status %s")
	StatusCLI   = CLI("status %s")
	Batches     = CLI("status --batches") // every batch, so it takes no id
	Follow      = CLI("status --follow")  // every running batch, so it takes no id
	Ship        = Skill("ship %s")
	Plan        = Skill("plan %s")
	Review      = Skill("review %s")
	Resolve     = Skill("resolve %s")
	ResolveHere = Skill("resolve") // settles this branch's review, so it takes no id
	CI          = Skill("resolve %s ci")
	CIRun       = Skill("ci %s")
	Catchup     = Skill("catchup") // run in the task's worktree, so it takes no id
	// PRStep prints the pr step's procedure, since no skill runs that step
	// alone. The task's agent follows it to refresh a PR's title and body
	PRStep = CLI("workbook step:pr --task %s")
)

// after is what a command's success leads to outside a run: the command
// path to the next command for the task it acted on.
var after = map[string]Command{
	"task create": Plan,
	"pr create":   Review,
}

// Paths are the command paths the table holds, for the test that keeps
// each in the command tree.
func Paths() []string {
	out := make([]string, 0, len(after))
	for p := range after {
		out = append(out, p)
	}

	return out
}

// After is the next line for a command's success on a task, and false when
// there is none or a run decides what comes next (Held).
func After(e edition.Edition, path, id string, held bool) (string, bool) {
	c, ok := after[path]
	if !ok || strings.TrimSpace(id) == "" || held {
		return "", false
	}

	return "next: " + c.For(e, id), true
}

// Held reports a task whose next action a run owns: this session's run has
// a plan or ship phase under way, or a batch holds the task. A static line
// there would name a skill the flow may not run next.
func Held(dir, session, storageRoot, id string) bool {
	if session != "" {
		if r, ok := state.LoadOrFresh(dir, session); ok && (underWay(r.Plan) || underWay(r.Ship)) {
			return true
		}
	}

	if storageRoot == "" {
		return false
	}

	_, ok := drivestore.Holding(storageRoot, id)

	return ok
}

func underWay(status string) bool { return status == "running" || status == "blocked" }

// Print writes the command's next line to w, the command's stderr, so the
// value on stdout stays the only thing a caller parses.
func Print(w io.Writer, e edition.Edition, path, id, storageRoot string) {
	held := Held(state.DirOf(e), state.Session(), storageRoot, id)
	if line, ok := After(e, path, id, held); ok {
		fmt.Fprintln(w, line)
	}
}
