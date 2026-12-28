package drivectl

import (
	"cmp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A HandBackKind is what a bare resume in a task's worktree does with it.
type HandBackKind int

const (
	// HandBackNew starts the task in a new batch of its own.
	HandBackNew HandBackKind = iota
	// HandBackDriven leaves it alone: a running batch runs it now.
	HandBackDriven
	// HandBackAsking leaves it alone: its batch waits on an answer to its ask.
	HandBackAsking
	// HandBackResume resumes the stopped batch that holds it.
	HandBackResume
	// HandBackRejoin asks the running batch that halted it to take it back.
	HandBackRejoin
	// HandBackOnBase leaves it alone: it is halted on Base, which a running
	// batch holds, and comes back only with that base.
	HandBackOnBase
)

// A HandBack is the decision, with the batch it names.
type HandBack struct {
	Kind   HandBackKind
	Number int
	// Base is the base a HandBackOnBase task is halted on.
	Base string
	// Leaves is the running batch a HandBackNew task halted in, when tasks
	// there wait on it: they stay halted, since it runs elsewhere now.
	Leaves int
}

// HandBackOf decides a hand-back from the batch records, read here and never
// through the daemon. A stopped batch resumes only when it runs the target
// flow and no flow was typed, because a resume keeps the batch's own flow.
// A row halted in a running batch rejoins it on the same condition, so the
// tasks halted on it there come back too. Otherwise its lease is free, and
// a new batch takes the task.
func HandBackOf(root string, names []string, target string, typed bool) HandBack {
	l, ok := drivestore.HoldingAny(root, names)
	if !ok {
		return HandBack{}
	}

	if !l.Running {
		if !typed && cmp.Or(l.Flow, "default") == target {
			return HandBack{Kind: HandBackResume, Number: l.Number}
		}

		return HandBack{}
	}

	for _, id := range names {
		i := drivestore.HolderOf(l.Tasks, id)
		if i < 0 {
			continue
		}

		switch out := l.Tasks[i].Outcome; {
		case out == nil:
			return HandBack{Kind: HandBackDriven, Number: l.Number}
		case out.Code == ui.ExitAsk:
			return HandBack{Kind: HandBackAsking, Number: l.Number}
		}

		switch halt, base := l.Tasks[i].Halt(); {
		case halt == drivestore.HaltedOnBase:
			return HandBack{Kind: HandBackOnBase, Number: l.Number, Base: base}
		case halt != drivestore.TakenBack:
		case !typed && cmp.Or(l.Flow, "default") == target:
			return HandBack{Kind: HandBackRejoin, Number: l.Number}
		case waitedOn(l.Tasks, l.Tasks[i].ID):
			return HandBack{Leaves: l.Number}
		}

		break
	}

	return HandBack{}
}

// waitedOn reports a task in tasks whose base is one of typed's members.
func waitedOn(tasks []drivestore.Task, typed string) bool {
	for m := range strings.SplitSeq(typed, "+") {
		for _, t := range tasks {
			if strings.EqualFold(t.After, m) || slices.ContainsFunc(t.Join, func(j string) bool {
				return strings.EqualFold(j, m)
			}) {
				return true
			}
		}
	}

	return false
}
