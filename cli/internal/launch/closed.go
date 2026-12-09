package launch

import (
	"fmt"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// Closed is what a discussion's agent is told about a task the tracker
// already closed. It holds the commits that shipped the task, and the open
// tasks a typo of its id would have meant.
type Closed struct {
	ID      string   // the task, as its label
	Shipped []string // "<sha> <subject>", newest first
	More    int      // shipping commits left out of Shipped
	Release string   // the oldest tag holding the newest of them, or ""
	Typos   []string // open tasks one digit off the id, as "<id> (<title>)"
}

// Note is the report's line for the closed task.
func (c Closed) Note() string {
	n := c.ID + " is closed"

	switch total := len(c.Shipped) + c.More; {
	case total == 1:
		n += ", shipped by 1 commit"
	case total > 1:
		n += fmt.Sprintf(", shipped by %d commits", total)
	}

	if c.Release != "" {
		n += " (" + c.Release + ")"
	}

	if len(c.Typos) > 0 {
		n += "; did you mean " + textx.JoinOr(c.Typos) + "?"
	}

	return n
}

// clause tells the agent the task is closed, what shipped it, and the
// likely reasons it was started anyway, for the user to pick from.
func (c Closed) clause(ed edition.Edition) string {
	var p strings.Builder

	fmt.Fprintf(&p, " %s is closed.", c.ID)

	if len(c.Shipped) == 0 {
		p.WriteString(" No commit on the default branch names it or its subtasks, " +
			"so look in its comments for what closed it.")
	} else {
		fmt.Fprintf(&p, " It was shipped by: %s", strings.Join(c.Shipped, "; "))

		if c.More > 0 {
			fmt.Fprintf(&p, "; and %d more", c.More)
		}

		p.WriteString(".")

		if c.Release != "" {
			fmt.Fprintf(&p, " Released in %s.", c.Release)
		}
	}

	p.WriteString(" Say so, and ask which the user meant:")

	if len(c.Typos) > 0 {
		fmt.Fprintf(&p, " a typo for %s, which `"+ed.CLI()+" start <id>` runs instead;", textx.JoinOr(c.Typos))
	}

	p.WriteString(" a small fix on top of the shipped work, as a follow-up PR from this branch")

	// a closed task is never reopened, so a follow-up is a new task
	if ed.CutsSkill("capture") {
		p.WriteString("; or a follow-up task in the tracker, because a closed task is never reopened.")
	} else {
		p.WriteString("; or a follow-up task to capture with `" + ed.Skill("capture") +
			"`, because a closed task is never reopened.")
	}

	return p.String()
}

// closedClauses is every closed task's clause, in order.
func closedClauses(ed edition.Edition, closed []Closed) string {
	var p strings.Builder
	for _, c := range closed {
		p.WriteString(c.clause(ed))
	}

	return p.String()
}
